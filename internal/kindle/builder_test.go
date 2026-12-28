package kindle

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/epub"
)

func newTempRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "tmp")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", root)
	return root
}

func assertTempDirEmpty(t *testing.T, root string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", root, err)
	}
	if len(entries) != 0 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("temporary directory was not removed: %v", names)
	}
}

func TestBuildRichEPUBIsDeterministicAndVerified(t *testing.T) {
	b := requireKindling(t)
	root := newTempRoot(t)
	book := richBook(t)
	data := bookBytes(t, book)

	one, err := b.Build(context.Background(), data)
	if err != nil {
		t.Fatalf("first Build: %v", err)
	}
	two, err := b.Build(context.Background(), data)
	if err != nil {
		t.Fatalf("second Build: %v", err)
	}
	if !bytes.Equal(one, two) {
		t.Fatal("two builds of the same EPUB are not byte-identical")
	}
	assertTempDirEmpty(t, root)

	side, err := parseEPUB(data)
	if err != nil {
		t.Fatalf("parseEPUB: %v", err)
	}
	expectedStamp := uint32(fixtureModified.Unix() + 2082844800)
	if got := binary.BigEndian.Uint32(one[36:40]); got != expectedStamp {
		t.Errorf("created stamp = %d, want %d", got, expectedStamp)
	}
	if got := binary.BigEndian.Uint32(one[40:44]); got != expectedStamp {
		t.Errorf("modified stamp = %d, want %d", got, expectedStamp)
	}

	decoded, err := decodeKF8(one)
	if err != nil {
		t.Fatalf("decodeKF8: %v", err)
	}
	if side.spineCount != 2 || decoded.skeletonCount != 2 {
		t.Errorf("spine/skeleton = %d/%d, want 2/2", side.spineCount, decoded.skeletonCount)
	}
	if side.images != 1 {
		t.Errorf("EPUB images = %d, want 1 (cover page is excluded)", side.images)
	}
	kindleText, kindleImages := scanText([]byte(decoded.html))
	if kindleText != side.text {
		t.Error("scanned Kindle text differs from EPUB text")
	}
	if kindleImages != side.images {
		t.Errorf("Kindle images = %d, want %d", kindleImages, side.images)
	}
	if len(side.text) < 4096 || len(decoded.html) <= 8192 {
		t.Fatalf("fixture too small: text %d bytes, flow %d bytes", len(side.text), len(decoded.html))
	}

	for _, want := range []string{
		"Quetzalflame", "Alpha&Beta<Gamma", "prelineoneprelinetwo",
		"HeadAHeadBCellACellB", "Zorvath\u00e9t\u00e9\u65e5\u672c\U0001f642",
	} {
		if !strings.Contains(side.text, want) {
			t.Errorf("fixture text is missing %q", want)
		}
	}

	maxDepth := 0
	detailCount := 0
	doubledCount := 0
	for _, e := range decoded.outline {
		if e.Depth > maxDepth {
			maxDepth = e.Depth
		}
		switch normalizeLabel(e.Label) {
		case "Detail Okapi":
			detailCount++
		case "Doubled Spaces":
			doubledCount++
		}
	}
	if maxDepth != 2 {
		t.Errorf("outline max depth = %d, want 2 (three levels)", maxDepth)
	}
	if detailCount != 2 {
		t.Errorf("duplicate label occurrences = %d, want 2", detailCount)
	}
	if doubledCount != 1 {
		t.Errorf("collapsed doubled/NBSP label occurrences = %d, want 1", doubledCount)
	}
}

func TestBuildNastyCodeBook(t *testing.T) {
	b := requireKindling(t)
	root := newTempRoot(t)
	data := bookBytes(t, nastyCodeBook(t))

	out, err := b.Build(context.Background(), data)
	if err != nil {
		t.Fatalf("Build nasty-code fixture: %v", err)
	}
	assertTempDirEmpty(t, root)

	side, err := parseEPUB(data)
	if err != nil {
		t.Fatalf("parseEPUB: %v", err)
	}
	decoded, err := decodeKF8(out)
	if err != nil {
		t.Fatalf("decodeKF8: %v", err)
	}
	kindleText, kindleImages := scanText([]byte(decoded.html))
	if kindleText != side.text {
		t.Errorf("code text was rewritten: epub %d bytes, kindle %d bytes", len(side.text), len(kindleText))
	}
	if side.images != 1 || kindleImages != 1 {
		t.Errorf("images = %d/%d, want 1/1", side.images, kindleImages)
	}
	for _, want := range []string{
		`src="../images/fig-001.jpg"`,
		`style="font-family:Arial;color:red"`,
		`xmlns:epub="http://www.idpf.org/2007/ops"`,
		`id="sec-01"`,
		`href='x'`,
		`class="a"`,
		`kindle:embed:AAAA?mime=image/jpg`,
		`vars="quoted";`,
		`style="font-family:Monospace;color:green"`,
		`&lt;isshownascode`,
	} {
		if !strings.Contains(side.text, want) {
			t.Errorf("nasty fixture text is missing %q", want)
		}
	}
}

