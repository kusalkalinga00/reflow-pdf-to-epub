package web_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/score"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/web"
)

type kindleFunc func(context.Context, []byte) ([]byte, error)

func (f kindleFunc) Build(ctx context.Context, epub []byte) ([]byte, error) {
	return f(ctx, epub)
}

type httpResult struct {
	status int
	header http.Header
	body   []byte
	err    error
}

func fetchAZW3(srv *httptest.Server, id string) httpResult {
	return fetchAZW3Query(srv, id, "")
}

func fetchAZW3Query(srv *httptest.Server, id, query string) httpResult {
	url := srv.URL + "/api/jobs/" + id + "/azw3"
	if query != "" {
		url += "?" + query
	}
	resp, err := http.Get(url)
	if err != nil {
		return httpResult{err: err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return httpResult{status: resp.StatusCode, header: resp.Header.Clone(), err: err}
	}
	return httpResult{status: resp.StatusCode, header: resp.Header.Clone(), body: body}
}

func errorFields(t *testing.T, body []byte) (code, message string) {
	t.Helper()
	var payload struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("error body is not JSON: %v (%q)", err, body)
	}
	return payload.Code, payload.Error
}

func doneKindleServer(t *testing.T, builder web.KindleBuilder) (*httptest.Server, string) {
	t.Helper()
	return doneKindleServerWrapped(t, builder, nil)
}

func doneKindleServerWrapped(t *testing.T, builder web.KindleBuilder, wrap func(http.Handler) http.Handler) (*httptest.Server, string) {
	t.Helper()
	stub := &stubConverter{result: convert.Result{
		EPUB:     []byte("epub bytes"),
		Pages:    1,
		Chapters: []string{"One"},
		Quality:  score.Report{Score: 80, Tier: score.TierStructured},
	}}
	handler := web.New(stub, web.Options{Kindle: builder}).Handler()
	if wrap != nil {
		handler = wrap(handler)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	body, contentType := uploadWithPassword(t, "book.pdf", []byte("%PDF-1.4\n%%EOF\n"), "")
	resp, err := http.Post(srv.URL+"/api/jobs", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("start status = %d, want 202", resp.StatusCode)
	}
	var started struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	waitForJob(t, srv, started.ID, "done")
	return srv, started.ID
}

func TestKindleUnknownJobIsNotFound(t *testing.T) {
	srv, _ := doneKindleServer(t, kindleFunc(func(context.Context, []byte) ([]byte, error) {
		return []byte("azw3"), nil
	}))

	got := fetchAZW3(srv, "nope")
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", got.status)
	}
	code, _ := errorFields(t, got.body)
	if code != "not-found" {
		t.Errorf("code = %q, want not-found", code)
	}
}

func TestKindleRunningJobIsNotReady(t *testing.T) {
	stub := &progressConverter{
		started: make(chan struct{}),
		release: make(chan struct{}),
		result: convert.Result{
			EPUB:     []byte("epub"),
			Pages:    1,
			Chapters: []string{"One"},
			Quality:  score.Report{Score: 80, Tier: score.TierStructured},
		},
	}
	builder := kindleFunc(func(context.Context, []byte) ([]byte, error) {
		return []byte("azw3"), nil
	})
	srv := httptest.NewServer(web.New(stub, web.Options{Kindle: builder}).Handler())
	t.Cleanup(srv.Close)
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(stub.release) }) }
	t.Cleanup(release)

	started := postJob(t, srv, []byte("%PDF-1.4\n%%EOF\n"), "")
	select {
	case <-stub.started:
	case <-time.After(5 * time.Second):
		t.Fatal("converter never started")
	}

	got := fetchAZW3(srv, started.ID)
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.status != http.StatusConflict {
		t.Fatalf("status = %d, want 409", got.status)
	}
	code, _ := errorFields(t, got.body)
	if code != "not-ready" {
		t.Errorf("code = %q, want not-ready", code)
	}

	release()
	done := waitForJob(t, srv, started.ID, "done")
	if !done.Kindle {
		t.Error("done job with a builder does not report kindle:true")
	}
}

