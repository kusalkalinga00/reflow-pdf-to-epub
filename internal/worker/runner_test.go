package worker

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ingest"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/score"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/validate"
)

func simplePDF() []byte {
	return testpdf.Build(1, testpdf.WithPages([]testpdf.Line{
		{Text: "A short page of text.", Size: 12, X: 72, Y: 700},
	}))
}

func twoPagePDF() []byte {
	return testpdf.Build(2, testpdf.WithPages(
		[]testpdf.Line{{Text: "First page of the book.", Size: 12, X: 72, Y: 700}},
		[]testpdf.Line{{Text: "Second page of the book.", Size: 12, X: 72, Y: 700}},
	))
}

func encryptedPDF(t *testing.T, password string) []byte {
	t.Helper()
	conf := model.NewDefaultConfiguration()
	conf.UserPW = password
	conf.OwnerPW = "owner-secret"
	conf.EncryptUsingAES = true
	conf.EncryptKeyLength = 256
	var out bytes.Buffer
	if err := api.Encrypt(context.Background(), bytes.NewReader(simplePDF()), &out, conf); err != nil {
		t.Fatalf("encrypt fixture: %v", err)
	}
	return out.Bytes()
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func fakeValidate(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	java := filepath.Join(dir, "java")
	if err := os.WriteFile(java, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	jar := filepath.Join(dir, "epubcheck.jar")
	if err := os.WriteFile(jar, []byte("fake jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("EPUBCHECK_JAR", jar)
}

func gateJava(t *testing.T) (pidfile, gate string) {
	t.Helper()
	dir := t.TempDir()
	pidfile = filepath.Join(dir, "java.pid")
	gate = filepath.Join(dir, "gate")
	if err := os.WriteFile(gate, []byte("sleep"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`#!/bin/sh
echo "$$ $PPID" > %s
if [ -e %s ]; then exec sleep 300; fi
printf '%%s' '{"messages":[],"checker":{"nFatal":0,"nError":0,"nWarning":1}}'
`, shellQuote(pidfile), shellQuote(gate))
	fakeValidate(t, script)
	return pidfile, gate
}

func readInts(file string) ([]int, bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, false
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return nil, false
	}
	vals := make([]int, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			return nil, false
		}
		vals = append(vals, n)
	}
	return vals, true
}

func waitInts(t *testing.T, file string, count int) []int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if vals, ok := readInts(file); ok && len(vals) >= count {
			return vals[:count]
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d number(s) in %s", count, file)
	return nil
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(7 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func waitGone(t *testing.T, pids ...int) {
	t.Helper()
	waitFor(t, fmt.Sprintf("processes %v to exit", pids), func() bool {
		for _, pid := range pids {
			if processAlive(pid) {
				return false
			}
		}
		return true
	})
}

func checkNoLeak(t *testing.T, baseline int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baseline {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)
	t.Fatalf("goroutines grew from %d to %d:\n%s", baseline, runtime.NumGoroutine(), buf[:n])
}

func setMode(t *testing.T, file, mode string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(mode), 0o600); err != nil {
		t.Fatal(err)
	}
}

func modeRunner(t *testing.T, n int, opts Options) (*Runner, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "mode")
	setMode(t, file, "serve")
	t.Setenv("REFLOW_WORKER_MODE_FILE", file)
	opts.Command = helperCommand("auto")
	runner, err := NewRunner(n, opts)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	t.Cleanup(func() { _ = runner.Close() })
	return runner, file
}

type runResult struct {
	result convert.Result
	err    error
}

func goRun(runner *Runner, ctx context.Context, src io.ReaderAt, size int64, doc convert.DocOptions) <-chan runResult {
	ch := make(chan runResult, 1)
	go func() {
		result, err := runner.Run(ctx, src, size, doc)
		ch <- runResult{result, err}
	}()
	return ch
}

func waitRun(t *testing.T, ch <-chan runResult) runResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(8 * time.Second):
		t.Fatal("Run did not return")
		return runResult{}
	}
}

func runBytes(t *testing.T, runner *Runner, pdf []byte, doc convert.DocOptions) (convert.Result, error) {
	t.Helper()
	return runner.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), doc)
}

func TestRunnerSizeAndDefaultCommand(t *testing.T) {
	r, err := NewRunner(0, Options{})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	defer r.Close()
	if r.Size() != 1 {
		t.Errorf("Size = %d, want 1", r.Size())
	}
	if len(r.opts.Command) < 2 || r.opts.Command[len(r.opts.Command)-1] != "worker" {
		t.Errorf("default Command = %v, want executable plus worker", r.opts.Command)
	}

	r2, err := NewRunner(3, Options{Command: []string{"custom", "arg"}})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	defer r2.Close()
	if r2.Size() != 3 {
		t.Errorf("Size = %d, want 3", r2.Size())
	}
	if !reflect.DeepEqual(r2.opts.Command, []string{"custom", "arg"}) {
		t.Errorf("Command = %v", r2.opts.Command)
	}
}

func TestRunnerResultMatchesInProcess(t *testing.T) {
	runner, _ := modeRunner(t, 1, Options{})
	pdf := twoPagePDF()

	got, err := runBytes(t, runner, pdf, convert.DocOptions{Name: "book.pdf"})
	if err != nil {
		t.Fatalf("worker Run: %v", err)
	}

	converter, err := convert.New(convert.Options{})
	if err != nil {
		t.Fatalf("convert.New: %v", err)
	}
	defer converter.Close()
	want, err := converter.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
	if err != nil {
		t.Fatalf("in-process Run: %v", err)
	}

	if got.Duration == 0 {
		t.Error("worker Duration is zero")
	}
	if got.Pages != want.Pages || got.Blocks != want.Blocks || got.Text != want.Text {
		t.Errorf("worker result = pages %d blocks %d text %q, want pages %d blocks %d text %q",
			got.Pages, got.Blocks, got.Text, want.Pages, want.Blocks, want.Text)
	}
	if !sameStrings(got.Chapters, want.Chapters) {
		t.Errorf("Chapters = %v, want %v", got.Chapters, want.Chapters)
	}
	if !reflect.DeepEqual(got.Quality, want.Quality) {
		t.Errorf("Quality = %+v, want %+v", got.Quality, want.Quality)
	}
	if (got.Validation == nil) != (want.Validation == nil) {
		t.Errorf("Validation nil = %v, want %v", got.Validation == nil, want.Validation == nil)
	} else if got.Validation != nil && !reflect.DeepEqual(*got.Validation, *want.Validation) {
		t.Errorf("Validation = %+v, want %+v", *got.Validation, *want.Validation)
	}
	if got := normalizeEPUB(t, got.EPUB); !reflect.DeepEqual(got, normalizeEPUB(t, want.EPUB)) {
		t.Error("EPUB contents differ from the in-process run")
	}
}

