package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ingest"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/kindle"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/ocr"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/validate"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/web"
	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/worker"
)

func serveCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, `usage: reflow serve [-addr host:port] [-user name] [-password secret]

Start the conversion UI. It binds to localhost by default and has no accounts;
reach it through a loopback interface or an authenticating proxy.

Setting a password (or REFLOW_PASSWORD) gates the UI and the API behind HTTP
Basic authentication. That is a lock, not encryption: use it behind TLS.
`)
	}

	addr := fs.String("addr", "127.0.0.1:8080", "address to listen on")
	maxMB := fs.Int("max-mb", int(ingest.DefaultLimits.MaxBytes>>20), "largest accepted upload in MB")
	concurrency := fs.Int("jobs", 2, "conversions allowed at once")
	useOCR := fs.Bool("ocr", true, "read pages with no text layer using tesseract")
	useValidation := fs.Bool("validate", true, "reject books that fail EPUBCheck")
	user := fs.String("user", envOr("REFLOW_USER", "reflow"), "basic-auth user name, when a password is set")
	password := fs.String("password", os.Getenv("REFLOW_PASSWORD"), "basic-auth password; REFLOW_PASSWORD works too")

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return exitUsage
	}

	var recognizer ocr.Recognizer
	if *useOCR {
		rec, recErr := ocr.NewTesseract()
		if recErr != nil {
			fmt.Fprintln(stderr, "reflow: OCR disabled:", recErr)
		} else {
			recognizer = rec
		}
	}

	var validator *validate.EpubCheck
	if *useValidation {
		v, vErr := validate.NewEpubCheck()
		if vErr != nil {
			fmt.Fprintln(stderr, "reflow: validation disabled:", vErr)
		} else {
			validator = v
			fmt.Fprintln(stdout, "epubcheck: validating every conversion")
		}
	}

	// PDFium is not safe to instantiate twice in one process, so each
	// conversion runs in its own worker process. -jobs bounds how many
	// workers may run at once, and the same number of request slots.
	logf := lockedLogf(stderr)
	runner, err := worker.NewRunner(*concurrency, worker.Options{
		OCR:      recognizer != nil,
		Validate: validator != nil,
		Logf:     logf,
	})
	if err != nil {
		fmt.Fprintln(stderr, "reflow:", err)
		return exitFailure
	}
	defer func() { _ = runner.Close() }()

	var kindleBuilder web.KindleBuilder
	if kb, kErr := kindle.New(); kErr != nil {
		fmt.Fprintf(stderr, "reflow: Kindle downloads are off: %v\n", kErr)
	} else {
		kindleBuilder = kindleAdapter{builder: kb, logf: logf}
		fmt.Fprintln(stdout, "kindle: AZW3 downloads are on")
	}

	server := web.New(runner, web.Options{
		MaxUpload:   int64(*maxMB) << 20,
		Concurrency: runner.Size(),
		Username:    *user,
		Password:    *password,
		Kindle:      kindleBuilder,
	})

	if !loopbackAddr(*addr) {
		if *password == "" {
			fmt.Fprintf(stderr, "reflow: warning: %s is reachable from the network and Reflow has no authentication; set -password or put it behind a proxy\n", *addr)
		} else {
			fmt.Fprintf(stderr, "reflow: basic authentication is on; credentials cross the wire in clear text, so terminate TLS in front of %s\n", *addr)
		}
	}

	httpServer := &http.Server{
		Addr:    *addr,
		Handler: server.Handler(),
		// A conversion of a large book can take minutes; the write timeout has
		// to allow for it, while idle connections are still reaped.
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute,
		WriteTimeout:      15 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintln(stderr, "reflow:", err)
		return exitFailure
	}

	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdown)
	}()

	fmt.Fprintf(stdout, "reflow is listening on http://%s\n", listener.Addr())
	fmt.Fprintln(stdout, "press ctrl-c to stop")

	serveErr := httpServer.Serve(listener)
	// Unblock the shutdown goroutine even if Serve failed without a signal,
	// and wait for Shutdown before stopping workers so in-flight requests get
	// their full grace period. From here a second signal quits at once; workers
	// then stop by themselves when their input closes.
	stop()
	<-shutdownDone
	closeErr := runner.Close()

	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		fmt.Fprintln(stderr, "reflow:", serveErr)
		if closeErr != nil {
			fmt.Fprintln(stderr, "reflow:", closeErr)
		}
		return exitFailure
	}
	if closeErr != nil {
		fmt.Fprintln(stderr, "reflow:", closeErr)
		return exitFailure
	}

	fmt.Fprintln(stdout, "stopped")
	return exitOK
}

// kindleAdapter logs real AZW3 build failures without changing the error the
// web layer sees. A cancelled build is expected when a job is cancelled, so it
// is not logged.
type kindleAdapter struct {
	builder web.KindleBuilder
	logf    func(format string, args ...any)
}

func (a kindleAdapter) Build(ctx context.Context, epub []byte) ([]byte, error) {
	out, err := a.builder.Build(ctx, epub)
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(ctx.Err(), context.Canceled) {
		a.logf("reflow: kindle build failed: %v\n", err)
	}
	return out, err
}

// lockedLogf serializes worker diagnostics: several conversions can fail at
// the same time and write to the same stderr.
func lockedLogf(w io.Writer) func(format string, args ...any) {
	var mu sync.Mutex
	return func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(w, format, args...)
	}
}

// envOr is a flag default taken from the environment.
func envOr(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

// loopbackAddr reports whether an address only accepts local connections.
// Reflow has no authentication, so binding elsewhere deserves a warning.
func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