func TestKindleUnavailableWithoutABuilder(t *testing.T) {
	stub := &stubConverter{result: convert.Result{
		EPUB:     []byte("epub"),
		Pages:    1,
		Chapters: []string{"One"},
		Quality:  score.Report{Score: 80, Tier: score.TierStructured},
	}}
	srv := httptest.NewServer(web.New(stub, web.Options{}).Handler())
	t.Cleanup(srv.Close)

	started := postJob(t, srv, []byte("%PDF-1.4\n%%EOF\n"), "")
	done := waitForJob(t, srv, started.ID, "done")
	if done.Kindle {
		t.Error("job without a builder reports kindle:true")
	}

	got := fetchAZW3(srv, started.ID)
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", got.status)
	}
	code, _ := errorFields(t, got.body)
	if code != "kindle-unavailable" {
		t.Errorf("code = %q, want kindle-unavailable", code)
	}
}

func TestKindleFailedBuildReturnsKindleFailed(t *testing.T) {
	builder := kindleFunc(func(context.Context, []byte) ([]byte, error) {
		return nil, errors.New("kindling failed")
	})
	srv, id := doneKindleServer(t, builder)

	got := fetchAZW3(srv, id)
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.status != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", got.status)
	}
	code, message := errorFields(t, got.body)
	if code != "kindle-failed" {
		t.Errorf("code = %q, want kindle-failed", code)
	}
	want := "The Kindle file could not be made. The EPUB is not affected."
	if message != want {
		t.Errorf("message = %q, want %q", message, want)
	}
}

func TestKindleDeadlineReturnsTimeout(t *testing.T) {
	builder := kindleFunc(func(context.Context, []byte) ([]byte, error) {
		return nil, fmt.Errorf("builder: %w", context.DeadlineExceeded)
	})
	srv, id := doneKindleServer(t, builder)

	got := fetchAZW3(srv, id)
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.status != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504", got.status)
	}
	code, _ := errorFields(t, got.body)
	if code != "timeout" {
		t.Errorf("code = %q, want timeout", code)
	}
}

func TestKindleSuccessHeadersAndFilename(t *testing.T) {
	builder := kindleFunc(func(context.Context, []byte) ([]byte, error) {
		return []byte("azw3 bytes"), nil
	})
	stub := &stubConverter{result: convert.Result{
		EPUB:     []byte("epub"),
		Pages:    1,
		Chapters: []string{"One"},
		Quality:  score.Report{Score: 80, Tier: score.TierStructured},
	}}
	srv := httptest.NewServer(web.New(stub, web.Options{Kindle: builder}).Handler())
	t.Cleanup(srv.Close)

	cases := []struct {
		upload   string
		wantName string
		wantEpub string
	}{
		{"book.pdf", "book.azw3", "book.epub"},
		{"My Book: 1.pdf", "My Book_ 1.azw3", "My Book_ 1.epub"},
	}
	for _, tc := range cases {
		body, contentType := uploadWithPassword(t, tc.upload, []byte("%PDF-1.4\n%%EOF\n"), "")
		resp, err := http.Post(srv.URL+"/api/jobs", contentType, body)
		if err != nil {
			t.Fatal(err)
		}
		var started struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&started); err != nil {
			resp.Body.Close()
			t.Fatal(err)
		}
		resp.Body.Close()
		waitForJob(t, srv, started.ID, "done")

		epubResp, err := http.Get(srv.URL + "/api/jobs/" + started.ID + "/epub")
		if err != nil {
			t.Fatal(err)
		}
		epubName := epubResp.Header.Get("Content-Disposition")
		epubResp.Body.Close()
		if !strings.Contains(epubName, fmt.Sprintf("filename=%q", tc.wantEpub)) {
			t.Errorf("upload %q epub disposition = %q, want %q", tc.upload, epubName, tc.wantEpub)
		}

		got := fetchAZW3(srv, started.ID)
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.status != http.StatusOK {
			t.Fatalf("upload %q status = %d, want 200", tc.upload, got.status)
		}
		if ct := got.header.Get("Content-Type"); ct != "application/vnd.amazon.mobi8-ebook" {
			t.Errorf("content type = %q", ct)
		}
		wantDisposition := fmt.Sprintf(`attachment; filename=%q`, tc.wantName)
		if cd := got.header.Get("Content-Disposition"); cd != wantDisposition {
			t.Errorf("content disposition = %q, want %q", cd, wantDisposition)
		}
		if cl := got.header.Get("Content-Length"); cl != fmt.Sprint(len("azw3 bytes")) {
			t.Errorf("content length = %q, want %d", cl, len("azw3 bytes"))
		}
		if string(got.body) != "azw3 bytes" {
			t.Errorf("body = %q, want azw3 bytes", got.body)
		}
	}
}