func sameStrings(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

var (
	identifierRE = regexp.MustCompile(`urn:[^"<\s]+`)
	timestampRE  = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z`)
)

func normalizeEPUB(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("EPUB is not a zip: %v", err)
	}
	files := make(map[string]string, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		text := timestampRE.ReplaceAllString(string(body), "TIME")
		text = identifierRE.ReplaceAllString(text, "URN")
		files[f.Name] = text
	}
	return files
}

func TestRunnerRunsTwoConversionsAtOnce(t *testing.T) {
	pidDir := t.TempDir()
	release := filepath.Join(t.TempDir(), "release")
	t.Setenv("REFLOW_WORKER_PIDDIR", pidDir)
	t.Setenv("REFLOW_WORKER_RELEASE", release)

	runner, modeFile := modeRunner(t, 2, Options{})
	setMode(t, modeFile, "barrier")
	pdf := simplePDF()

	var wg sync.WaitGroup
	results := make(chan runResult, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := runner.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
			results <- runResult{result, err}
		}()
	}

	// Both children must be alive before either is allowed to finish; with
	// one slot the second could never start and this would time out.
	waitFor(t, "two overlapping children", func() bool {
		entries, err := os.ReadDir(pidDir)
		return err == nil && len(entries) == 2
	})
	if err := os.WriteFile(release, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}

	wg.Wait()
	close(results)
	for r := range results {
		if r.err != nil {
			t.Errorf("concurrent Run: %v", r.err)
			continue
		}
		if r.result.Pages != 1 {
			t.Errorf("pages = %d, want 1", r.result.Pages)
		}
		if string(r.result.EPUB) != "EPUB" {
			t.Errorf("EPUB = %q, want EPUB", r.result.EPUB)
		}
	}
}

func TestRunnerEncryptedPDFPasswords(t *testing.T) {
	const password = "open-sesame-42"
	pdf := encryptedPDF(t, password)
	runner, _ := modeRunner(t, 1, Options{})

	converter, err := convert.New(convert.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer converter.Close()

	_, err = converter.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "locked.pdf"})
	if err == nil {
		t.Fatal("in-process run of encrypted PDF without password succeeded")
	}
	wantNoPassword := err.Error()

	_, err = runner.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "locked.pdf"})
	if !errors.Is(err, ingest.ErrEncrypted) {
		t.Fatalf("without password: err = %v, want ErrEncrypted", err)
	}
	if err.Error() != wantNoPassword {
		t.Errorf("without password message = %q, want %q", err.Error(), wantNoPassword)
	}

	_, err = runner.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "locked.pdf", Password: "wrong"})
	if !errors.Is(err, ingest.ErrEncrypted) {
		t.Fatalf("wrong password: err = %v, want ErrEncrypted", err)
	}

	result, err := runner.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "locked.pdf", Password: password})
	if err != nil {
		t.Fatalf("right password: %v", err)
	}
	if result.Pages != 1 {
		t.Errorf("pages = %d, want 1", result.Pages)
	}
	if len(result.EPUB) == 0 {
		t.Error("no EPUB produced")
	}
}

func TestRunnerValidationResultSurvivesChild(t *testing.T) {
	fakeValidate(t, `#!/bin/sh
printf '%s' '{"messages":[{"severity":"WARNING","id":"X","message":"warn"}],"checker":{"nFatal":0,"nError":0,"nWarning":2}}'
`)
	runner, _ := modeRunner(t, 1, Options{Validate: true})
	pdf := simplePDF()

	got, err := runBytes(t, runner, pdf, convert.DocOptions{Name: "book.pdf"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got.Validation == nil {
		t.Fatal("Validation is nil, want a report")
	}
	wantValidation := validate.Report{
		Warnings: 2,
		Messages: []validate.Message{{Severity: "WARNING", ID: "X", Message: "warn"}},
	}
	if !reflect.DeepEqual(*got.Validation, wantValidation) {
		t.Errorf("Validation = %+v, want %+v", *got.Validation, wantValidation)
	}

	validator, err := validate.NewEpubCheck()
	if err != nil {
		t.Fatalf("NewEpubCheck: %v", err)
	}
	converter, err := convert.New(convert.Options{Validator: validator})
	if err != nil {
		t.Fatal(err)
	}
	defer converter.Close()
	want, err := converter.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
	if err != nil {
		t.Fatalf("in-process Run: %v", err)
	}
	if got.Validation == nil || want.Validation == nil || !reflect.DeepEqual(*got.Validation, *want.Validation) {
		t.Errorf("Validation = %+v, want %+v", got.Validation, want.Validation)
	}
}

func TestRunnerProgressIsLiveOrderedAndOnCallerGoroutine(t *testing.T) {
	javaPID, _ := gateJava(t)
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	t.Setenv("REFLOW_WORKER_PIDFILE", pidFile)

	runner, _ := modeRunner(t, 1, Options{Validate: true})
	pdf := simplePDF()

	baseline := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type progressEvent struct {
		p  convert.Progress
		id int
	}
	events := make(chan progressEvent, 64)
	validating := make(chan struct{}, 1)
	var runGID int
	gidReady := make(chan struct{})

	var mu sync.Mutex
	var afterReturn bool
	var calledAfterReturn bool

	runCh := make(chan runResult, 1)
	go func() {
		runGID = goroutineID()
		close(gidReady)
		result, err := runner.Run(ctx, bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{
			Name: "book.pdf",
			Progress: func(p convert.Progress) {
				mu.Lock()
				if afterReturn {
					calledAfterReturn = true
				}
				mu.Unlock()
				events <- progressEvent{p: p, id: goroutineID()}
				if p.Stage == "validating" {
					select {
					case validating <- struct{}{}:
					default:
					}
				}
			},
		})
		runCh <- runResult{result, err}
	}()

	<-gidReady
	select {
	case <-validating:
	case <-time.After(5 * time.Second):
		t.Fatal("never saw live validating progress")
	}
	java := waitInts(t, javaPID, 2)
	child := waitInts(t, pidFile, 1)[0]
	if java[1] != child {
		t.Errorf("java parent = %d, want child %d", java[1], child)
	}
	cancel()

	res := waitRun(t, runCh)
	mu.Lock()
	afterReturn = true
	mu.Unlock()
	if !errors.Is(res.err, context.Canceled) {
		t.Fatalf("Run error = %v, want context.Canceled", res.err)
	}

	close(events)
	var got []convert.Progress
	for ev := range events {
		if ev.id != runGID {
			t.Errorf("progress ran on goroutine %d, want caller goroutine %d", ev.id, runGID)
		}
		got = append(got, ev.p)
	}
	if calledAfterReturn {
		t.Error("progress ran after Run returned")
	}
	if len(got) == 0 || got[len(got)-1].Stage != "validating" {
		t.Fatalf("progress = %+v, want it to end at validating", got)
	}
	var order []string
	for _, p := range got {
		if len(order) == 0 || order[len(order)-1] != p.Stage {
			order = append(order, p.Stage)
		}
	}
	wantOrder := []string{"reading", "laying out", "writing", "validating"}
	if !reflect.DeepEqual(order, wantOrder) {
		t.Errorf("stage order = %v, want %v", order, wantOrder)
	}
	waitGone(t, child, java[0])
	checkNoLeak(t, baseline)
}

func goroutineID() int {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	fields := strings.Fields(string(buf[:n]))
	if len(fields) < 2 {
		return 0
	}
	id, _ := strconv.Atoi(fields[1])
	return id
}

type runCtx struct {
	done chan struct{}
	once sync.Once
	mu   sync.Mutex
	err  error
}

func newRunCtx() *runCtx { return &runCtx{done: make(chan struct{})} }

func (c *runCtx) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *runCtx) Done() <-chan struct{}       { return c.done }
func (c *runCtx) Value(any) any               { return nil }
func (c *runCtx) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}
func (c *runCtx) fail(err error) {
	c.once.Do(func() {
		c.mu.Lock()
		c.err = err
		c.mu.Unlock()
		close(c.done)
	})
}

type blockingReaderAt struct {
	first   chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	b.once.Do(func() {
		close(b.first)
		<-b.release
	})
	return len(p), nil
}

func TestRunnerFailurePathsLeaveNoProcessOrGoroutine(t *testing.T) {
	javaPID, gate := gateJava(t)
	childPID := filepath.Join(t.TempDir(), "child.pid")
	grandchildPID := filepath.Join(t.TempDir(), "grandchild.pid")
	t.Setenv("REFLOW_WORKER_PIDFILE", childPID)
	t.Setenv("REFLOW_WORKER_GRANDCHILD_PIDFILE", grandchildPID)

	var logMu sync.Mutex
	var logs strings.Builder
	runner, modeFile := modeRunner(t, 1, Options{
		Validate: true,
		Logf: func(format string, args ...any) {
			logMu.Lock()
			defer logMu.Unlock()
			fmt.Fprintf(&logs, format, args...)
		},
	})
	pdf := simplePDF()

	successJob := func(t *testing.T) {
		t.Helper()
		_ = os.Remove(gate)
		setMode(t, modeFile, "serve")
		res, err := runBytes(t, runner, pdf, convert.DocOptions{Name: "next.pdf"})
		if err != nil {
			t.Fatalf("next job: %v", err)
		}
		if res.Pages != 1 {
			t.Errorf("next job pages = %d, want 1", res.Pages)
		}
	}

	t.Run("cancel", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		ctx, cancel := context.WithCancel(context.Background())
		setMode(t, modeFile, "serve")
		_ = os.WriteFile(gate, []byte("sleep"), 0o600)
		runCh := goRun(runner, ctx, bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
		java := waitInts(t, javaPID, 2)
		child := waitInts(t, childPID, 1)[0]
		cancel()
		res := waitRun(t, runCh)
		if !errors.Is(res.err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", res.err)
		}
		waitGone(t, child, java[0])
		checkNoLeak(t, baseline)
		successJob(t)
	})

	t.Run("timeout", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		ctx := newRunCtx()
		setMode(t, modeFile, "serve")
		_ = os.WriteFile(gate, []byte("sleep"), 0o600)
		runCh := goRun(runner, ctx, bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
		java := waitInts(t, javaPID, 2)
		child := waitInts(t, childPID, 1)[0]
		ctx.fail(context.DeadlineExceeded)
		res := waitRun(t, runCh)
		if !errors.Is(res.err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want context.DeadlineExceeded", res.err)
		}
		waitGone(t, child, java[0])
		checkNoLeak(t, baseline)
		successJob(t)
	})

	t.Run("crash", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		stderrFile := filepath.Join(t.TempDir(), "stderr")
		content := "BEGIN-MARKER\n" + strings.Repeat("x", stderrTailBytes*2) + "\nEND-MARKER\n"
		if err := os.WriteFile(stderrFile, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(grandchildPID)
		t.Setenv("REFLOW_WORKER_STDERR_FILE", stderrFile)
		setMode(t, modeFile, "crash")
		_ = os.Remove(childPID)
		runCh := goRun(runner, context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
		grand := waitInts(t, grandchildPID, 1)[0]
		child := waitInts(t, childPID, 1)[0]
		res := waitRun(t, runCh)
		if res.err == nil || res.err.Error() != errStoppedUnexpectedly.Error() {
			t.Fatalf("error = %v, want %q", res.err, errStoppedUnexpectedly.Error())
		}
		waitGone(t, child, grand)
		checkNoLeak(t, baseline)
		logMu.Lock()
		logged := logs.String()
		logs.Reset()
		logMu.Unlock()
		if !strings.Contains(logged, "END-MARKER") {
			t.Errorf("log does not contain the tail end: %q", logged)
		}
		if strings.Contains(logged, "BEGIN-MARKER") {
			t.Error("log contains bytes before the bounded tail")
		}
		if strings.Contains(res.err.Error(), "MARKER") {
			t.Error("returned error contains child stderr")
		}
		if len(logged) > stderrTailBytes+200 {
			t.Errorf("logged stderr is %d bytes, want bounded near %d", len(logged), stderrTailBytes)
		}
		successJob(t)
	})

	t.Run("exit without result", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		setMode(t, modeFile, "exit-no-result")
		_ = os.Remove(childPID)
		runCh := goRun(runner, context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
		child := waitInts(t, childPID, 1)[0]
		res := waitRun(t, runCh)
		if res.err == nil || res.err.Error() != errStoppedUnexpectedly.Error() {
			t.Fatalf("error = %v, want %q", res.err, errStoppedUnexpectedly.Error())
		}
		waitGone(t, child)
		checkNoLeak(t, baseline)
		successJob(t)
	})

	t.Run("error frame then hang", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		t.Setenv("REFLOW_WORKER_ERROR_KIND", kindEncrypted)
		t.Setenv("REFLOW_WORKER_ERROR_MESSAGE", "pdf requires a password: it is encrypted")
		_ = os.Remove(grandchildPID)
		_ = os.Remove(childPID)
		setMode(t, modeFile, "error-hang")
		start := time.Now()
		runCh := goRun(runner, context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
		grand := waitInts(t, grandchildPID, 1)[0]
		child := waitInts(t, childPID, 1)[0]
		res := waitRun(t, runCh)
		if res.err == nil || res.err.Error() != "pdf requires a password: it is encrypted" {
			t.Fatalf("error = %v, want exact message", res.err)
		}
		if !errors.Is(res.err, ingest.ErrEncrypted) {
			t.Errorf("errors.Is(ErrEncrypted) = false")
		}
		if time.Since(start) > 2*time.Second {
			t.Errorf("Run took %v after an error frame, want it to kill the hung child", time.Since(start))
		}
		waitGone(t, child, grand)
		checkNoLeak(t, baseline)
		successJob(t)
	})

	t.Run("cancel while sending a large PDF", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		setMode(t, modeFile, "serve")
		_ = os.WriteFile(gate, []byte("sleep"), 0o600)
		_ = os.Remove(childPID)
		ctx, cancel := context.WithCancel(context.Background())
		src := &blockingReaderAt{first: make(chan struct{}), release: make(chan struct{})}
		const size = 8 << 20
		runCh := goRun(runner, ctx, src, size, convert.DocOptions{Name: "big.pdf"})
		select {
		case <-src.first:
		case <-time.After(5 * time.Second):
			t.Fatal("source was never read")
		}
		child := waitInts(t, childPID, 1)[0]
		cancel()
		close(src.release)
		res := waitRun(t, runCh)
		if !errors.Is(res.err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", res.err)
		}
		waitGone(t, child)
		checkNoLeak(t, baseline)
		successJob(t)
	})

	t.Run("progress panic", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		setMode(t, modeFile, "serve")
		_ = os.WriteFile(gate, []byte("sleep"), 0o600)
		_ = os.Remove(childPID)
		_ = os.Remove(javaPID)
		runCh := goRun(runner, context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{
			Name: "book.pdf",
			Progress: func(p convert.Progress) {
				if p.Stage == "validating" {
					deadline := time.Now().Add(3 * time.Second)
					for time.Now().Before(deadline) {
						if vals, ok := readInts(javaPID); ok && len(vals) >= 2 {
							panic("callback exploded")
						}
						time.Sleep(10 * time.Millisecond)
					}
					panic("java never started")
				}
			},
		})
		java := waitInts(t, javaPID, 2)
		child := waitInts(t, childPID, 1)[0]
		res := waitRun(t, runCh)
		if res.err == nil || !strings.Contains(res.err.Error(), "panic") {
			t.Fatalf("error = %v, want a progress panic error", res.err)
		}
		waitGone(t, child, java[0])
		checkNoLeak(t, baseline)
		successJob(t)
	})
}

func TestRunnerFrameStreamsAndProtocolErrors(t *testing.T) {
	rawFile := filepath.Join(t.TempDir(), "raw")
	t.Setenv("REFLOW_WORKER_RAW_FILE", rawFile)
	runner, modeFile := modeRunner(t, 1, Options{})
	pdf := simplePDF()

	runRaw := func(t *testing.T, stream []byte, exit int) runResult {
		t.Helper()
		if err := os.WriteFile(rawFile, stream, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("REFLOW_WORKER_EXIT", strconv.Itoa(exit))
		setMode(t, modeFile, "raw")
		return waitRun(t, goRun(runner, context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"}))
	}

	resultJSON := func(t *testing.T, r resultWire) []byte {
		t.Helper()
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	progressJSON := []byte(`{"stage":"reading","done":1,"total":2}`)

	t.Run("valid success stream", func(t *testing.T) {
		validation := &validate.Report{Warnings: 1, Messages: []validate.Message{{Severity: "WARNING", ID: "W", Message: "m"}}}
		resWire := resultWire{
			Pages:      2,
			Blocks:     3,
			Chapters:   []string{"One"},
			Text:       "some text",
			Quality:    score.Report{Score: 90, Tier: score.TierStructured, Summary: "fine"},
			Validation: validation,
			Duration:   424242,
		}
		stream := append([]byte{}, frameBytes(frameProgress, progressJSON)...)
		stream = append(stream, frameBytes(frameResult, resultJSON(t, resWire))...)
		stream = append(stream, frameBytes(frameEPUB, []byte("PK\x03\x04epub-bytes"))...)
		res := runRaw(t, stream, 0)
		if res.err != nil {
			t.Fatalf("Run: %v", res.err)
		}
		if res.result.Pages != 2 || res.result.Blocks != 3 || res.result.Text != "some text" {
			t.Errorf("result = %+v", res.result)
		}
		if !sameStrings(res.result.Chapters, []string{"One"}) {
			t.Errorf("chapters = %v", res.result.Chapters)
		}
		if !reflect.DeepEqual(res.result.Quality, resWire.Quality) {
			t.Errorf("quality = %+v, want %+v", res.result.Quality, resWire.Quality)
		}
		if res.result.Validation == nil || !reflect.DeepEqual(*res.result.Validation, *validation) {
			t.Errorf("validation = %+v, want %+v", res.result.Validation, validation)
		}
		if res.result.Duration != 424242*time.Nanosecond {
			t.Errorf("duration = %v, want 424242ns", res.result.Duration)
		}
		if string(res.result.EPUB) != "PK\x03\x04epub-bytes" {
			t.Errorf("EPUB = %q", res.result.EPUB)
		}
	})

	t.Run("valid success stream with nil validation", func(t *testing.T) {
		resWire := resultWire{Pages: 1, Quality: score.Report{Tier: score.TierReflowed}}
		stream := append([]byte{}, frameBytes(frameProgress, progressJSON)...)
		stream = append(stream, frameBytes(frameResult, resultJSON(t, resWire))...)
		stream = append(stream, frameBytes(frameEPUB, []byte("EPUB"))...)
		res := runRaw(t, stream, 0)
		if res.err != nil {
			t.Fatalf("Run: %v", res.err)
		}
		if res.result.Validation != nil {
			t.Errorf("Validation = %+v, want nil", res.result.Validation)
		}
		if string(res.result.EPUB) != "EPUB" {
			t.Errorf("EPUB = %q", res.result.EPUB)
		}
	})

	t.Run("valid failure stream", func(t *testing.T) {
		message := "pdf requires a password: it is encrypted"
		ew, _ := json.Marshal(errorWire{Kind: kindEncrypted, Message: message})
		stream := append([]byte{}, frameBytes(frameProgress, progressJSON)...)
		stream = append(stream, frameBytes(frameError, ew)...)
		res := runRaw(t, stream, 2)
		if res.err == nil || res.err.Error() != message {
			t.Fatalf("error = %v, want %q", res.err, message)
		}
		if !errors.Is(res.err, ingest.ErrEncrypted) {
			t.Error("errors.Is(ErrEncrypted) = false")
		}
		if convert.Explain(res.err) != convert.Explain(fmt.Errorf("%w: it is encrypted", ingest.ErrEncrypted)) {
			t.Errorf("Explain changed: %q", convert.Explain(res.err))
		}
	})

	t.Run("unknown error kind is other", func(t *testing.T) {
		ew, _ := json.Marshal(errorWire{Kind: "future", Message: "future failure"})
		res := runRaw(t, frameBytes(frameError, ew), 2)
		if res.err == nil || res.err.Error() != "future failure" {
			t.Fatalf("error = %v, want exact message", res.err)
		}
		if errors.Is(res.err, ingest.ErrEncrypted) || errors.Is(res.err, context.Canceled) {
			t.Error("unknown kind matched a sentinel")
		}
	})

	protoCases := []struct {
		name   string
		stream []byte
		exit   int
		want   string
	}{
		{"truncated header", []byte{frameProgress, 0, 0, 0}, 0, "truncated frame header"},
		{"truncated payload", frameBytes(frameProgress, []byte("abcdefghij"))[:12], 0, "truncated frame payload"},
		{"unknown type", frameBytes(77, []byte("x")), 0, "unknown frame type"},
		{"wrong order EPUB before result", frameBytes(frameEPUB, []byte("EPUB")), 0, "unexpected EPUB frame"},
		{"progress after result", append(frameBytes(frameResult, resultJSON(t, resultWire{})), frameBytes(frameProgress, progressJSON)...), 0, "progress after result"},
		{"duplicate result", append(frameBytes(frameResult, resultJSON(t, resultWire{})), frameBytes(frameResult, resultJSON(t, resultWire{}))...), 0, "unexpected result frame"},
		{"duplicate EPUB", append(append(frameBytes(frameResult, resultJSON(t, resultWire{})), frameBytes(frameEPUB, []byte("a"))...), frameBytes(frameEPUB, []byte("b"))...), 0, "unexpected EPUB frame"},
		{"data after EPUB", append(append(frameBytes(frameResult, resultJSON(t, resultWire{})), frameBytes(frameEPUB, []byte("a"))...), frameBytes(frameResult, resultJSON(t, resultWire{}))...), 0, "unexpected result frame"},
		{"error after EPUB", append(append(frameBytes(frameResult, resultJSON(t, resultWire{})), frameBytes(frameEPUB, []byte("a"))...), frameBytes(frameError, []byte(`{"kind":"other","message":"x"}`))...), 2, "error frame after result"},
		{"malformed progress JSON", frameBytes(frameProgress, []byte("not json")), 0, "progress frame"},
		{"EOF before result", frameBytes(frameProgress, progressJSON), 0, errStoppedUnexpectedly.Error()},
		{"valid frames then nonzero exit", minimalSuccessStream(t), 2, errStoppedUnexpectedly.Error()},
	}
	for _, tc := range protoCases {
		t.Run(tc.name, func(t *testing.T) {
			res := runRaw(t, tc.stream, tc.exit)
			if res.err == nil || !strings.Contains(res.err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to contain %q", res.err, tc.want)
			}
		})
	}
}

func TestRunnerCloseDuringActiveAndWaitingRuns(t *testing.T) {
	gateJava(t)
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	t.Setenv("REFLOW_WORKER_PIDFILE", pidFile)

	runner, _ := modeRunner(t, 1, Options{Validate: true})
	pdf := simplePDF()
	baseline := runtime.NumGoroutine()

	activeCh := goRun(runner, context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
	child := waitInts(t, pidFile, 1)[0]

	entered := make(chan struct{})
	waitingCh := make(chan runResult, 1)
	go func() {
		close(entered)
		res, err := runner.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "waiting.pdf"})
		waitingCh <- runResult{res, err}
	}()
	<-entered

	if err := runner.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if processAlive(child) {
		t.Errorf("child %d still alive right after Close returned", child)
	}
	if err := runner.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}

	active := waitRun(t, activeCh)
	if !errors.Is(active.err, context.Canceled) {
		t.Errorf("active Run error = %v, want context.Canceled", active.err)
	}
	waiting := waitRun(t, waitingCh)
	if !errors.Is(waiting.err, context.Canceled) {
		t.Errorf("waiting Run error = %v, want context.Canceled", waiting.err)
	}

	_ = os.Remove(pidFile)
	_, err := runner.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "after.pdf"})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run after Close error = %v, want context.Canceled", err)
	}
	if _, ok := readInts(pidFile); ok {
		t.Error("Run after Close spawned a child")
	}
	waitGone(t, child)
	checkNoLeak(t, baseline)
}

func TestLifelineClosingStdinStopsChildAndGrandchild(t *testing.T) {
	javaPID, _ := gateJava(t)
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	t.Setenv("REFLOW_WORKER_PIDFILE", pidFile)

	argv := helperCommand("serve")
	cmd := exec.Command(argv[0], argv[1:]...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	pdf := simplePDF()
	req := request{Version: 1, Name: "book.pdf", Size: int64(len(pdf)), Validate: true}
	if _, err := stdin.Write(requestInput(t, req, pdf)); err != nil {
		t.Fatal(err)
	}
	java := waitInts(t, javaPID, 2)
	child := waitInts(t, pidFile, 1)[0]
	if java[1] != child {
		t.Errorf("java parent = %d, want child %d", java[1], child)
	}

	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	select {
	case <-waitCh:
	case <-time.After(6 * time.Second):
		t.Fatal("child did not exit after stdin closed")
	}
	waitGone(t, child, java[0])
}

func TestLifelineKillingParentStopsChildAndGrandchild(t *testing.T) {
	javaPID, _ := gateJava(t)
	pdfFile := filepath.Join(t.TempDir(), "book.pdf")
	if err := os.WriteFile(pdfFile, simplePDF(), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REFLOW_WORKER_PDF", pdfFile)
	t.Setenv("REFLOW_WORKER_PARENT_VALIDATE", "1")

	argv := helperCommand("parent")
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	java := waitInts(t, javaPID, 2)
	child := java[1]
	if !processAlive(child) {
		t.Fatalf("child %d not alive", child)
	}

	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	waitGone(t, child, java[0])
}

func TestRunnerPasswordStaysOutOfArgvEnvLogsAndErrors(t *testing.T) {
	const password = "super-secret-open-sesame-987"
	pdf := encryptedPDF(t, password)
	dump := filepath.Join(t.TempDir(), "dump.json")
	t.Setenv("REFLOW_WORKER_DUMP", dump)

	var logs strings.Builder
	runner, _ := modeRunner(t, 1, Options{
		Logf: func(format string, args ...any) { fmt.Fprintf(&logs, format, args...) },
	})

	result, err := runBytes(t, runner, pdf, convert.DocOptions{Name: "locked.pdf", Password: password})
	if err != nil {
		t.Fatalf("Run with password: %v", err)
	}
	if result.Pages != 1 {
		t.Errorf("pages = %d, want 1", result.Pages)
	}

	data, err := os.ReadFile(dump)
	if err != nil {
		t.Fatalf("read dump: %v", err)
	}
	if strings.Contains(string(data), password) {
		t.Error("password appears in child argv or environment")
	}
	if strings.Contains(logs.String(), password) {
		t.Error("password appears in logs")
	}

	const wrong = "wrong-password-should-not-leak-654"
	_, err = runBytes(t, runner, pdf, convert.DocOptions{Name: "locked.pdf", Password: wrong})
	if !errors.Is(err, ingest.ErrEncrypted) {
		t.Fatalf("wrong password error = %v, want ErrEncrypted", err)
	}
	if strings.Contains(err.Error(), wrong) {
		t.Error("password appears in returned error")
	}
	if strings.Contains(logs.String(), wrong) {
		t.Error("wrong password appears in logs")
	}
	if data, err := os.ReadFile(dump); err == nil && strings.Contains(string(data), wrong) {
		t.Error("wrong password appears in child argv or environment")
	}
}

func TestRunnerCloseTwiceAndRunAfterClose(t *testing.T) {
	runner, err := NewRunner(1, Options{Command: helperCommand("serve")})
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := runner.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	_, err = runner.Run(context.Background(), bytes.NewReader(simplePDF()), int64(len(simplePDF())), convert.DocOptions{Name: "book.pdf"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run after Close error = %v, want context.Canceled", err)
	}
}

// Close kills a child before the job's own context hears about it. The job must
// still report a cancellation, not a crash.
func TestRunnerCloseReportsCancelWhenJobContextLags(t *testing.T) {
	restore := afterClose
	afterClose = func(ctx context.Context, f func()) func() bool {
		return func() bool { return true }
	}
	t.Cleanup(func() { afterClose = restore })

	pidDir := t.TempDir()
	t.Setenv("REFLOW_WORKER_PIDDIR", pidDir)
	var logs strings.Builder
	runner, modeFile := modeRunner(t, 1, Options{
		Logf: func(format string, args ...any) { fmt.Fprintf(&logs, format, args...) },
	})
	setMode(t, modeFile, "hang")
	pdf := simplePDF()
	ch := goRun(runner, context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "one.pdf"})
	waitFor(t, "one child", func() bool { return len(mustReadDir(t, pidDir)) == 1 })

	if err := runner.Close(); err != nil {
		t.Fatal(err)
	}
	if res := waitRun(t, ch); !errors.Is(res.err, context.Canceled) {
		t.Errorf("Run error = %v, want context.Canceled", res.err)
	}
	if got := logs.String(); got != "" {
		t.Errorf("Close logged a crash: %s", got)
	}
}

func TestRunnerWaitingRunHonoursContextAndAtMostNChildren(t *testing.T) {
	pidDir := t.TempDir()
	t.Setenv("REFLOW_WORKER_PIDDIR", pidDir)
	runner, modeFile := modeRunner(t, 2, Options{})
	pdf := simplePDF()
	setMode(t, modeFile, "hang")

	baseline := runtime.NumGoroutine()
	ch1 := goRun(runner, context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "one.pdf"})
	ch2 := goRun(runner, context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "two.pdf"})

	countPIDs := func() int {
		entries, err := os.ReadDir(pidDir)
		if err != nil {
			return 0
		}
		return len(entries)
	}
	waitFor(t, "two children", func() bool { return countPIDs() == 2 })

	ctx3, cancel3 := context.WithCancel(context.Background())
	ch3 := goRun(runner, ctx3, bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "three.pdf"})
	cancel3()
	res3 := waitRun(t, ch3)
	if !errors.Is(res3.err, context.Canceled) {
		t.Errorf("waiting Run error = %v, want context.Canceled", res3.err)
	}
	if got := countPIDs(); got != 2 {
		t.Errorf("children = %d, want at most 2 (third must not spawn)", got)
	}

	// Close kills the two running children.
	if err := runner.Close(); err != nil {
		t.Fatal(err)
	}
	r1 := waitRun(t, ch1)
	r2 := waitRun(t, ch2)
	if !errors.Is(r1.err, context.Canceled) || !errors.Is(r2.err, context.Canceled) {
		t.Errorf("running errors = %v, %v, want context.Canceled", r1.err, r2.err)
	}
	for _, entry := range mustReadDir(t, pidDir) {
		pid, _ := strconv.Atoi(entry.Name())
		if processAlive(pid) {
			t.Errorf("child %d still alive", pid)
		}
	}
	checkNoLeak(t, baseline)
}

func mustReadDir(t *testing.T, dir string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

type markerContext struct {
	marker string
}

func (c markerContext) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c markerContext) Done() <-chan struct{}       { return nil }
func (c markerContext) Value(any) any               { return nil }
func (c markerContext) Err() error {
	if _, err := os.Stat(c.marker); err == nil {
		return context.Canceled
	}
	return nil
}

func TestRunnerCancelAfterChildExitDoesNotSignal(t *testing.T) {
	var signals []int
	old := killGroup
	killGroup = func(pid int) error {
		signals = append(signals, pid)
		return syscall.ESRCH
	}
	defer func() { killGroup = old }()

	dir := t.TempDir()
	raw := filepath.Join(dir, "raw")
	marker := filepath.Join(dir, "exited")
	resultData, err := json.Marshal(resultWire{Pages: 1})
	if err != nil {
		t.Fatal(err)
	}
	var stream []byte
	stream = append(stream, frameBytes(frameResult, resultData)...)
	stream = append(stream, frameBytes(frameEPUB, []byte("EPUB"))...)
	if err := os.WriteFile(raw, stream, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REFLOW_WORKER_RAW_FILE", raw)
	t.Setenv("REFLOW_WORKER_EXIT", "0")
	t.Setenv("REFLOW_WORKER_EXIT_MARKER", marker)

	runner, modeFile := modeRunner(t, 1, Options{})
	setMode(t, modeFile, "raw")
	pdf := simplePDF()
	_, err = runner.Run(markerContext{marker: marker}, bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want context.Canceled after child exit", err)
	}
	if len(signals) != 0 {
		t.Errorf("Run signalled after the child exited: %v", signals)
	}
	if err := runner.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if len(signals) != 0 {
		t.Errorf("Close signalled a reaped child: %v", signals)
	}
}

func TestJobKillAfterWaitDoesNotSignal(t *testing.T) {
	var signals []int
	old := killGroup
	killGroup = func(pid int) error {
		signals = append(signals, pid)
		return syscall.ESRCH
	}
	defer func() { killGroup = old }()

	cmd := exec.Command("sleep", "0")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sleep: %v", err)
	}
	j := &job{cmd: cmd, pid: cmd.Process.Pid, waitCh: make(chan struct{})}
	if err := j.waitProc(); err != nil {
		t.Fatalf("waitProc: %v", err)
	}
	j.kill()
	if len(signals) != 0 {
		t.Errorf("kill signalled a reaped PID: %v", signals)
	}
}

func minimalSuccessStream(t *testing.T) []byte {
	t.Helper()
	resultData, err := json.Marshal(resultWire{Pages: 1})
	if err != nil {
		t.Fatal(err)
	}
	var stream []byte
	stream = append(stream, frameBytes(frameResult, resultData)...)
	stream = append(stream, frameBytes(frameEPUB, []byte("EPUB"))...)
	return stream
}

func TestRunnerSuccessPathIsBoundedAfterEOF(t *testing.T) {
	oldGrace := successExitGrace
	successExitGrace = 40 * time.Millisecond
	defer func() { successExitGrace = oldGrace }()

	dir := t.TempDir()
	raw := filepath.Join(dir, "raw")
	pidFile := filepath.Join(dir, "child.pid")
	if err := os.WriteFile(raw, minimalSuccessStream(t), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REFLOW_WORKER_RAW_FILE", raw)
	t.Setenv("REFLOW_WORKER_EXIT", "0")
	t.Setenv("REFLOW_WORKER_PIDFILE", pidFile)

	runner, modeFile := modeRunner(t, 1, Options{})
	setMode(t, modeFile, "raw-linger")
	pdf := simplePDF()

	start := time.Now()
	_, err := runner.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
	if err == nil || err.Error() != errStoppedUnexpectedly.Error() {
		t.Fatalf("error = %v, want %q", err, errStoppedUnexpectedly.Error())
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Run took %v, want the bounded grace to fire quickly", elapsed)
	}
	child := waitInts(t, pidFile, 1)[0]
	waitGone(t, child)
}

func TestRunnerStderrDrainDoesNotHangOnLeftoverGrandchild(t *testing.T) {
	oldGrace := stderrDrainGrace
	stderrDrainGrace = 40 * time.Millisecond
	defer func() { stderrDrainGrace = oldGrace }()

	dir := t.TempDir()
	raw := filepath.Join(dir, "raw")
	grandchildPID := filepath.Join(dir, "grandchild.pid")
	if err := os.WriteFile(raw, minimalSuccessStream(t), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REFLOW_WORKER_RAW_FILE", raw)
	t.Setenv("REFLOW_WORKER_EXIT", "0")
	t.Setenv("REFLOW_WORKER_GRANDCHILD_PIDFILE", grandchildPID)

	runner, modeFile := modeRunner(t, 1, Options{})
	setMode(t, modeFile, "raw-stderr-grandchild")
	pdf := simplePDF()

	start := time.Now()
	res, err := runner.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if string(res.EPUB) != "EPUB" {
		t.Errorf("EPUB = %q, want EPUB", res.EPUB)
	}
	grandchild := waitInts(t, grandchildPID, 1)[0]
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Run took %v, want stderr drain to stop at its deadline", elapsed)
	}
	if !processAlive(grandchild) {
		t.Fatal("grandchild should still be alive holding stderr")
	}
	if err := syscall.Kill(grandchild, syscall.SIGKILL); err != nil {
		t.Fatalf("kill grandchild: %v", err)
	}
	waitGone(t, grandchild)
}

type errorReaderAt struct{ err error }

func (r errorReaderAt) ReadAt([]byte, int64) (int, error) { return 0, r.err }

type zeroReaderAt struct{}

func (zeroReaderAt) ReadAt(p []byte, off int64) (int, error) { return len(p), nil }

func TestRunnerInputWriteFailureWaitsForErrorFrame(t *testing.T) {
	runner, modeFile := modeRunner(t, 1, Options{})
	setMode(t, modeFile, "error-no-read")

	// 8 MiB is more than a pipe holds, so the parent is still writing when
	// the child closes its input, and sees EPIPE before the error frame.
	const size = 8 << 20
	for i := 0; i < 3; i++ {
		_, err := runner.Run(context.Background(), zeroReaderAt{}, size, convert.DocOptions{Name: "book.pdf"})
		if err == nil || err.Error() != "pdf requires a password: it is encrypted" {
			t.Fatalf("run %d: error = %v, want the child's error frame", i, err)
		}
		if !errors.Is(err, ingest.ErrEncrypted) {
			t.Fatalf("run %d: errors.Is(ErrEncrypted) = false", i)
		}
	}
}

func TestRunnerInputWriteFailureFallsBackAfterGrace(t *testing.T) {
	oldGrace := stdinFailGrace
	stdinFailGrace = 40 * time.Millisecond
	defer func() { stdinFailGrace = oldGrace }()

	pidFile := filepath.Join(t.TempDir(), "child.pid")
	t.Setenv("REFLOW_WORKER_PIDFILE", pidFile)
	runner, modeFile := modeRunner(t, 1, Options{})
	setMode(t, modeFile, "close-stdin-hang")

	start := time.Now()
	_, err := runner.Run(context.Background(), zeroReaderAt{}, 8<<20, convert.DocOptions{Name: "book.pdf"})
	if err == nil || err.Error() != errStoppedUnexpectedly.Error() {
		t.Fatalf("error = %v, want %q", err, errStoppedUnexpectedly.Error())
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Run took %v, want the fallback grace to fire quickly", elapsed)
	}
	child := waitInts(t, pidFile, 1)[0]
	waitGone(t, child)
}

func TestRunnerSourceReadFailureIsNotAnInputWriteFailure(t *testing.T) {
	oldGrace := stdinFailGrace
	stdinFailGrace = 5 * time.Second
	defer func() { stdinFailGrace = oldGrace }()

	runner, modeFile := modeRunner(t, 1, Options{})
	setMode(t, modeFile, "hang")

	start := time.Now()
	_, err := runner.Run(context.Background(), errorReaderAt{err: errors.New("disk on fire")}, 1024, convert.DocOptions{Name: "book.pdf"})
	if err == nil || !strings.Contains(err.Error(), "read source") || !strings.Contains(err.Error(), "disk on fire") {
		t.Fatalf("error = %v, want the source read failure", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Run took %v; a source failure should not wait for the input grace", elapsed)
	}
}

func TestRunnerCloseWaitsForActiveRunToUnwind(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	t.Setenv("REFLOW_WORKER_PIDFILE", pidFile)
	runner, modeFile := modeRunner(t, 1, Options{})
	setMode(t, modeFile, "hang")

	baseline := runtime.NumGoroutine()
	src := &blockingReaderAt{first: make(chan struct{}), release: make(chan struct{})}
	runCh := goRun(runner, context.Background(), src, 8<<20, convert.DocOptions{Name: "book.pdf"})
	select {
	case <-src.first:
	case <-time.After(5 * time.Second):
		t.Fatal("source was never read")
	}
	child := waitInts(t, pidFile, 1)[0]

	closeCh := make(chan error, 1)
	go func() { closeCh <- runner.Close() }()
	waitGone(t, child)
	select {
	case err := <-closeCh:
		t.Fatalf("Close returned (%v) before the active Run unwound", err)
	default:
	}

	close(src.release)
	res := waitRun(t, runCh)
	if !errors.Is(res.err, context.Canceled) {
		t.Errorf("Run error = %v, want context.Canceled", res.err)
	}
	select {
	case err := <-closeCh:
		if err != nil {
			t.Errorf("Close: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not return after Run unwound")
	}
	checkNoLeak(t, baseline)
}

func TestRunnerLogsKilledChildWithEmptyStderr(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	t.Setenv("REFLOW_WORKER_PIDFILE", pidFile)
	logs := make(chan string, 4)
	runner, modeFile := modeRunner(t, 1, Options{
		Logf: func(format string, args ...any) { logs <- fmt.Sprintf(format, args...) },
	})
	setMode(t, modeFile, "hang")
	pdf := simplePDF()

	runCh := goRun(runner, context.Background(), bytes.NewReader(pdf), int64(len(pdf)), convert.DocOptions{Name: "book.pdf"})
	if err := syscall.Kill(waitInts(t, pidFile, 1)[0], syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	res := waitRun(t, runCh)
	if !errors.Is(res.err, convert.ErrStopped) {
		t.Fatalf("error = %v, want convert.ErrStopped", res.err)
	}
	if got := convert.Explain(res.err); got != "The converter stopped unexpectedly. Try converting the file again." {
		t.Errorf("Explain = %q", got)
	}
	select {
	case line := <-logs:
		if !strings.Contains(line, "signal: killed") {
			t.Errorf("log = %q, want the exit status", line)
		}
	default:
		t.Error("a killed child left no trace in the log")
	}
}