func TestBuildComparesLabelsAfterKindlingByteCut(t *testing.T) {
	b := requireKindling(t)
	root := newTempRoot(t)
	book := simpleBook()
	// 166 full "aé" runs (498 bytes) plus 'a' then an é straddling byte 500.
	longLabel := strings.Repeat("a\u00e9", 300)
	book.Chapters[0].Title = longLabel
	data := bookBytes(t, book)

	out, err := b.Build(context.Background(), data)
	if err != nil {
		t.Fatalf("Build long-label book: %v", err)
	}
	assertTempDirEmpty(t, root)
	decoded, err := decodeKF8(out)
	if err != nil {
		t.Fatalf("decodeKF8: %v", err)
	}
	if len(decoded.outline) != 1 {
		t.Fatalf("outline = %d entries, want 1", len(decoded.outline))
	}
	got := decoded.outline[0].Label
	if len(got) != maxLabelBytes-1 {
		t.Errorf("stored label length = %d, want %d", len(got), maxLabelBytes-1)
	}
	if want := longLabel[:maxLabelBytes-1]; got != want {
		t.Error("stored label is not the 500-byte UTF-8 boundary prefix")
	}
}

func TestBuildOutOfPositionOutlineVerifiesWithClampedDepths(t *testing.T) {
	b := requireKindling(t)
	root := newTempRoot(t)
	data := bookBytes(t, unorderedOutlineBook())

	out, err := b.Build(context.Background(), data)
	if err != nil {
		t.Fatalf("Build out-of-position outline: %v", err)
	}
	assertTempDirEmpty(t, root)

	decoded, err := decodeKF8(out)
	if err != nil {
		t.Fatalf("decodeKF8: %v", err)
	}
	want := []outlineEntry{
		{Depth: 0, Label: "Chapter One"},
		{Depth: 1, Label: "Deep Early"},
		{Depth: 2, Label: "Deeper Mid"},
		{Depth: 1, Label: "Top Late"},
	}
	if len(decoded.outline) != len(want) {
		t.Fatalf("outline = %+v, want %+v", decoded.outline, want)
	}
	for i := range want {
		if normalizeLabel(decoded.outline[i].Label) != want[i].Label || decoded.outline[i].Depth != want[i].Depth {
			t.Errorf("outline[%d] = (%d, %q), want (%d, %q)",
				i, decoded.outline[i].Depth, decoded.outline[i].Label, want[i].Depth, want[i].Label)
		}
	}
}

func TestBuildExpectsKindlingDroppedMissingAndRepeatedAnchors(t *testing.T) {
	b := requireKindling(t)
	root := newTempRoot(t)
	original := bookBytes(t, droppedEntriesBook())
	edited := rewriteEPUBEntry(t, original, "OEBPS/text/chapter-001.xhtml", func(data []byte) []byte {
		return bytes.ReplaceAll(data, []byte(`<span id="sec-gone"></span>`), nil)
	})
	if bytes.Equal(edited, original) {
		t.Fatal("test edit did not remove the missing anchor")
	}

	out, err := b.Build(context.Background(), edited)
	if err != nil {
		t.Fatalf("Build dropped-anchor book: %v", err)
	}
	assertTempDirEmpty(t, root)
	decoded, err := decodeKF8(out)
	if err != nil {
		t.Fatalf("decodeKF8: %v", err)
	}
	if len(decoded.outline) != 2 {
		t.Fatalf("outline = %+v, want chapter plus one kept section", decoded.outline)
	}
	if normalizeLabel(decoded.outline[1].Label) != "Kept Section" || decoded.outline[1].Depth != 1 {
		t.Errorf("outline[1] = (%d, %q), want (1, Kept Section)",
			decoded.outline[1].Depth, decoded.outline[1].Label)
	}

	// The unedited EPUB still expects the missing-anchor entry, so the edited
	// book is a real loss and must be rejected.
	originalSide, err := parseEPUB(original)
	if err != nil {
		t.Fatalf("parseEPUB original: %v", err)
	}
	if err := verify(originalSide, out); !errors.Is(err, ErrMismatch) {
		t.Fatalf("verify err = %v, want ErrMismatch for a dropped non-repeated entry", err)
	}
}

