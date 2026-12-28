package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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
	resp, err := http.Get(srv.URL + "/api/jobs/" + id + "/azw3")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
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
