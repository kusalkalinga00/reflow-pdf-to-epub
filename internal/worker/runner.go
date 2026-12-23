package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
)

// Options configures a Runner.
type Options struct {
	// Command is the complete argv of the child process. Empty means this
	// executable with the "worker" subcommand.
	Command []string
	// OCR and Validate travel in each request header; the child builds the
	// Tesseract recognizer and EPUBCheck validator when set.
	OCR      bool
	Validate bool
	// Logf receives child stderr on abnormal death. Nil writes to os.Stderr.
	Logf func(format string, args ...any)
}

var errStoppedUnexpectedly = convert.ErrStopped

// Grace periods are variables so tests can shorten them.
var (
	// successExitGrace bounds how long the child may stay alive after EOF on
	// a successful frame stream.
	successExitGrace = 5 * time.Second
	// stderrDrainGrace bounds the last read of child stderr after the child
	// has been reaped, in case a leftover grandchild holds it open.
	stderrDrainGrace = 250 * time.Millisecond
	// stdinFailGrace is how long to wait for the child's stdout verdict after
	// the child closed its input or died mid-write.
	stdinFailGrace = 1 * time.Second
)

// killGroup is a variable so tests can observe group signals.
var killGroup = func(pid int) error { return syscall.Kill(-pid, syscall.SIGKILL) }

// afterClose is a variable so tests can delay the hop from Close to a job.
var afterClose = context.AfterFunc

// Runner starts at most n child conversions at once and returns one result
// per call. Each child owns one converter for exactly one request.
type Runner struct {
	opts       Options
	n          int
	sem        chan struct{}
	ctx        context.Context
	cancel     context.CancelFunc
	mu         sync.Mutex
	closed     bool
	closeDone  chan struct{}
	jobs       map[*job]struct{}
	active     int
	activeZero *sync.Cond
}

// NewRunner builds a Runner. n below one is treated as one. It starts no
// processes until Run is called.
func NewRunner(n int, opts Options) (*Runner, error) {
	if n < 1 {
		n = 1
	}
	if len(opts.Command) == 0 {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		opts.Command = []string{exe, "worker"}
	} else {
		opts.Command = append([]string(nil), opts.Command...)
	}

	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{
		opts:      opts,
		n:         n,
		sem:       make(chan struct{}, n),
		ctx:       ctx,
		cancel:    cancel,
		closeDone: make(chan struct{}),
		jobs:      make(map[*job]struct{}),
	}
	r.activeZero = sync.NewCond(&r.mu)
	return r, nil
}

// Size reports how many conversions may run at once.
func (r *Runner) Size() int { return r.n }

// Close stops accepting work, kills every active child group, waits for the
// children to be reaped, and waits for active Run calls to return. It is
// idempotent and safe during Run, but must not be called from a Progress
// or Logf callback because both run on the Run goroutine Close waits for.
func (r *Runner) Close() error {
	r.mu.Lock()
	if r.closed {
		done := r.closeDone
		r.mu.Unlock()
		<-done
		return nil
	}
	r.closed = true
	r.cancel()
	jobs := make([]*job, 0, len(r.jobs))
	for j := range r.jobs {
		jobs = append(jobs, j)
	}
	r.mu.Unlock()

	for _, j := range jobs {
		j.kill()
		j.waitProc()
	}

	r.mu.Lock()
	for r.active > 0 {
		r.activeZero.Wait()
	}
	r.mu.Unlock()

	close(r.closeDone)
	return nil
}

