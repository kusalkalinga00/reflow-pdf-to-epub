package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
)

type testConverter struct{}

func (testConverter) Run(context.Context, io.ReaderAt, int64, convert.DocOptions) (convert.Result, error) {
	return convert.Result{
		EPUB:     []byte("epub"),
		Pages:    1,
		Chapters: []string{"One"},
	}, nil
}

type testKindleFunc func(context.Context, []byte) ([]byte, error)

func (f testKindleFunc) Build(ctx context.Context, epub []byte) ([]byte, error) {
	return f(ctx, epub)
}

func newTestKindleServer(t *testing.T, builder KindleBuilder, timeout time.Duration) (*httptest.Server, *Server) {
	t.Helper()
	s := New(testConverter{}, Options{Kindle: builder})
	s.kindleTimeout = timeout
	j := &job{
		id:            "job1",
		name:          "book.pdf",
		state:         jobDone,
		epub:          []byte("epub"),
		kindleEnabled: true,
		finished:      time.Now(),
	}
	if !s.jobs.add(j) {
		t.Fatal("could not add job to store")
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv, s
}

func fetchTestAZW3(t *testing.T, srv *httptest.Server, id string) (int, []byte) {
	t.Helper()
	status, body, err := fetchTestAZW3Raw(srv, id)
	if err != nil {
		t.Fatal(err)
	}
	return status, body
}

func fetchTestAZW3Raw(srv *httptest.Server, id string) (int, []byte, error) {
	resp, err := http.Get(srv.URL + "/api/jobs/" + id + "/azw3")
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

func testErrorCode(t *testing.T, body []byte) string {
	t.Helper()
	var payload struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("error body is not JSON: %v (%q)", err, body)
	}
	return payload.Code
}

func TestKindleKilledAtDeadlineReturnsTimeout(t *testing.T) {
	builder := testKindleFunc(func(ctx context.Context, epub []byte) ([]byte, error) {
		<-ctx.Done()
		return nil, errors.New("signal: killed")
	})
	srv, _ := newTestKindleServer(t, builder, 40*time.Millisecond)

	status, body := fetchTestAZW3(t, srv, "job1")
	if status != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504 (%s)", status, body)
	}
	if code := testErrorCode(t, body); code != "timeout" {
		t.Errorf("code = %q, want timeout", code)
	}
}

func TestKindleFinishedFileSurvivesExpiredContext(t *testing.T) {
	var calls atomic.Int32
	builder := testKindleFunc(func(ctx context.Context, epub []byte) ([]byte, error) {
		calls.Add(1)
		<-ctx.Done()
		return []byte("azw3 bytes"), nil
	})
	srv, _ := newTestKindleServer(t, builder, 40*time.Millisecond)

	status, body := fetchTestAZW3(t, srv, "job1")
	if status != http.StatusOK || string(body) != "azw3 bytes" {
		t.Fatalf("response = %d %q, want 200 azw3 bytes", status, body)
	}
	status, body = fetchTestAZW3(t, srv, "job1")
	if status != http.StatusOK || string(body) != "azw3 bytes" {
		t.Errorf("cached response = %d %q, want 200 azw3 bytes", status, body)
	}
	if calls.Load() != 1 {
		t.Errorf("builder calls = %d, want 1", calls.Load())
	}
}

func TestKindleEvictionCancelsRunningBuild(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce, startedOnce, canceledOnce sync.Once
	releaseBuild := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseBuild)

	builder := testKindleFunc(func(ctx context.Context, epub []byte) ([]byte, error) {
		startedOnce.Do(func() { close(started) })
		select {
		case <-ctx.Done():
			canceledOnce.Do(func() { close(canceled) })
			return nil, ctx.Err()
		case <-release:
			return []byte("azw3 bytes"), nil
		}
	})
	srv, s := newTestKindleServer(t, builder, 2*time.Minute)

	j1, ok := s.jobs.get("job1")
	if !ok {
		t.Fatal("job1 missing from store")
	}
	s.jobs.mu.Lock()
	s.jobs.max = 1
	s.jobs.mu.Unlock()

	type fetchResult struct {
		status int
		body   []byte
		err    error
	}
	result := make(chan fetchResult, 1)
	go func() {
		status, body, err := fetchTestAZW3Raw(srv, "job1")
		result <- fetchResult{status: status, body: body, err: err}
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("builder never started")
	}

	j2 := &job{
		id:            "job2",
		name:          "book.pdf",
		state:         jobDone,
		epub:          []byte("epub"),
		kindleEnabled: true,
		finished:      time.Now(),
	}
	if !s.jobs.add(j2) {
		t.Fatal("adding job2 failed")
	}
	if _, ok := s.jobs.get("job1"); ok {
		t.Fatal("job1 was not evicted from the store")
	}

	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		releaseBuild()
		t.Fatal("eviction did not cancel the running Kindle build")
	}

	j1.mu.Lock()
	closed := j1.closed
	j1.mu.Unlock()
	if !closed {
		t.Error("evicted job was not marked closed")
	}

	got := <-result
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.status != http.StatusNotFound {
		t.Errorf("status after eviction = %d, want 404", got.status)
	}
	if code := testErrorCode(t, got.body); code != "not-found" {
		t.Errorf("code after eviction = %q, want not-found", code)
	}
}

func TestKindleClosedJobDoesNotStartBuild(t *testing.T) {
	var calls atomic.Int32
	builder := testKindleFunc(func(ctx context.Context, epub []byte) ([]byte, error) {
		calls.Add(1)
		return []byte("azw3 bytes"), nil
	})
	srv, s := newTestKindleServer(t, builder, time.Minute)

	j, ok := s.jobs.get("job1")
	if !ok {
		t.Fatal("job1 missing from store")
	}
	j.cancelKindleBuild()

	status, body := fetchTestAZW3(t, srv, "job1")
	if status != http.StatusNotFound {
		t.Fatalf("status for closed job = %d, want 404", status)
	}
	if code := testErrorCode(t, body); code != "not-found" {
		t.Errorf("code for closed job = %q, want not-found", code)
	}
	if calls.Load() != 0 {
		t.Errorf("builder calls for closed job = %d, want 0", calls.Load())
	}
}