func TestKindleBuildsOnceUnderConcurrencyAndCaches(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce, releaseOnce sync.Once
	releaseBuild := func() { releaseOnce.Do(func() { close(release) }) }
	builder := kindleFunc(func(ctx context.Context, epub []byte) ([]byte, error) {
		calls.Add(1)
		startedOnce.Do(func() { close(started) })
		select {
		case <-release:
			if string(epub) != "epub bytes" {
				return nil, fmt.Errorf("builder got %q", epub)
			}
			return []byte("azw3 bytes"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	srv, id := doneKindleServer(t, builder)
	t.Cleanup(releaseBuild)

	const clients = 4
	results := make(chan httpResult, clients)
	go func() { results <- fetchAZW3(srv, id) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("builder never started")
	}

	// The job lock must not be held while the builder runs.
	statusDone := make(chan httpResult, 1)
	go func() { statusDone <- getStatus(srv, id) }()
	select {
	case got := <-statusDone:
		if got.err != nil || got.status != http.StatusOK {
			t.Fatalf("status during build: err=%v status=%d", got.err, got.status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("job status blocked while the Kindle build was running")
	}

	for i := 1; i < clients; i++ {
		go func() { results <- fetchAZW3(srv, id) }()
	}
	releaseBuild()

	for i := 0; i < clients; i++ {
		got := <-results
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.status != http.StatusOK || string(got.body) != "azw3 bytes" {
			t.Errorf("concurrent response = %d %q", got.status, got.body)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("builder calls = %d, want 1", got)
	}

	again := fetchAZW3(srv, id)
	if again.err != nil {
		t.Fatal(again.err)
	}
	if again.status != http.StatusOK || string(again.body) != "azw3 bytes" {
		t.Errorf("cached response = %d %q", again.status, again.body)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("builder calls after cached request = %d, want 1", got)
	}
}

func getStatus(srv *httptest.Server, id string) httpResult {
	resp, err := http.Get(srv.URL + "/api/jobs/" + id)
	if err != nil {
		return httpResult{err: err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return httpResult{status: resp.StatusCode, err: err}
	}
	return httpResult{status: resp.StatusCode, header: resp.Header.Clone(), body: body}
}

func TestKindleLeavingClientDoesNotFailOthers(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce, startedOnce sync.Once
	releaseBuild := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseBuild)
	ctxCh := make(chan context.Context, 1)
	builder := kindleFunc(func(ctx context.Context, epub []byte) ([]byte, error) {
		calls.Add(1)
		startedOnce.Do(func() { close(started) })
		ctxCh <- ctx
		select {
		case <-release:
			return []byte("azw3 bytes"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})

	firstDone := make(chan struct{}, 1)
	secondEntered := make(chan string, 1)
	srv, id := doneKindleServerWrapped(t, builder, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			who := r.URL.Query().Get("who")
			if who == "second" && strings.HasSuffix(r.URL.Path, "/azw3") {
				secondEntered <- who
			}
			next.ServeHTTP(w, r)
			if who == "first" {
				firstDone <- struct{}{}
			}
		})
	})

	reqCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, srv.URL+"/api/jobs/"+id+"/azw3?who=first", nil)
	if err != nil {
		t.Fatal(err)
	}
	first := make(chan error, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			first <- err
			return
		}
		resp.Body.Close()
		first <- nil
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("builder never started")
	}
	buildCtx := <-ctxCh

	cancel()
	select {
	case <-firstDone:
	case <-time.After(5 * time.Second):
		t.Fatal("server never noticed the first client leaving")
	}
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("first client request never finished")
	}

	if err := buildCtx.Err(); err != nil {
		t.Fatalf("build context ended after first client left: %v", err)
	}
	select {
	case <-buildCtx.Done():
		t.Fatal("build context is canceled after the first client left")
	default:
	}

	second := make(chan httpResult, 1)
	go func() { second <- fetchAZW3Query(srv, id, "who=second") }()
	select {
	case who := <-secondEntered:
		if who != "second" {
			t.Fatalf("unexpected request tagged %q", who)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second request never reached the server")
	}
	select {
	case got := <-second:
		t.Fatalf("second client returned before the build was released: %d %q", got.status, got.body)
	case <-time.After(300 * time.Millisecond):
	}

	releaseBuild()
	got := <-second
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.status != http.StatusOK || string(got.body) != "azw3 bytes" {
		t.Errorf("response after first client left = %d %q", got.status, got.body)
	}
	if calls.Load() != 1 {
		t.Errorf("builder calls = %d, want 1", calls.Load())
	}
}

func TestKindleRetriesAfterFailure(t *testing.T) {
	var calls atomic.Int32
	builder := kindleFunc(func(context.Context, []byte) ([]byte, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("first build failed")
		}
		return []byte("azw3 bytes"), nil
	})
	srv, id := doneKindleServer(t, builder)

	first := fetchAZW3(srv, id)
	if first.err != nil {
		t.Fatal(first.err)
	}
	if first.status != http.StatusInternalServerError {
		t.Fatalf("first status = %d, want 500", first.status)
	}
	code, _ := errorFields(t, first.body)
	if code != "kindle-failed" {
		t.Errorf("first code = %q, want kindle-failed", code)
	}

	second := fetchAZW3(srv, id)
	if second.err != nil {
		t.Fatal(second.err)
	}
	if second.status != http.StatusOK || string(second.body) != "azw3 bytes" {
		t.Errorf("retry = %d %q, want 200 azw3 bytes", second.status, second.body)
	}
	if calls.Load() != 2 {
		t.Errorf("builder calls = %d, want 2", calls.Load())
	}

	third := fetchAZW3(srv, id)
	if third.err != nil {
		t.Fatal(third.err)
	}
	if third.status != http.StatusOK || string(third.body) != "azw3 bytes" {
		t.Errorf("cached = %d %q", third.status, third.body)
	}
	if calls.Load() != 2 {
		t.Errorf("builder calls after cache = %d, want 2", calls.Load())
	}
}

func TestKindlePanicIsRecoveredAndCanRetry(t *testing.T) {
	var calls atomic.Int32
	builder := kindleFunc(func(context.Context, []byte) ([]byte, error) {
		if calls.Add(1) == 1 {
			panic("kindling exploded")
		}
		return []byte("azw3 bytes"), nil
	})
	srv, id := doneKindleServer(t, builder)

	first := fetchAZW3(srv, id)
	if first.err != nil {
		t.Fatal(first.err)
	}
	if first.status != http.StatusInternalServerError {
		t.Fatalf("first status = %d, want 500", first.status)
	}
	code, message := errorFields(t, first.body)
	if code != "kindle-failed" {
		t.Errorf("code = %q, want kindle-failed", code)
	}
	if message != "The Kindle file could not be made. The EPUB is not affected." {
		t.Errorf("message = %q", message)
	}

	second := fetchAZW3(srv, id)
	if second.err != nil {
		t.Fatal(second.err)
	}
	if second.status != http.StatusOK || string(second.body) != "azw3 bytes" {
		t.Errorf("after panic = %d %q, want 200 azw3 bytes", second.status, second.body)
	}
	if calls.Load() != 2 {
		t.Errorf("builder calls = %d, want 2", calls.Load())
	}
}

func TestKindleDeleteCancelsBuild(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	release := make(chan struct{})
	var startedOnce, releaseOnce sync.Once
	startedDone := func() { startedOnce.Do(func() { close(started) }) }
	releaseBuild := func() { releaseOnce.Do(func() { close(release) }) }
	builder := kindleFunc(func(ctx context.Context, epub []byte) ([]byte, error) {
		startedDone()
		select {
		case <-ctx.Done():
			close(canceled)
			return nil, ctx.Err()
		case <-release:
			return []byte("azw3 bytes"), nil
		}
	})
	srv, id := doneKindleServer(t, builder)
	t.Cleanup(releaseBuild)

	waiting := make(chan httpResult, 1)
	go func() { waiting <- fetchAZW3(srv, id) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("builder never started")
	}

	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/jobs/"+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", resp.StatusCode)
	}

	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("DELETE did not cancel the running Kindle build")
	}

	got := <-waiting
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.status != http.StatusNotFound {
		t.Errorf("waiting status after delete = %d, want 404", got.status)
	}
	if code, _ := errorFields(t, got.body); code != "not-found" {
		t.Errorf("waiting code after delete = %q, want not-found", code)
	}

	releaseBuild()
	if status := getStatus(srv, id); status.err != nil || status.status != http.StatusNotFound {
		t.Errorf("status after delete = %v %d, want 404", status.err, status.status)
	}
}

