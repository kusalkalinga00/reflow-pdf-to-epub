package kindle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOutputTailStripsResolvedSymlinkPath(t *testing.T) {
	realRoot := t.TempDir()
	aliasRoot := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(realRoot, aliasRoot); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	dir := filepath.Join(aliasRoot, "reflow-kindle-test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	output := "first\n" +
		"created " + filepath.Join(dir, "book.azw3") + "\n" +
		"physical " + filepath.Join(resolved, "book.azw3") + "\n" +
		"last line\n"
	got := outputTail(output, dir)
	if strings.Contains(got, dir) || strings.Contains(got, resolved) || strings.Contains(got, "reflow-kindle-") {
		t.Errorf("tail still contains a temporary path: %q", got)
	}
	if !strings.Contains(got, "last line") {
		t.Errorf("tail lost the last line: %q", got)
	}
}

func TestPathlessErrorDropsFilePath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.epub")
	_, err := os.Open(missing)
	if err == nil {
		t.Fatal("expected open error")
	}
	got := pathlessError(err)
	if strings.Contains(got, missing) || strings.Contains(got, filepath.Dir(missing)) {
		t.Errorf("pathlessError = %q, want no path", got)
	}
}

func TestBuildFailureErrorScrubsResolvedTempPath(t *testing.T) {
	realTmp := filepath.Join(t.TempDir(), "real-tmp")
	if err := os.MkdirAll(realTmp, 0o755); err != nil {
		t.Fatal(err)
	}
	aliasTmp := filepath.Join(t.TempDir(), "tmp-alias")
	if err := os.Symlink(realTmp, aliasTmp); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	t.Setenv("TMPDIR", aliasTmp)
	script := filepath.Join(t.TempDir(), "kindling-cli")
	writeExecutable(t, script, `echo "input $2" >&2
echo "physical $(cd "$TMPDIR" && pwd -P)" >&2
exit 2`)
	t.Setenv("KINDLING_BIN", script)
	b, err := New()
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.Build(context.Background(), bookBytes(t, simpleBook()))
	if err == nil {
		t.Fatal("Build succeeded despite fake failure")
	}
	msg := err.Error()
	if strings.Contains(msg, aliasTmp) || strings.Contains(msg, realTmp) || strings.Contains(msg, "reflow-kindle-") {
		t.Errorf("error leaks resolved or alias temp path: %v", err)
	}
	assertTempDirEmpty(t, realTmp)
}
