package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// KindleBuilder turns a finished EPUB into an AZW3. It is optional: when
// Options.Kindle is nil the server offers no Kindle download, and the
// production builder shells out to kindling-cli.
type KindleBuilder interface {
	Build(ctx context.Context, epub []byte) ([]byte, error)
}

// kindleBuildTimeout bounds one AZW3 build. A build is independent of the
// requests waiting for it, so it gets its own deadline.
const kindleBuildTimeout = 2 * time.Minute

// A kindleBuild is one in-flight AZW3 build shared by every request waiting on
// it. Success is also written to the job; a failure only wakes this build's
// waiters so the next request can try again.
type kindleBuild struct {
	done   chan struct{}
	cancel context.CancelFunc
	azw3   []byte
	err    error
}

// cancelKindleBuild closes the job and stops an in-flight build when the job
// leaves the store. A request that looked the job up earlier sees closed and
// must not start a build that nobody could cancel.
func (j *job) cancelKindleBuild() {
	j.mu.Lock()
	j.closed = true
	build := j.kindleBuild
	j.mu.Unlock()
	if build != nil {
		build.cancel()
	}
}

// handleJobAZW3 returns the finished book as an AZW3, building it on the first
// request. Followers wait for the same build; each waits only as long as its
// own request lives.
func (s *Server) handleJobAZW3(w http.ResponseWriter, r *http.Request) {
	j, ok := s.jobs.get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not-found", "No such conversion.")
		return
	}

	j.mu.Lock()
	if j.closed {
		j.mu.Unlock()
		writeError(w, http.StatusNotFound, "not-found", "No such conversion.")
		return
	}
	if j.state != jobDone {
		j.mu.Unlock()
		writeError(w, http.StatusConflict, "not-ready", "That conversion is not finished yet.")
		return
	}
	if s.kindle == nil {
		j.mu.Unlock()
		writeError(w, http.StatusNotFound, "kindle-unavailable", "The Kindle file is not available.")
		return
	}
	if j.azw3 != nil {
		azw3 := j.azw3
		j.mu.Unlock()
		s.writeAZW3(w, j.name, azw3)
		return
	}

	build := j.kindleBuild
	var ctx context.Context
	start := false
	if build == nil {
		timeout := s.kindleTimeout
		if timeout <= 0 {
			timeout = kindleBuildTimeout
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
		build = &kindleBuild{done: make(chan struct{}), cancel: cancel}
		j.kindleBuild = build
		start = true
	}
	j.mu.Unlock()

	if start {
		// Start after unlocking so the job lock is never held while the
		// builder runs.
		go s.buildKindle(ctx, j, build, j.epub)
	}

	select {
	case <-build.done:
	case <-r.Context().Done():
		// This client left; the build keeps running for everyone else.
		return
	}

	j.mu.Lock()
	closed := j.closed
	j.mu.Unlock()
	if closed {
		writeError(w, http.StatusNotFound, "not-found", "No such conversion.")
		return
	}

	if errors.Is(build.err, context.DeadlineExceeded) {
		writeError(w, http.StatusGatewayTimeout, "timeout", "The Kindle file took too long to make.")
		return
	}
	if build.err != nil {
		writeError(w, http.StatusInternalServerError, "kindle-failed", "The Kindle file could not be made. The EPUB is not affected.")
		return
	}
	s.writeAZW3(w, j.name, build.azw3)
}

// buildKindle runs one build on its own goroutine. A panic in the builder
// fails this download rather than taking the server down with it.
func (s *Server) buildKindle(ctx context.Context, j *job, build *kindleBuild, epub []byte) {
	var azw3 []byte
	var err error
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				err = fmt.Errorf("kindle build crashed: %v", recovered)
			}
		}()
		if ctx.Err() != nil {
			err = ctx.Err()
			return
		}
		select {
		case s.kindleSlots <- struct{}{}:
			defer func() { <-s.kindleSlots }()
		case <-ctx.Done():
			err = ctx.Err()
			return
		}
		azw3, err = s.kindle.Build(ctx, epub)
	}()

	// A builder that was killed at its deadline should report the deadline as
	// the timeout code; a file it did produce is still usable.
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}

	j.mu.Lock()
	if err == nil {
		j.azw3 = azw3
	}
	if j.kindleBuild == build {
		j.kindleBuild = nil
	}
	build.azw3 = azw3
	build.err = err
	j.mu.Unlock()

	build.cancel()
	close(build.done)
}

func (s *Server) writeAZW3(w http.ResponseWriter, name string, azw3 []byte) {
	w.Header().Set("Content-Type", "application/vnd.amazon.mobi8-ebook")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", azw3Name(name)))
	w.Header().Set("Content-Length", fmt.Sprint(len(azw3)))
	w.WriteHeader(http.StatusOK)
	w.Write(azw3)
}
