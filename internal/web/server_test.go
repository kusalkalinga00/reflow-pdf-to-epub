package web_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ingest"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/score"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/web"
)

func newServer(t *testing.T, opts web.Options) *httptest.Server {
	t.Helper()

	converter, err := convert.New(convert.Options{})
	if err != nil {
		t.Fatalf("convert.New: %v", err)
	}
	t.Cleanup(func() { _ = converter.Close() })

	srv := httptest.NewServer(web.New(converter, opts).Handler())
	t.Cleanup(srv.Close)
	return srv
}

func uploadBody(t *testing.T, name string, data []byte) (*bytes.Buffer, string) {
	t.Helper()

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)

	part, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	return &buf, w.FormDataContentType()
}

func TestIndexServesTheUI(t *testing.T) {
	srv := newServer(t, web.Options{})

	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Errorf("content type = %q, want HTML", ct)
	}

	body, _ := io.ReadAll(resp.Body)
	for _, want := range []string{
		"Reflow",
		"Drop a PDF. Get a book that fits your screen.",
		"Choose a PDF",
		"Source on GitHub",
		"Converted in memory. Nothing is saved.",
		"Reflow: PDF to EPUB 3",
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("page is missing %q", want)
		}
	}
}

func servedFile(t *testing.T, srv *httptest.Server, path string) string {
	t.Helper()

	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatalf("get %s: %v", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get %s = %d, want 200", path, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(body)
}

func TestAppScriptIDsExistInIndex(t *testing.T) {
	srv := newServer(t, web.Options{})
	index := servedFile(t, srv, "/")
	script := servedFile(t, srv, "/app.js")

	lookup := regexp.MustCompile(`getElementById\("([^"]+)"\)`)
	matches := lookup.FindAllStringSubmatch(script, -1)
	if len(matches) == 0 {
		t.Fatal("app.js has no getElementById lookups")
	}
	for _, match := range matches {
		id := match[1]
		if !strings.Contains(index, `id="`+id+`"`) {
			t.Errorf("app.js looks up #%s, but index.html has no such id", id)
		}
	}
}

func TestIndexHasNoInlineStyleOrScript(t *testing.T) {
	srv := newServer(t, web.Options{})
	index := servedFile(t, srv, "/")
	lower := strings.ToLower(index)

	if strings.Contains(lower, "<style") {
		t.Error("index.html has a <style> element")
	}
	if regexp.MustCompile(`\sstyle\s*=`).MatchString(lower) {
		t.Error("index.html has a style attribute")
	}
	if regexp.MustCompile(`\son[a-z]+\s*=`).MatchString(lower) {
		t.Error("index.html has an inline event handler")
	}
	if strings.Contains(lower, "javascript:") {
		t.Error("index.html has a javascript: URL")
	}

	scriptTag := regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	tags := scriptTag.FindAllStringSubmatch(index, -1)
	if len(tags) == 0 {
		t.Fatal("index.html does not load a script")
	}
	for _, tag := range tags {
		if !strings.Contains(strings.ToLower(tag[1]), "src=") {
			t.Errorf("script tag has no src: %q", tag[0])
		}
		if strings.TrimSpace(tag[2]) != "" {
			t.Errorf("script tag has inline content: %q", tag[0])
		}
	}
}

func TestEveryServerErrorCodeIsHandledInEngineJS(t *testing.T) {
	srv := newServer(t, web.Options{})
	script := servedFile(t, srv, "/engine.js")

	// Read the codes from the handlers, so a new one cannot be forgotten here.
	sent := regexp.MustCompile(`writeError\(w, [^,]+, "([a-z-]+)"|return "([a-z-]+)"`)
	codes := map[string]bool{}
	for _, name := range []string{"server.go", "jobs.go", "kindle.go"} {
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range sent.FindAllStringSubmatch(string(source), -1) {
			codes[match[1]+match[2]] = true
		}
	}
	if len(codes) < 14 {
		t.Fatalf("found only %d error codes in the handlers: %v", len(codes), codes)
	}
	for code := range codes {
		if !strings.Contains(script, `"`+code+`"`) {
			t.Errorf("engine.js does not handle error code %q", code)
		}
	}
}

func TestHealth(t *testing.T) {
	srv := newServer(t, web.Options{})

	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestConvertReturnsAnEPUB(t *testing.T) {
	srv := newServer(t, web.Options{})

	body, contentType := uploadBody(t, "book.pdf", testpdf.Build(2))
	resp, err := http.Post(srv.URL+"/api/convert", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d: %s", resp.StatusCode, payload)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/epub+zip" {
		t.Errorf("content type = %q", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, `filename="book.epub"`) {
		t.Errorf("content disposition = %q", cd)
	}
	if pages := resp.Header.Get("X-Reflow-Pages"); pages != "2" {
		t.Errorf("pages header = %q, want 2", pages)
	}
	if chapters := resp.Header.Get("X-Reflow-Chapters"); chapters == "" || chapters == "0" {
		t.Errorf("chapters header = %q", chapters)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("response is not a ZIP: %v", err)
	}
	if zr.File[0].Name != "mimetype" {
		t.Errorf("first entry = %q, want mimetype", zr.File[0].Name)
	}
}

func TestConvertReportsQuality(t *testing.T) {
	srv := newServer(t, web.Options{})

	body, contentType := uploadBody(t, "book.pdf", testpdf.Build(2))
	resp, err := http.Post(srv.URL+"/api/convert", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	tier := resp.Header.Get("X-Reflow-Tier")
	if tier != "T1" && tier != "T2" {
		t.Errorf("tier = %q, want T1 or T2", tier)
	}

	scoreHeader := resp.Header.Get("X-Reflow-Score")
	value, err := strconv.Atoi(scoreHeader)
	if err != nil {
		t.Fatalf("score header %q is not a number", scoreHeader)
	}
	if value < 0 || value > 100 {
		t.Errorf("score = %d, want within [0,100]", value)
	}

	encoded := resp.Header.Get("X-Reflow-Report")
	if encoded == "" {
		t.Fatal("no report header")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("report header is not base64: %v", err)
	}
	var report struct {
		Score int
		Tier  string
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("report is not JSON: %v", err)
	}
	if report.Score != value || report.Tier != tier {
		t.Errorf("report = %+v, want score %d tier %q", report, value, tier)
	}
}

func TestConvertRejectsNonPDF(t *testing.T) {
	srv := newServer(t, web.Options{})

	body, contentType := uploadBody(t, "notes.txt", []byte("this is not a pdf"))
	resp, err := http.Post(srv.URL+"/api/convert", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", resp.StatusCode)
	}

	var payload struct{ Error string }
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("error body is not JSON: %v", err)
	}
	if !strings.Contains(payload.Error, "not a readable PDF") {
		t.Errorf("error = %q", payload.Error)
	}
}

func TestConvertRejectsOversizedUpload(t *testing.T) {
	srv := newServer(t, web.Options{MaxUpload: 200})

	body, contentType := uploadBody(t, "book.pdf", testpdf.Build(1))
	resp, err := http.Post(srv.URL+"/api/convert", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", resp.StatusCode)
	}
}

func TestConvertWithoutAFile(t *testing.T) {
	srv := newServer(t, web.Options{})

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("note", "no file here"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	resp, err := http.Post(srv.URL+"/api/convert", w.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestConvertRejectsWrongMethod(t *testing.T) {
	srv := newServer(t, web.Options{})

	resp, err := http.Get(srv.URL + "/api/convert")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", resp.StatusCode)
	}
}

func TestSecurityHeaders(t *testing.T) {
	srv := newServer(t, web.Options{})

	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	if got := resp.Header.Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Errorf("CSP = %q", got)
	}
}

// stubConverter records the document options the handler passes down.
type stubConverter struct {
	got    convert.DocOptions
	result convert.Result
	err    error
}

func (s *stubConverter) Run(_ context.Context, _ io.ReaderAt, _ int64, doc convert.DocOptions) (convert.Result, error) {
	s.got = doc
	return s.result, s.err
}

func uploadWithPassword(t *testing.T, name string, data []byte, password string) (*bytes.Buffer, string) {
	t.Helper()

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)

	part, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if password != "" {
		if err := w.WriteField("password", password); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	return &buf, w.FormDataContentType()
}

func TestConvertPassesThePasswordToThePipeline(t *testing.T) {
	stub := &stubConverter{result: convert.Result{EPUB: []byte("epub bytes")}}
	srv := httptest.NewServer(web.New(stub, web.Options{}).Handler())
	defer srv.Close()

	body, contentType := uploadWithPassword(t, "book.pdf", testpdf.Build(1), "open-sesame")
	resp, err := http.Post(srv.URL+"/api/convert", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := stub.got.Password; got != "open-sesame" {
		t.Errorf("password = %q, want open-sesame", got)
	}
}

func TestEncryptedPDFReturnsAPasswordCode(t *testing.T) {
	stub := &stubConverter{err: fmt.Errorf("%w: it is encrypted", ingest.ErrEncrypted)}
	srv := httptest.NewServer(web.New(stub, web.Options{}).Handler())
	defer srv.Close()

	body, contentType := uploadWithPassword(t, "book.pdf", testpdf.Build(1), "")
	resp, err := http.Post(srv.URL+"/api/convert", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}

	var payload struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if payload.Code != "password" {
		t.Errorf("code = %q, want password", payload.Code)
	}
	if payload.Error == "" {
		t.Error("error message is empty")
	}
}

func TestWrongPasswordSaysItDidNotOpen(t *testing.T) {
	stub := &stubConverter{err: fmt.Errorf("%w: it is encrypted", ingest.ErrEncrypted)}
	srv := httptest.NewServer(web.New(stub, web.Options{}).Handler())
	defer srv.Close()

	body, contentType := uploadWithPassword(t, "book.pdf", testpdf.Build(1), "wrong")
	resp, err := http.Post(srv.URL+"/api/convert", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var payload struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if payload.Code != "password" {
		t.Errorf("code = %q, want password", payload.Code)
	}
	if !strings.Contains(payload.Error, "did not open") {
		t.Errorf("error = %q, want it to say the password did not open the file", payload.Error)
	}
}

// progressConverter reports one page and then waits, so a test can observe a
// job while it is running.
type progressConverter struct {
	started chan struct{}
	release chan struct{}
	result  convert.Result
}

func (p *progressConverter) Run(ctx context.Context, _ io.ReaderAt, _ int64, doc convert.DocOptions) (convert.Result, error) {
	if doc.Progress != nil {
		doc.Progress(convert.Progress{Stage: "reading", Done: 1, Total: 2})
	}
	close(p.started)
	select {
	case <-p.release:
		return p.result, nil
	case <-ctx.Done():
		return convert.Result{}, ctx.Err()
	}
}

type jobPoll struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	Stage    string `json:"stage"`
	Done     int    `json:"done"`
	Total    int    `json:"total"`
	Pages    int    `json:"pages"`
	Chapters int    `json:"chapters"`
	Kindle   bool   `json:"kindle"`
	Error    string `json:"error"`
	Code     string `json:"code"`
	Quality  struct {
		Score int `json:"score"`
	} `json:"quality"`
}

func postJob(t *testing.T, srv *httptest.Server, data []byte, password string) jobPoll {
	t.Helper()

	body, contentType := uploadWithPassword(t, "book.pdf", data, password)
	resp, err := http.Post(srv.URL+"/api/jobs", contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", resp.StatusCode)
	}

	var started jobPoll
	if err := json.NewDecoder(resp.Body).Decode(&started); err != nil {
		t.Fatalf("decode start response: %v", err)
	}
	if started.ID == "" {
		t.Fatal("job has no id")
	}
	return started
}

func waitForJob(t *testing.T, srv *httptest.Server, id, want string) jobPoll {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(srv.URL + "/api/jobs/" + id)
		if err != nil {
			t.Fatal(err)
		}
		var state jobPoll
		decodeErr := json.NewDecoder(resp.Body).Decode(&state)
		resp.Body.Close()
		if decodeErr != nil {
			t.Fatalf("decode status: %v", decodeErr)
		}
		if state.State == want {
			return state
		}
		if state.State == "error" && want != "error" {
			t.Fatalf("job failed: %s (%s)", state.Error, state.Code)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job %s never reached state %q", id, want)
	return jobPoll{}
}

func TestJobRunsToCompletionAndServesTheEPUB(t *testing.T) {
	srv := newServer(t, web.Options{})

	started := postJob(t, srv, testpdf.Build(2), "")

	done := waitForJob(t, srv, started.ID, "done")
	if done.Pages != 2 {
		t.Errorf("pages = %d, want 2", done.Pages)
	}
	if done.Chapters == 0 {
		t.Error("no chapters reported")
	}
	if done.Quality.Score <= 0 {
		t.Errorf("score = %d, want a measured score", done.Quality.Score)
	}

	resp, err := http.Get(srv.URL + "/api/jobs/" + started.ID + "/epub")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("epub status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/epub+zip" {
		t.Errorf("content type = %q", got)
	}

	book, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(book, []byte("PK")) {
		t.Errorf("epub does not start with a ZIP signature: %q", book[:min(8, len(book))])
	}
}

func TestJobReportsLiveProgress(t *testing.T) {
	stub := &progressConverter{
		started: make(chan struct{}),
		release: make(chan struct{}),
		result: convert.Result{
			EPUB:     []byte("epub"),
			Pages:    2,
			Chapters: []string{"One"},
			Quality:  score.Report{Score: 90, Tier: score.TierStructured},
		},
	}
	srv := httptest.NewServer(web.New(stub, web.Options{}).Handler())
	defer srv.Close()

	started := postJob(t, srv, testpdf.Build(1), "")

	select {
	case <-stub.started:
	case <-time.After(5 * time.Second):
		t.Fatal("converter never started")
	}

	state := waitForJob(t, srv, started.ID, "running")
	if state.Stage != "reading" || state.Done != 1 || state.Total != 2 {
		t.Errorf("progress = %+v, want reading 1/2", state)
	}

	// The book is not downloadable while the job is still running.
	resp, err := http.Get(srv.URL + "/api/jobs/" + started.ID + "/epub")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("early epub status = %d, want 409", resp.StatusCode)
	}

	close(stub.release)
	waitForJob(t, srv, started.ID, "done")
}

func TestJobCanBeCanceled(t *testing.T) {
	stub := &progressConverter{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	srv := httptest.NewServer(web.New(stub, web.Options{}).Handler())
	defer srv.Close()

	started := postJob(t, srv, testpdf.Build(1), "")
	select {
	case <-stub.started:
	case <-time.After(5 * time.Second):
		t.Fatal("converter never started")
	}

	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/api/jobs/"+started.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("cancel status = %d, want 204", resp.StatusCode)
	}

	// The job is gone from the store.
	resp, err = http.Get(srv.URL + "/api/jobs/" + started.ID)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status after cancel = %d, want 404", resp.StatusCode)
	}
}

func TestUnknownJobIsNotFound(t *testing.T) {
	srv := newServer(t, web.Options{})

	resp, err := http.Get(srv.URL + "/api/jobs/nope")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestJobAsksForAPasswordAndSaysWhenItIsWrong(t *testing.T) {
	stub := &stubConverter{err: fmt.Errorf("%w: it is encrypted", ingest.ErrEncrypted)}
	srv := httptest.NewServer(web.New(stub, web.Options{}).Handler())
	defer srv.Close()

	started := postJob(t, srv, testpdf.Build(1), "")
	state := waitForJob(t, srv, started.ID, "error")
	if state.Code != "password" {
		t.Errorf("code = %q, want password", state.Code)
	}
	if !strings.Contains(state.Error, "password-protected") {
		t.Errorf("message = %q, want it to ask for the password", state.Error)
	}

	started = postJob(t, srv, testpdf.Build(1), "wrong")
	state = waitForJob(t, srv, started.ID, "error")
	if !strings.Contains(state.Error, "did not open") {
		t.Errorf("message with a password = %q, want it to say the password was wrong", state.Error)
	}
}

func TestBasicAuthGatesEverythingButHealth(t *testing.T) {
	srv := newServer(t, web.Options{Username: "reader", Password: "correct horse"})

	do := func(path string, user, pass string) *http.Response {
		req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		if user != "" || pass != "" {
			req.SetBasicAuth(user, pass)
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("get %s: %v", path, err)
		}
		return res
	}

	if res := do("/healthz", "", ""); res.StatusCode != http.StatusOK {
		t.Errorf("healthz without credentials = %d, want 200", res.StatusCode)
	}

	res := do("/", "", "")
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("index without credentials = %d, want 401", res.StatusCode)
	}
	if got := res.Header.Get("WWW-Authenticate"); !strings.Contains(got, "Basic") {
		t.Errorf("WWW-Authenticate = %q", got)
	}

	if res := do("/", "reader", "wrong"); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("index with a wrong password = %d, want 401", res.StatusCode)
	}

	if res := do("/", "reader", "correct horse"); res.StatusCode != http.StatusOK {
		t.Errorf("index with the right password = %d, want 200", res.StatusCode)
	}
}

func TestSecurityHeadersBlockFramingAndSniffing(t *testing.T) {
	srv := newServer(t, web.Options{})
	res, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer res.Body.Close()

	want := map[string]string{
		"X-Content-Type-Options":       "nosniff",
		"X-Frame-Options":              "DENY",
		"Referrer-Policy":              "no-referrer",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
	}
	for header, value := range want {
		if got := res.Header.Get(header); got != value {
			t.Errorf("%s = %q, want %q", header, got, value)
		}
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP = %q, want frame-ancestors 'none'", csp)
	}
}

// panickingConverter is a converter that fails the way a parser library can:
// with a panic rather than an error.
type panickingConverter struct{}

func (panickingConverter) Run(context.Context, io.ReaderAt, int64, convert.DocOptions) (convert.Result, error) {
	panic("parser exploded")
}

func TestAPanickingConversionDoesNotTakeTheServerDown(t *testing.T) {
	srv := httptest.NewServer(web.New(panickingConverter{}, web.Options{}).Handler())
	t.Cleanup(srv.Close)

	body, contentType := uploadBody(t, "book.pdf", []byte("%PDF-1.4\n%%EOF\n"))
	res, err := srv.Client().Post(srv.URL+"/api/jobs", contentType, body)
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("post = %d, want 202", res.StatusCode)
	}

	var started struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(res.Body).Decode(&started); err != nil {
		t.Fatalf("decode job: %v", err)
	}

	// The panic happens inside the job goroutine. The job must end in an error
	// state, and the server must keep answering.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status, err := srv.Client().Get(srv.URL + "/api/jobs/" + started.ID)
		if err != nil {
			t.Fatalf("the server stopped answering after a panic: %v", err)
		}
		var state struct {
			State string `json:"state"`
		}
		_ = json.NewDecoder(status.Body).Decode(&state)
		status.Body.Close()
		if state.State == "error" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the panicking job never reported an error")
}

func TestKindleControlsAreInTheResultActions(t *testing.T) {
	srv := httptest.NewServer(web.New(&stubConverter{}, web.Options{}).Handler())
	t.Cleanup(srv.Close)
	index := servedFile(t, srv, "/")

	downloadAt := strings.Index(index, `id="download"`)
	kindleAt := strings.Index(index, `id="kindle"`)
	anotherAt := strings.Index(index, `id="convert-another"`)
	if downloadAt < 0 || kindleAt < 0 || anotherAt < 0 {
		t.Fatalf("result actions are missing: download=%d kindle=%d another=%d", downloadAt, kindleAt, anotherAt)
	}
	if !(downloadAt < kindleAt && kindleAt < anotherAt) {
		t.Errorf("action order is download=%d kindle=%d another=%d, want download before kindle before another", downloadAt, kindleAt, anotherAt)
	}

	button := regexp.MustCompile(`(?s)<button\b[^>]*\bid="kindle"[^>]*>(.*?)</button>`).FindStringSubmatch(index)
	if len(button) != 2 {
		t.Fatal("index.html has no Kindle button")
	}
	openTag := button[0][:strings.Index(button[0], ">")]
	for _, want := range []string{`type="button"`, `aria-describedby="kindle-note"`, `hidden`, `data-state="idle"`} {
		if !strings.Contains(openTag, want) {
			t.Errorf("Kindle button is missing %s in %q", want, openTag)
		}
	}
	for _, class := range []string{"btn", "quiet", "swap"} {
		if !regexp.MustCompile(`class="[^"]*\b` + class + `\b[^"]*"`).MatchString(openTag) {
			t.Errorf("Kindle button class is missing %q in %q", class, openTag)
		}
	}
	for _, want := range []string{"Download for Kindle", "Preparing…", `class="is-off"`, `aria-hidden="true"`} {
		if !strings.Contains(button[1], want) {
			t.Errorf("Kindle button content is missing %q in %q", want, button[1])
		}
	}

	note := regexp.MustCompile(`(?s)<p\b[^>]*\bid="kindle-note"[^>]*>(.*?)</p>`).FindStringSubmatch(index)
	if len(note) != 2 {
		t.Fatal("index.html has no Kindle note")
	}
	noteTag := note[0][:strings.Index(note[0], ">")]
	if !strings.Contains(noteTag, `class="note"`) || !strings.Contains(noteTag, `hidden`) {
		t.Errorf("Kindle note tag = %q, want class note and hidden", noteTag)
	}
	if strings.Contains(noteTag, "aria-live") || strings.Contains(noteTag, `role="status"`) {
		t.Errorf("Kindle note is a live region: %q", noteTag)
	}
	if got := strings.TrimSpace(note[1]); got != "AZW3 is for copying to a Kindle over USB. For Send to Kindle, use the EPUB." {
		t.Errorf("Kindle note = %q", got)
	}

	afterAnother := index[anotherAt:]
	if !regexp.MustCompile(`(?s)</button>\s*</div>\s*<p class="note" id="kindle-note"`).MatchString(afterAnother) {
		t.Error("Kindle note does not directly follow the result actions")
	}
}

func TestKindleScriptKnowsCodesAndCopy(t *testing.T) {
	srv := httptest.NewServer(web.New(&stubConverter{}, web.Options{}).Handler())
	t.Cleanup(srv.Close)
	app := servedFile(t, srv, "/app.js")
	engine := servedFile(t, srv, "/engine.js")

	for _, code := range []string{"kindle-unavailable", "kindle-failed"} {
		if !strings.Contains(engine, `"`+code+`"`) {
			t.Errorf("engine.js does not know error code %q", code)
		}
	}
	for _, text := range []string{
		"AZW3 is for copying to a Kindle over USB. For Send to Kindle, use the EPUB.",
		"Preparing the Kindle file. Large books take longer.",
		"Preparing the Kindle file.",
		"Kindle file saved. Copy it to your Kindle over USB.",
		"Kindle file saved.",
		"Reflow is not responding. Check that the server is still running, then try again.",
		"Other books are converting. Wait a moment and try again.",
		"Couldn’t make the Kindle file. Try again.",
		"This conversion has expired. Convert the PDF again to get the Kindle file.",
	} {
		if !strings.Contains(engine, text) {
			t.Errorf("engine.js is missing copy %q", text)
		}
	}
	for _, want := range []string{
		`"preparing"`, `"saved"`, `"failed"`, `"expired"`,
		`aria-disabled`, `ObjectURL`,
	} {
		if !strings.Contains(app, want) {
			t.Errorf("app.js is missing %s", want)
		}
	}
	if !strings.Contains(engine, `/azw3`) {
		t.Error("engine.js is missing the Kindle request")
	}
}

func TestEngineScriptIsServed(t *testing.T) {
	srv := newServer(t, web.Options{})

	resp, err := http.Get(srv.URL + "/engine.js")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("content type = %q, want JavaScript", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	for _, want := range []string{"ReflowEngine", "uploadHeading", "kindle", "/api/jobs"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("engine.js is missing %q", want)
		}
	}
}

func TestIndexUsesOnlyRelativeURLs(t *testing.T) {
	srv := newServer(t, web.Options{})
	index := servedFile(t, srv, "/")

	assets := regexp.MustCompile(`(?is)<(?:link|script|img)\b[^>]*\b(?:href|src)="([^"]+)"`)
	matches := assets.FindAllStringSubmatch(index, -1)
	if len(matches) == 0 {
		t.Fatal("index.html has no linked assets")
	}
	absolute := regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
	for _, match := range matches {
		url := match[1]
		if strings.HasPrefix(url, "/") || absolute.MatchString(url) {
			t.Errorf("index.html references %q; asset URLs must be relative", url)
		}
	}

	for _, want := range []string{`href="app.css"`, `src="engine.js"`, `src="app.js"`} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html is missing %s", want)
		}
	}
	if strings.Index(index, `src="engine.js"`) > strings.Index(index, `src="app.js"`) {
		t.Error("index.html loads app.js before engine.js")
	}
	headEnd := strings.Index(strings.ToLower(index), "</head>")
	if headEnd < 0 {
		t.Fatal("index.html has no closing head tag")
	}
	scripts := regexp.MustCompile(`(?is)<script\b[^>]*>`).FindAllStringIndex(index, -1)
	if len(scripts) != 2 {
		t.Fatalf("index.html has %d script tags, want 2", len(scripts))
	}
	for _, loc := range scripts {
		tag := index[loc[0]:loc[1]]
		if !strings.Contains(tag, "defer") || !strings.Contains(tag, `blocking="render"`) {
			t.Errorf("script tag %q must be deferred and block rendering", tag)
		}
		if loc[1] > headEnd {
			t.Errorf("script tag %q must be in the head", tag)
		}
	}
	if strings.Index(index, `href="app.css"`) > strings.Index(index, `src="engine.js"`) {
		t.Error("engine.js must come after the stylesheet")
	}
}

func TestIndexHasMetaCSPAndWorkingNote(t *testing.T) {
	srv := newServer(t, web.Options{})
	index := servedFile(t, srv, "/")

	meta := regexp.MustCompile(`(?is)<meta\s+http-equiv="Content-Security-Policy"\s+content="([^"]+)"`).FindStringSubmatch(index)
	if len(meta) != 2 {
		t.Fatal("index.html has no Content-Security-Policy meta tag")
	}
	for _, want := range []string{
		"default-src 'none'",
		"style-src 'self'",
		"script-src 'self' 'wasm-unsafe-eval'",
		"worker-src 'self'",
		"img-src 'self' data:",
		"connect-src 'self'",
		"base-uri 'none'",
		"form-action 'self'",
	} {
		if !strings.Contains(meta[1], want) {
			t.Errorf("meta CSP is missing %q in %q", want, meta[1])
		}
	}

	note := regexp.MustCompile(`<p\s+class="note"\s+id="working-note"\s+hidden></p>`).MatchString(index)
	if !note {
		t.Error("index.html is missing the hidden working note")
	}
	elapsedAt := strings.Index(index, `id="elapsed"`)
	noteAt := strings.Index(index, `id="working-note"`)
	if elapsedAt < 0 || noteAt < elapsedAt {
		t.Error("working note is not directly after #elapsed")
	}
}

func TestKindleStylesAreInCSS(t *testing.T) {
	srv := httptest.NewServer(web.New(&stubConverter{}, web.Options{}).Handler())
	t.Cleanup(srv.Close)
	css := servedFile(t, srv, "/app.css")

	for _, want := range []string{
		".btn.swap {", "display: inline-grid;", "grid-area: 1 / 1;", ".swap > .is-off",
		"visibility: hidden;", `cursor: progress`, `[data-state="expired"]`, "#kindle-note.is-error",
		"[hidden]", "display: none !important;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css is missing %q", want)
		}
	}
	if strings.Contains(css, "#kindle-note.is-error") && regexp.MustCompile(`#kindle-note\.is-error\s*\{[^}]*--danger`).MatchString(css) {
		t.Error("Kindle note error uses --danger")
	}
}