// Run converts one PDF in a child process. Progress runs on the calling
// goroutine in frame order, and when Run returns no child or goroutine of
// that job is left.
func (r *Runner) Run(ctx context.Context, src io.ReaderAt, size int64, doc convert.DocOptions) (convert.Result, error) {
	if err := ctx.Err(); err != nil {
		return convert.Result{}, err
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return convert.Result{}, context.Canceled
	}
	r.active++
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.active--
		if r.active == 0 {
			r.activeZero.Broadcast()
		}
		r.mu.Unlock()
	}()

	select {
	case <-ctx.Done():
		return convert.Result{}, ctx.Err()
	case <-r.ctx.Done():
		return convert.Result{}, context.Canceled
	case r.sem <- struct{}{}:
	}
	defer func() { <-r.sem }()

	if err := ctx.Err(); err != nil {
		return convert.Result{}, err
	}

	header, err := encodeRequest(request{
		Version:  protocolVersion,
		Name:     doc.Name,
		Password: doc.Password,
		Size:     size,
		OCR:      r.opts.OCR,
		Validate: r.opts.Validate,
	})
	if err != nil {
		return convert.Result{}, err
	}

	jobCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopAfter := afterClose(r.ctx, cancel)
	defer stopAfter()

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return convert.Result{}, context.Canceled
	}
	j, err := newJob(r, header, src, size)
	if err == nil {
		r.jobs[j] = struct{}{}
	}
	r.mu.Unlock()
	if err != nil {
		return convert.Result{}, err
	}
	defer func() {
		r.mu.Lock()
		delete(r.jobs, j)
		r.mu.Unlock()
	}()

	var (
		result   convert.Result
		failure  error
		clean    bool
		abnormal bool
	)
	defer func() {
		j.finish(clean)
		if abnormal {
			r.logTail(j, failure)
		}
	}()

	var outcome *readOutcome
	var inputTimer *time.Timer
	var inputTimerC <-chan time.Time
	for outcome == nil && failure == nil {
		select {
		case p := <-j.progressCh:
			if doc.Progress != nil {
				if panicked := runProgress(doc.Progress, p); panicked != nil {
					failure = fmt.Errorf("progress callback panicked: %v", panicked)
				}
			}
		case o := <-j.outcomeCh:
			outcome = &o
		case wf := <-j.writerErrCh:
			if wf.died {
				// The child closed its input or died mid-write. Its error
				// frame, or stdout EOF, decides the outcome; only fall back
				// to a plain failure if stdout never speaks.
				if inputTimer == nil {
					inputTimer = time.NewTimer(stdinFailGrace)
					inputTimerC = inputTimer.C
				}
			} else {
				failure = wf.err
			}
		case <-inputTimerC:
			failure = errStoppedUnexpectedly
			abnormal = true
			inputTimerC = nil
		case <-jobCtx.Done():
			failure = jobContextError(ctx, r.ctx)
		}
	}
	if inputTimer != nil {
		inputTimer.Stop()
	}

	if failure == nil && outcome != nil {
		switch {
		case outcome.err != nil:
			failure = outcome.err
			abnormal = true
		case outcome.errFrame != nil:
			failure = outcome.errFrame
		case outcome.eof:
			clean, failure, abnormal = j.waitAfterEOF(ctx, jobCtx, r.ctx)
			if clean {
				result = fromWire(*outcome.result)
				result.EPUB = outcome.epub
			}
		default:
			failure = errStoppedUnexpectedly
			abnormal = true
		}
	}

	if clean {
		// A cancellation seen after a successful Wait returns ctx.Err without
		// signalling the reaped child.
		if err := jobContextError(ctx, r.ctx); err != nil {
			return convert.Result{}, err
		}
		return result, nil
	}

	if failure == nil {
		failure = errStoppedUnexpectedly
		abnormal = true
	}
	if err := jobContextError(ctx, r.ctx); err != nil {
		abnormal = false
		return convert.Result{}, err
	}
	return convert.Result{}, failure
}

func runProgress(fn func(convert.Progress), p convert.Progress) (panicked any) {
	defer func() { panicked = recover() }()
	fn(p)
	return nil
}

// jobContextError reports why a job was cancelled, or nil if it was not. It
// asks the runner's context rather than the job's: Close cancels the runner
// before it kills the children, but the job's context follows on another
// goroutine and can still be live when the child's death is seen.
func jobContextError(ctx, runnerCtx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return runnerCtx.Err()
}

// logTail reports an abnormal death. A killed child writes nothing, so the
// failure and exit status are logged even when stderr is empty.
func (r *Runner) logTail(j *job, failure error) {
	logf := r.opts.Logf
	if logf == nil {
		logf = func(format string, args ...any) { fmt.Fprintf(os.Stderr, format, args...) }
	}
	logf("worker: %v (exit: %v)\n", failure, j.waitErr)
	if tail := j.tail.String(); tail != "" {
		logf("converter stderr:\n%s\n", tail)
	}
}

type writerFailure struct {
	err  error
	died bool
}

type readOutcome struct {
	result   *resultWire
	epub     []byte
	errFrame error
	err      error
	eof      bool
}

type job struct {
	runner      *Runner
	cmd         *exec.Cmd
	pid         int
	stdin       *os.File
	stdout      *os.File
	stderr      *os.File
	stop        chan struct{}
	stopOnce    sync.Once
	procMu      sync.Mutex
	reaped      bool
	killed      bool
	waitOnce    sync.Once
	waitCh      chan struct{}
	waitErr     error
	readerDone  chan struct{}
	stderrDone  chan struct{}
	writerDone  chan struct{}
	progressCh  chan convert.Progress
	outcomeCh   chan readOutcome
	writerErrCh chan writerFailure
	tail        *tailBuffer
}

