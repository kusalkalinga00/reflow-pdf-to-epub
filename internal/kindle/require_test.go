package kindle

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestRequireKindlingHelper(t *testing.T) {
	if os.Getenv("KINDLE_TEST_HELPER") != "1" {
		return
	}
	requireKindling(t)
}

func TestRequireKindlingHonorsReflowRequireKindling(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	emptyPath := t.TempDir()
	workDir := t.TempDir()
	baseEnv := func() []string {
		var env []string
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "KINDLING_BIN=") ||
				strings.HasPrefix(kv, "REFLOW_REQUIRE_KINDLING=") ||
				strings.HasPrefix(kv, "PATH=") ||
				strings.HasPrefix(kv, "KINDLE_TEST_HELPER=") {
				continue
			}
			env = append(env, kv)
		}
		return append(env,
			"KINDLING_BIN=",
			"PATH="+emptyPath,
			"KINDLE_TEST_HELPER=1",
		)
	}

	runHelper := func(extra string) (string, error) {
		cmd := exec.Command(exe, "-test.v", "-test.run=^TestRequireKindlingHelper$")
		cmd.Dir = workDir
		cmd.Env = baseEnv()
		if extra != "" {
			cmd.Env = append(cmd.Env, extra)
		}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	t.Run("missing kindling skips by default", func(t *testing.T) {
		out, err := runHelper("")
		if err != nil {
			t.Fatalf("helper failed without REFLOW_REQUIRE_KINDLING: %v\n%s", err, out)
		}
		if !strings.Contains(out, "SKIP") && !strings.Contains(out, "kindling is not available") {
			t.Errorf("helper did not skip:\n%s", out)
		}
	})

	t.Run("missing kindling fails when required", func(t *testing.T) {
		out, err := runHelper("REFLOW_REQUIRE_KINDLING=1")
		if err == nil {
			t.Fatalf("helper passed with REFLOW_REQUIRE_KINDLING=1:\n%s", out)
		}
		if !strings.Contains(out, "kindling is required but unavailable") {
			t.Errorf("helper failure did not explain requirement:\n%s", out)
		}
	})

}