func TestBuildRejectsImageLeftUnrewritten(t *testing.T) {
	b := requireKindling(t)
	root := newTempRoot(t)
	data := bookBytes(t, missingImageBook())

	_, err := b.Build(context.Background(), data)
	if !errors.Is(err, ErrMismatch) {
		t.Fatalf("Build err = %v, want ErrMismatch for an unrewritten image", err)
	}
	if !strings.Contains(err.Error(), "unrewritten") {
		t.Errorf("err = %v, want unrewritten image mismatch", err)
	}
	assertTempDirEmpty(t, root)
}

func TestBuildImageOnlyBook(t *testing.T) {
	b := requireKindling(t)
	root := newTempRoot(t)
	data := bookBytes(t, imageOnlyBook(t))

	one, err := b.Build(context.Background(), data)
	if err != nil {
		t.Fatalf("first Build: %v", err)
	}
	two, err := b.Build(context.Background(), data)
	if err != nil {
		t.Fatalf("second Build: %v", err)
	}
	if !bytes.Equal(one, two) {
		t.Fatal("image-only builds are not byte-identical")
	}
	assertTempDirEmpty(t, root)

	side, err := parseEPUB(data)
	if err != nil {
		t.Fatalf("parseEPUB: %v", err)
	}
	if side.text != "" {
		t.Errorf("image-only EPUB text = %d bytes, want 0", len(side.text))
	}
	if side.images != 1 || side.spineCount != 1 {
		t.Errorf("EPUB images/spine = %d/%d, want 1/1", side.images, side.spineCount)
	}
	decoded, err := decodeKF8(one)
	if err != nil {
		t.Fatalf("decodeKF8: %v", err)
	}
	if decoded.skeletonCount != 1 {
		t.Errorf("skeleton count = %d, want 1", decoded.skeletonCount)
	}
	if len(decoded.outline) != 1 || normalizeLabel(decoded.outline[0].Label) != "Picture" {
		t.Errorf("outline = %d entries, want one labelled Picture", len(decoded.outline))
	}
	kindleText, kindleImages := scanText([]byte(decoded.html))
	if kindleText != "" {
		t.Error("image-only Kindle flow has unexpected body text")
	}
	if kindleImages != 1 {
		t.Errorf("Kindle images = %d, want 1", kindleImages)
	}
}

func TestBuildRejectsBadEPUBBeforeRunningKindling(t *testing.T) {
	root := newTempRoot(t)
	script := filepath.Join(t.TempDir(), "kindling-cli")
	ran := filepath.Join(t.TempDir(), "ran")
	writeExecutable(t, script, "touch "+ran+"; exit 0")
	t.Setenv("KINDLING_BIN", script)
	b, err := New()
	if err != nil {
		t.Fatal(err)
	}

	_, err = b.Build(context.Background(), []byte("not an epub"))
	if !errors.Is(err, ErrMismatch) {
		t.Fatalf("err = %v, want ErrMismatch", err)
	}
	if _, statErr := os.Stat(ran); !os.IsNotExist(statErr) {
		t.Fatal("kindling ran for an unreadable EPUB")
	}
	assertTempDirEmpty(t, root)
}