func TestKindleBuildsOneAtATimePerServer(t *testing.T) {
	var calls atomic.Int32
	var mu sync.Mutex
	active, maxActive := 0, 0
	firstStarted := make(chan struct{})
	secondCalled := make(chan struct{})
	releaseFirst := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseFirst) }) }
	t.Cleanup(release)

	var secondOnce sync.Once
	builder := kindleFunc(func(ctx context.Context, epub []byte) ([]byte, error) {
		n := calls.Add(1)
		mu.Lock()
		active++
		if active > maxActive {
			maxActive = active
		}
		mu.Unlock()
		defer func() {
			mu.Lock()
			active--
			mu.Unlock()
		}()
		if n == 1 {
			close(firstStarted)
			select {
			case <-releaseFirst:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		} else if n == 2 {
			secondOnce.Do(func() { close(secondCalled) })
		}
		return []byte("azw3 bytes"), nil
	})

	stub := &stubConverter{result: convert.Result{
		EPUB:     []byte("epub bytes"),
		Pages:    1,
		Chapters: []string{"One"},
		Quality:  score.Report{Score: 80, Tier: score.TierStructured},
	}}
	entered := make(chan string, 4)
	inner := web.New(stub, web.Options{Kindle: builder}).Handler()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if who := r.URL.Query().Get("who"); who != "" && strings.HasSuffix(r.URL.Path, "/azw3") {
			entered <- who
		}
		inner.ServeHTTP(w, r)
	})
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	idA, idB := finishedJob(t, srv), finishedJob(t, srv)
	first := make(chan httpResult, 1)
	go func() { first <- fetchAZW3(srv, idA) }()
	select {
	case <-firstStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("first build never started")
	}

	second := make(chan httpResult, 1)
	go func() { second <- fetchAZW3Query(srv, idB, "who=second") }()
	select {
	case who := <-entered:
		if who != "second" {
			t.Fatalf("unexpected request tagged %q", who)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second request never reached the server")
	}

	// The first build is held while the second request is in flight: its
	// builder must not be called until the server's single build slot frees.
	select {
	case <-secondCalled:
		release()
		t.Fatal("second job's builder ran while the first build still held the server slot")
	case <-time.After(500 * time.Millisecond):
	}

	release()
	select {
	case <-secondCalled:
	case <-time.After(5 * time.Second):
		t.Fatal("second builder never ran after the first build was released")
	}

	gotA := <-first
	gotB := <-second
	if gotA.err != nil || gotA.status != http.StatusOK {
		t.Errorf("first response = %v %d", gotA.err, gotA.status)
	}
	if gotB.err != nil || gotB.status != http.StatusOK {
		t.Errorf("second response = %v %d", gotB.err, gotB.status)
	}
	mu.Lock()
	max := maxActive
	mu.Unlock()
	if max != 1 {
		t.Errorf("max simultaneous builds = %d, want 1", max)
	}
	if calls.Load() != 2 {
		t.Errorf("builder calls = %d, want 2", calls.Load())
	}
}

func finishedJob(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	body, contentType := uploadWithPassword(t, "book.pdf", []byte("%PDF-1.4\n%%EOF\n"), "")
	resp, err := http.Post(srv.URL+"/api/jobs", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	var started struct {
		ID string `json:"id"`
	}
	decodeErr := json.NewDecoder(resp.Body).Decode(&started)
	resp.Body.Close()
	if decodeErr != nil {
		t.Fatal(decodeErr)
	}
	waitForJob(t, srv, started.ID, "done")
	return started.ID
}