func newJob(r *Runner, header []byte, src io.ReaderAt, size int64) (*job, error) {
	cmd := exec.Command(r.opts.Command[0], r.opts.Command[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		stdinR.Close()
		stdinW.Close()
		return nil, err
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		stdinR.Close()
		stdinW.Close()
		stdoutR.Close()
		stdoutW.Close()
		return nil, err
	}

	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	if err := cmd.Start(); err != nil {
		stdinR.Close()
		stdinW.Close()
		stdoutR.Close()
		stdoutW.Close()
		stderrR.Close()
		stderrW.Close()
		return nil, err
	}
	stdinR.Close()
	stdoutW.Close()
	stderrW.Close()

	j := &job{
		runner:      r,
		cmd:         cmd,
		pid:         cmd.Process.Pid,
		stdin:       stdinW,
		stdout:      stdoutR,
		stderr:      stderrR,
		stop:        make(chan struct{}),
		waitCh:      make(chan struct{}),
		readerDone:  make(chan struct{}),
		stderrDone:  make(chan struct{}),
		writerDone:  make(chan struct{}),
		progressCh:  make(chan convert.Progress),
		outcomeCh:   make(chan readOutcome, 1),
		writerErrCh: make(chan writerFailure, 1),
		tail:        &tailBuffer{max: stderrTailBytes},
	}

	go j.drainStderr()
	go j.readOutput()
	go j.writeInput(header, src, size)
	return j, nil
}

// kill signals the child's process group unless Wait has already reaped the
// child, in which case the PID may belong to someone else.
func (j *job) kill() {
	j.procMu.Lock()
	defer j.procMu.Unlock()
	if j.reaped || j.killed {
		return
	}
	j.killed = true
	if j.pid > 0 {
		_ = killGroup(j.pid)
	}
}

// waitProc calls Wait at most once and records that the child was reaped.
func (j *job) waitProc() error {
	j.waitOnce.Do(func() {
		err := j.cmd.Wait()
		j.procMu.Lock()
		j.reaped = true
		j.procMu.Unlock()
		j.waitErr = err
		close(j.waitCh)
	})
	<-j.waitCh
	return j.waitErr
}

func (j *job) closeStop() {
	j.stopOnce.Do(func() { close(j.stop) })
}

// waitAfterEOF waits for the child to exit after a successful frame stream,
// bounded so a child that closes stdout and lingers cannot hang the job. This
// is the one place where kill can overlap Wait: the gap between the kernel
// reaping the child and waitProc recording it is accepted, because os/exec has
// no portable way to wait without reaping.
func (j *job) waitAfterEOF(ctx, jobCtx, runnerCtx context.Context) (clean bool, failure error, abnormal bool) {
	done := make(chan error, 1)
	go func() { done <- j.waitProc() }()
	timer := time.NewTimer(successExitGrace)
	defer timer.Stop()

	handle := func(err error) (bool, error, bool) {
		if err != nil {
			return false, errStoppedUnexpectedly, true
		}
		return true, nil, false
	}

	select {
	case err := <-done:
		return handle(err)
	case <-jobCtx.Done():
		j.kill()
		<-done
		return false, jobContextError(ctx, runnerCtx), false
	case <-timer.C:
		select {
		case err := <-done:
			return handle(err)
		default:
			j.kill()
			<-done
			return false, errStoppedUnexpectedly, true
		}
	}
}

// finish kills the group when the job did not end cleanly, reaps the child,
// and waits for every goroutine of the job to return.
func (j *job) finish(clean bool) {
	if !clean {
		j.kill()
	}
	j.closeStop()
	if !clean {
		j.stdin.Close()
	}
	j.waitProc()
	j.stdin.Close()
	// Once the child is reaped a leftover grandchild can still hold stderr
	// open; a short read deadline lets the drain goroutine finish anyway.
	_ = j.stderr.SetReadDeadline(time.Now().Add(stderrDrainGrace))
	<-j.readerDone
	<-j.stderrDone
	<-j.writerDone
	j.stdout.Close()
	j.stderr.Close()
}

func (j *job) writeInput(header []byte, src io.ReaderAt, size int64) {
	defer close(j.writerDone)
	if err := j.writeStdin(header); err != nil {
		j.reportWriterError(err, true)
		return
	}

	buf := make([]byte, 32*1024)
	for off := int64(0); off < size; {
		select {
		case <-j.stop:
			return
		default:
		}
		n := int64(len(buf))
		if rem := size - off; rem < n {
			n = rem
		}
		nr, err := src.ReadAt(buf[:n], off)
		if nr > 0 {
			select {
			case <-j.stop:
				return
			default:
			}
			if werr := j.writeStdin(buf[:nr]); werr != nil {
				j.reportWriterError(werr, true)
				return
			}
			off += int64(nr)
			if off == size {
				break
			}
		}
		if err != nil {
			if err == io.EOF && off == size {
				break
			}
			j.reportWriterError(fmt.Errorf("read source: %w", err), false)
			return
		}
		if nr == 0 {
			j.reportWriterError(errors.New("read source: no progress"), false)
			return
		}
	}
}

func (j *job) writeStdin(b []byte) error {
	for len(b) > 0 {
		n, err := j.stdin.Write(b)
		if n > 0 {
			b = b[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

func (j *job) reportWriterError(err error, died bool) {
	select {
	case <-j.stop:
		return
	default:
	}
	select {
	case j.writerErrCh <- writerFailure{err: err, died: died}:
	default:
	}
}

func (j *job) drainStderr() {
	defer close(j.stderrDone)
	buf := make([]byte, 32*1024)
	for {
		n, err := j.stderr.Read(buf)
		if n > 0 {
			j.tail.add(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (j *job) readOutput() {
	defer close(j.readerDone)

	const (
		expectProgress = iota
		expectEPUB
		afterEPUB
	)
	state := expectProgress
	var result *resultWire
	var epub []byte

	send := func(o readOutcome) {
		select {
		case j.outcomeCh <- o:
		case <-j.stop:
		}
	}

	for {
		select {
		case <-j.stop:
			return
		default:
		}

		typ, payload, err := readFrame(j.stdout)
		if err != nil {
			if err == io.EOF {
				if state == afterEPUB {
					send(readOutcome{result: result, epub: epub, eof: true})
				} else {
					send(readOutcome{err: errStoppedUnexpectedly})
				}
				return
			}
			send(readOutcome{err: fmt.Errorf("converter protocol error: %w", err)})
			return
		}

		switch typ {
		case frameProgress:
			if state != expectProgress {
				send(readOutcome{err: errors.New("converter protocol error: progress after result")})
				return
			}
			var p progressWire
			if err := json.Unmarshal(payload, &p); err != nil {
				send(readOutcome{err: fmt.Errorf("converter protocol error: progress frame: %w", err)})
				return
			}
			select {
			case j.progressCh <- convert.Progress{Stage: p.Stage, Done: p.Done, Total: p.Total}:
			case <-j.stop:
				return
			}
		case frameResult:
			if state != expectProgress {
				send(readOutcome{err: errors.New("converter protocol error: unexpected result frame")})
				return
			}
			var r resultWire
			if err := json.Unmarshal(payload, &r); err != nil {
				send(readOutcome{err: fmt.Errorf("converter protocol error: result frame: %w", err)})
				return
			}
			result = &r
			state = expectEPUB
		case frameEPUB:
			if state != expectEPUB {
				send(readOutcome{err: errors.New("converter protocol error: unexpected EPUB frame")})
				return
			}
			epub = payload
			state = afterEPUB
		case frameError:
			if state != expectProgress {
				send(readOutcome{err: errors.New("converter protocol error: error frame after result")})
				return
			}
			var ew errorWire
			if err := json.Unmarshal(payload, &ew); err != nil {
				send(readOutcome{err: fmt.Errorf("converter protocol error: error frame: %w", err)})
				return
			}
			send(readOutcome{errFrame: errorFromWire(ew)})
			return
		default:
			send(readOutcome{err: fmt.Errorf("converter protocol error: unknown frame type %d", typ)})
			return
		}
	}
}

type tailBuffer struct {
	max int
	buf []byte
}

func (t *tailBuffer) add(p []byte) {
	if len(p) >= t.max {
		t.buf = append(t.buf[:0], p[len(p)-t.max:]...)
		return
	}
	if len(t.buf)+len(p) > t.max {
		drop := len(t.buf) + len(p) - t.max
		copy(t.buf, t.buf[drop:])
		t.buf = t.buf[:len(t.buf)-drop]
	}
	t.buf = append(t.buf, p...)
}

func (t *tailBuffer) String() string { return string(t.buf) }