func TestBuildFailurePathsCleanUpAndBoundOutput(t *testing.T) {
	epubData := bookBytes(t, simpleBook())

	t.Run("missing binary", func(t *testing.T) {
		root := newTempRoot(t)
		script := filepath.Join(t.TempDir(), "kindling-cli")
		writeExecutable(t, script, "exit 0")
		t.Setenv("KINDLING_BIN", script)
		b, err := New()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(script); err != nil {
			t.Fatal(err)
		}

		_, err = b.Build(context.Background(), epubData)
		if err == nil {
			t.Fatal("Build succeeded with a missing executable")
		}
		if strings.Contains(err.Error(), "reflow-kindle-") {
			t.Errorf("error leaks temporary path: %v", err)
		}
		assertTempDirEmpty(t, root)
	})

	t.Run("non-zero exit", func(t *testing.T) {
		root := newTempRoot(t)
		script := filepath.Join(t.TempDir(), "kindling-cli")
		writeExecutable(t, script, `
echo "input is $2" >&2
i=0
while [ "$i" -lt 50 ]; do
  echo "old line $i" >&2
  i=$((i+1))
done
echo "final failure line" >&2
exit 7`)
		t.Setenv("KINDLING_BIN", script)
		b, err := New()
		if err != nil {
			t.Fatal(err)
		}

		_, err = b.Build(context.Background(), epubData)
		if err == nil {
			t.Fatal("Build succeeded with non-zero exit")
		}
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Errorf("error does not wrap ExitError: %v", err)
		}
		msg := err.Error()
		if !strings.Contains(msg, "final failure line") {
			t.Errorf("error lacks the last output line: %v", err)
		}
		if strings.Contains(msg, "old line 0") {
			t.Errorf("error includes unbounded early output: %v", err)
		}
		if strings.Contains(msg, root) || strings.Contains(msg, "reflow-kindle-") {
			t.Errorf("error leaks temporary path: %v", err)
		}
		if len(msg) > 2048 {
			t.Errorf("error is not bounded: %d bytes", len(msg))
		}
		assertTempDirEmpty(t, root)
	})

	t.Run("no output file", func(t *testing.T) {
		root := newTempRoot(t)
		script := filepath.Join(t.TempDir(), "kindling-cli")
		writeExecutable(t, script, `echo "pretend success"
echo junk > "$TMPDIR/extracted"
exit 0`)
		t.Setenv("KINDLING_BIN", script)
		b, err := New()
		if err != nil {
			t.Fatal(err)
		}

		_, err = b.Build(context.Background(), epubData)
		if err == nil {
			t.Fatal("Build succeeded without an output file")
		}
		if !strings.Contains(err.Error(), "wrote no output file") {
			t.Errorf("err = %v, want missing-output error", err)
		}
		if strings.Contains(err.Error(), root) || strings.Contains(err.Error(), "reflow-kindle-") {
			t.Errorf("error leaks temporary path: %v", err)
		}
		assertTempDirEmpty(t, root)
	})

	t.Run("cancelled context kills child", func(t *testing.T) {
		fifoDir := t.TempDir()
		fifo := filepath.Join(fifoDir, "started")
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Fatalf("Mkfifo: %v", err)
		}
		root := newTempRoot(t)
		script := filepath.Join(t.TempDir(), "kindling-cli")
		writeExecutable(t, script, `echo "$$" > "$START_FIFO"
exec sleep 30`)
		t.Setenv("START_FIFO", fifo)
		t.Setenv("KINDLING_BIN", script)
		b, err := New()
		if err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := b.Build(ctx, epubData)
			done <- err
		}()

		pidDataCh := make(chan []byte, 1)
		pidErrCh := make(chan error, 1)
		go func() {
			data, err := os.ReadFile(fifo)
			if err != nil {
				pidErrCh <- err
				return
			}
			pidDataCh <- data
		}()
		var pidData []byte
		select {
		case pidData = <-pidDataCh:
		case err := <-pidErrCh:
			t.Fatalf("reading child pid: %v", err)
		case <-time.After(15 * time.Second):
			t.Fatal("fake child never started")
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(pidData)))
		if err != nil {
			t.Fatalf("child pid %q: %v", pidData, err)
		}

		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("Build err = %v, want context.Canceled", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("Build did not return after cancellation")
		}
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Fatalf("child %d still exists after cancellation: %v", pid, err)
		}
		assertTempDirEmpty(t, root)
	})
}

// Code that shows a section's own id must not be taken for the section.
func TestBuildIgnoresAnchorsShownAsCode(t *testing.T) {
	book := simpleBook()
	book.Chapters = []epub.Chapter{{
		Title: "Anchors",
		Body: `<h1>Anchors</h1><pre>span id="sec-02" here</pre>` +
			`<span id="sec-01"></span><h2>First</h2><p>One.</p>` +
			`<span id="sec-02"></span><h2>Second</h2><p>Two.</p>`,
		Sections: []epub.Section{
			{Title: "First", Href: "text/chapter-001.xhtml#sec-01", Level: 2},
			{Title: "Second", Href: "text/chapter-001.xhtml#sec-02", Level: 2},
		},
	}}
	book.PageList = nil

	var buf bytes.Buffer
	if err := epub.Write(&buf, book); err != nil {
		t.Fatal(err)
	}
	if _, err := requireKindling(t).Build(context.Background(), buf.Bytes()); err != nil {
		t.Fatalf("Build: %v", err)
	}
}
