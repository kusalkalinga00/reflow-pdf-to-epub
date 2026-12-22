package worker

import (
	"os"
	"strings"
	"testing"
)

// TestMain turns off the race runtime's one-second exit sleep in child helper
// processes. The parent test process is already running, so this only affects
// the test binary re-executed as a worker child.
func TestMain(m *testing.M) {
	gorace := os.Getenv("GORACE")
	if gorace == "" {
		_ = os.Setenv("GORACE", "atexit_sleep_ms=0")
	} else if !strings.Contains(gorace, "atexit_sleep_ms") {
		_ = os.Setenv("GORACE", gorace+" atexit_sleep_ms=0")
	}
	os.Exit(m.Run())
}
