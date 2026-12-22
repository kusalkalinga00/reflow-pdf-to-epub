package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

var (
	e2eOnce     sync.Once
	e2eBinary   string
	e2eBuildErr error
	e2eBuildDir string
)

func TestMain(m *testing.M) {
	code := m.Run()
	if e2eBuildDir != "" {
		_ = os.RemoveAll(e2eBuildDir)
	}
	os.Exit(code)
}

func reflowBinary(t *testing.T) string {
	t.Helper()
	e2eOnce.Do(func() {
		dir, err := os.MkdirTemp("", "reflow-e2e-*")
		if err != nil {
			e2eBuildErr = err
			return
		}
		e2eBuildDir = dir
		path := filepath.Join(dir, "reflow")
		build := exec.Command("go", "build", "-trimpath", "-o", path, ".")
		out, err := build.CombinedOutput()
		if err != nil {
			e2eBuildErr = fmt.Errorf("build reflow: %v\n%s", err, out)
			return
		}
		e2eBinary = path
	})
	if e2eBuildErr != nil {
		t.Fatal(e2eBuildErr)
	}
	return e2eBinary
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func withEnv(base []string, kv ...string) []string {
	env := append([]string(nil), base...)
	for i := 0; i+1 < len(kv); i += 2 {
		key, val := kv[i], kv[i+1]
		prefix := key + "="
		replaced := false
		for j, entry := range env {
			if strings.HasPrefix(entry, prefix) {
				env[j] = prefix + val
				replaced = true
				break
			}
		}
		if !replaced {
			env = append(env, prefix+val)
		}
	}
	return env
}

type fakeTools struct {
	env    []string
	pidlog string
	gate   string
}

func setupFakeTools(t *testing.T) fakeTools {
	t.Helper()
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pidlog := filepath.Join(dir, "java.pids")
	gate := filepath.Join(dir, "gate")
	if err := os.WriteFile(gate, []byte("wait"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`#!/bin/sh
echo "$$ $PPID" >> %s
while [ -e %s ]; do
	sleep 0.02
done
printf '%%s' '{"messages":[],"checker":{"nFatal":0,"nError":0,"nWarning":0}}'
`, shellQuote(pidlog), shellQuote(gate))
	if err := os.WriteFile(filepath.Join(binDir, "java"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	jar := filepath.Join(dir, "epubcheck.jar")
	if err := os.WriteFile(jar, []byte("fake jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := withEnv(os.Environ(),
		"PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"EPUBCHECK_JAR", jar,
	)
	return fakeTools{env: env, pidlog: pidlog, gate: gate}
}

func readPIDLog(file string) [][2]int {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var out [][2]int
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		a, errA := strconv.Atoi(fields[0])
		b, errB := strconv.Atoi(fields[1])
		if errA != nil || errB != nil {
			continue
		}
		out = append(out, [2]int{a, b})
	}
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func waitPIDLog(t *testing.T, file string, count int) [][2]int {
	t.Helper()
	var got [][2]int
	waitFor(t, fmt.Sprintf("%d java processes", count), func() bool {
		got = readPIDLog(file)
		return len(got) >= count
	})
	return got[:count]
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

type serveOutput struct {
	mu    sync.Mutex
	lines []string
	url   string
	urlCh chan struct{}
	once  sync.Once
}

func (o *serveOutput) add(line string) {
	o.mu.Lock()
	o.lines = append(o.lines, line)
	if strings.HasPrefix(line, "reflow is listening on ") && o.url == "" {
		o.url = strings.TrimSpace(strings.TrimPrefix(line, "reflow is listening on "))
		o.mu.Unlock()
		o.once.Do(func() { close(o.urlCh) })
		return
	}
	o.mu.Unlock()
}

func (o *serveOutput) hasLine(want string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, line := range o.lines {
		if line == want {
			return true
		}
	}
	return false
}

func (o *serveOutput) snapshot() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.lines...)
}

type serveProc struct {
	cmd      *exec.Cmd
	out      *serveOutput
	stdoutR  *os.File
	scanDone chan struct{}
	waitCh   chan struct{}
	waitErr  error
	stderr   bytes.Buffer
	stopOnce sync.Once
}

func startServe(t *testing.T, bin string, env []string) *serveProc {
	t.Helper()
	cmd := exec.Command(bin, "serve", "-addr", "127.0.0.1:0", "-ocr=false")
	cmd.Env = env

	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	p := &serveProc{
		cmd:      cmd,
		out:      &serveOutput{urlCh: make(chan struct{})},
		stdoutR:  outR,
		scanDone: make(chan struct{}),
		waitCh:   make(chan struct{}),
	}
	cmd.Stdout = outW
	cmd.Stderr = &p.stderr
	if err := cmd.Start(); err != nil {
		outR.Close()
		outW.Close()
		t.Fatal(err)
	}
	outW.Close()

	go func() {
		defer close(p.waitCh)
		p.waitErr = cmd.Wait()
	}()
	go func() {
		defer close(p.scanDone)
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			p.out.add(sc.Text())
		}
	}()
	t.Cleanup(p.stop)

	select {
	case <-p.out.urlCh:
	case <-p.waitCh:
		t.Fatalf("serve exited before listening: %v\n%s", p.waitErr, p.stderrString())
	case <-time.After(10 * time.Second):
		t.Fatalf("serve did not start listening\n%s", p.stderrString())
	}
	waitFor(t, "serve startup messages", func() bool {
		return p.out.hasLine("press ctrl-c to stop")
	})
	return p
}

func (p *serveProc) stderrString() string {
	return p.stderr.String()
}

func (p *serveProc) baseURL() string {
	p.out.mu.Lock()
	defer p.out.mu.Unlock()
	return p.out.url
}

func (p *serveProc) stop() {
	p.stopOnce.Do(func() {
		select {
		case <-p.waitCh:
		default:
			_ = p.cmd.Process.Kill()
		}
		select {
		case <-p.waitCh:
		case <-time.After(5 * time.Second):
		}
		p.stdoutR.Close()
		select {
		case <-p.scanDone:
		case <-time.After(2 * time.Second):
		}
	})
}

func (p *serveProc) waitExit(t *testing.T, timeout time.Duration) error {
	t.Helper()
	select {
	case <-p.waitCh:
		select {
		case <-p.scanDone:
		case <-time.After(2 * time.Second):
		}
		return p.waitErr
	case <-time.After(timeout):
		t.Fatalf("serve did not exit within %v\n%s", timeout, p.stderrString())
		return nil
	}
}

func uploadJob(t *testing.T, client *http.Client, base string, pdf []byte) string {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", "book.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(pdf); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	resp, err := client.Post(base+"/api/jobs", w.FormDataContentType(), &body)
	if err != nil {
		t.Fatalf("post job: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		payload, _ := io.ReadAll(resp.Body)
		t.Fatalf("post job status = %d: %s", resp.StatusCode, payload)
	}
	var started struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	if started.ID == "" {
		t.Fatal("job has no id")
	}
	return started.ID
}

type jobPoll struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Pages int    `json:"pages"`
	Error string `json:"error"`
}

func getJob(t *testing.T, client *http.Client, base, id string) jobPoll {
	t.Helper()
	resp, err := client.Get(base + "/api/jobs/" + id)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	defer resp.Body.Close()
	var state jobPoll
	if err := json.NewDecoder(resp.Body).Decode(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func waitJobDone(t *testing.T, client *http.Client, base, id string) jobPoll {
	t.Helper()
	var last jobPoll
	waitFor(t, "job "+id+" done", func() bool {
		last = getJob(t, client, base, id)
		return last.State == "done" || last.State == "error" || last.State == "canceled"
	})
	if last.State != "done" {
		t.Fatalf("job ended in state %q: %s", last.State, last.Error)
	}
	return last
}

func downloadEPUB(t *testing.T, client *http.Client, base, id string) []byte {
	t.Helper()
	resp, err := client.Get(base + "/api/jobs/" + id + "/epub")
	if err != nil {
		t.Fatalf("get epub: %v", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("epub status = %d: %s", resp.StatusCode, data)
	}
	if !bytes.HasPrefix(data, []byte("PK")) {
		t.Fatalf("epub does not start with PK: %q", data[:min(8, len(data))])
	}
	return data
}

func TestServeEndToEndWithWorkerProcesses(t *testing.T) {
	bin := reflowBinary(t)
	tools := setupFakeTools(t)

	svc := startServe(t, bin, tools.env)

	// Startup messages stay the same.
	lines := svc.out.snapshot()
	if !svc.out.hasLine("epubcheck: validating every conversion") {
		t.Errorf("startup output missing validation message: %v", lines)
	}
	base := svc.baseURL()
	if !strings.HasPrefix(base, "http://127.0.0.1:") {
		t.Fatalf("base URL = %q", base)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	t.Cleanup(func() {
		// A passing run has already seen every process exit, and its PIDs may
		// belong to someone else by now.
		if !t.Failed() {
			return
		}
		for _, pair := range readPIDLog(tools.pidlog) {
			_ = syscall.Kill(-pair[1], syscall.SIGKILL)
			_ = syscall.Kill(pair[0], syscall.SIGKILL)
		}
		_ = os.Remove(tools.gate)
	})

	pdf := testpdf.Build(2)
	first := uploadJob(t, client, base, pdf)
	second := uploadJob(t, client, base, pdf)

	// Both jobs must reach the fake validator at once, which proves two
	// worker processes run in parallel.
	pairs := waitPIDLog(t, tools.pidlog, 2)
	if pairs[0][1] == pairs[1][1] {
		t.Errorf("both jobs used worker %d, want distinct workers", pairs[0][1])
	}
	if !processAlive(pairs[0][0]) || !processAlive(pairs[1][0]) {
		t.Fatalf("parallel java processes not alive: %v", pairs)
	}
	if err := os.Remove(tools.gate); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{first, second} {
		state := waitJobDone(t, client, base, id)
		if state.Pages != 2 {
			t.Errorf("job %s pages = %d, want 2", id, state.Pages)
		}
		downloadEPUB(t, client, base, id)
	}
	waitGone(t, pairs[0][0], pairs[0][1], pairs[1][0], pairs[1][1])

	// Cancel a running job: its worker and validator process must die.
	if err := os.WriteFile(tools.gate, []byte("wait"), 0o600); err != nil {
		t.Fatal(err)
	}
	cancelID := uploadJob(t, client, base, pdf)
	all := waitPIDLog(t, tools.pidlog, 3)
	cancelPair := all[2]
	req, err := http.NewRequest(http.MethodDelete, base+"/api/jobs/"+cancelID, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("cancel status = %d, want 204", resp.StatusCode)
	}
	waitGone(t, cancelPair[0], cancelPair[1])

	// SIGTERM during a job must stop the server and leave no process behind.
	uploadJob(t, client, base, pdf)
	all = waitPIDLog(t, tools.pidlog, 4)
	termPair := all[3]
	if err := svc.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := svc.waitExit(t, 12*time.Second); err != nil {
		t.Fatalf("serve exited with error after SIGTERM: %v\n%s", err, svc.stderrString())
	}
	waitGone(t, termPair[0], termPair[1])
	if !svc.out.hasLine("stopped") {
		t.Errorf("serve did not report a clean stop: %v", svc.out.snapshot())
	}
}
