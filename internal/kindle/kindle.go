// Package kindle turns a finished EPUB into a verified AZW3 with kindling-cli.
//
// kindling-cli is an optional external program, located the same way as
// EPUBCheck: an environment override, then PATH, then a local installation.
// The finished book is checked against its source before it is handed back,
// because a converter that silently drops a chapter is worse than no
// converter at all.
package kindle

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ErrUnavailable means no kindling installation was found.
var ErrUnavailable = errors.New("kindling is not available")

// ErrMismatch means the built file does not carry the EPUB's content. It is never handed over.
var ErrMismatch = errors.New("the Kindle book does not match the EPUB")

// buildCeiling bounds one conversion, on top of any caller deadline.
const buildCeiling = 2 * time.Minute

// Build converts an EPUB to AZW3 and verifies the result before returning it.
//
// The child runs in one private temporary directory containing its input and
// output, with TMPDIR pointing there, so kindling's own EPUB extraction stays
// inside it and is removed on every exit path.
func (b *Builder) Build(ctx context.Context, epub []byte) ([]byte, error) {
	// Parse the EPUB once up front: a bad package fails before kindling runs,
	// and the same parse supplies both the PalmDB timestamp and the verify
	// comparison.
	side, err := parseEPUB(epub)
	if err != nil {
		return nil, fmt.Errorf("%w: epub cannot be read: %v", ErrMismatch, err)
	}
	inputData, err := prepareKindlingEPUB(epub)
	if err != nil {
		return nil, fmt.Errorf("%w: epub cannot be used: %v", ErrMismatch, err)
	}

	buildCtx, cancel := context.WithTimeout(ctx, buildCeiling)
	defer cancel()

	dir, err := os.MkdirTemp("", "reflow-kindle-")
	if err != nil {
		return nil, fmt.Errorf("kindle: create temporary directory: %s", pathlessError(err))
	}
	defer os.RemoveAll(dir)

	inputPath := filepath.Join(dir, "book.epub")
	outputPath := filepath.Join(dir, "book.azw3")
	if err := os.WriteFile(inputPath, inputData, 0o600); err != nil {
		return nil, fmt.Errorf("kindle: write input: %s", string(scrubTempPaths([]byte(err.Error()), dir)))
	}

	args := []string{
		"build", inputPath,
		"-o", outputPath,
		"--no-embed-source",
		"--no-validate",
	}
	// #nosec G204 -- b.name is a resolved kindling-cli installation from
	// operator configuration or PATH, the arguments are the fixed build
	// command, and inputPath is a temporary file this process wrote. Nothing
	// here comes from a request body.
	cmd := exec.CommandContext(buildCtx, b.name, args...)
	cmd.Env = envWithTMPDIR(os.Environ(), dir)
	cmd.WaitDelay = 5 * time.Second
	var out tailBuffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		if buildCtx.Err() != nil {
			return nil, withTail(fmt.Errorf("kindle: build: %w", buildCtx.Err()), out.String(), dir)
		}
		return nil, withTail(fmt.Errorf("kindle: build failed: %w", err), out.String(), dir)
	}

	output, err := os.ReadFile(outputPath)
	if err != nil {
		// Do not wrap the underlying error: it names the temporary path.
		return nil, withTail(fmt.Errorf("kindle: build wrote no output file"), out.String(), dir)
	}
	if len(output) < 44 {
		return nil, fmt.Errorf("%w: kindle output is truncated", ErrMismatch)
	}

	// kindling stamps the current time into the PalmDB created and modified
	// fields; they are the only bytes that vary between builds. Replace both
	// from the EPUB's dcterms:modified so identical inputs produce identical
	// files, using 0 when the timestamp is missing or out of Palm range.
	stamp := palmStamp(side)
	binary.BigEndian.PutUint32(output[36:40], stamp)
	binary.BigEndian.PutUint32(output[40:44], stamp)

	if err := verify(side, output); err != nil {
		return nil, err
	}
	return output, nil
}

func envWithTMPDIR(env []string, dir string) []string {
	filtered := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if strings.HasPrefix(kv, "TMPDIR=") {
			continue
		}
		filtered = append(filtered, kv)
	}
	return append(filtered, "TMPDIR="+dir)
}

// tailBuffer keeps only the last maxTail bytes of child output, so a noisy
// failure cannot grow memory without bound.
type tailBuffer struct {
	buf []byte
}

const maxTail = 4096

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > maxTail {
		t.buf = append(t.buf[:0], t.buf[len(t.buf)-maxTail:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.buf) }

// withTail appends the last few lines of output, bounded and with temporary
// paths removed.
func withTail(err error, output, dir string) error {
	tail := outputTail(output, dir)
	if tail == "" {
		return err
	}
	return fmt.Errorf("%w: %s", err, tail)
}

// tempPathVariants returns the temporary directory path as created and, when
// it exists, its symlink-resolved form (macOS reports /var while EvalSymlinks
// gives /private/var).
func tempPathVariants(dir string) []string {
	variants := []string{dir}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil && resolved != dir {
		variants = append(variants, resolved)
	}
	return variants
}

func scrubTempPaths(text []byte, dir string) []byte {
	s := string(text)
	for _, variant := range tempPathVariants(dir) {
		s = strings.ReplaceAll(s, variant+string(os.PathSeparator), "")
		s = strings.ReplaceAll(s, variant, "")
	}
	return []byte(s)
}

// pathlessError describes an OS error without the file path it carries.
func pathlessError(err error) string {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return fmt.Sprintf("%s: %v", pathErr.Op, pathErr.Err)
	}
	return err.Error()
}

func outputTail(output, dir string) string {
	output = string(scrubTempPaths([]byte(output), dir))
	lines := strings.Split(output, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	const maxLines = 6
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	tail := strings.Join(lines, "\n")
	if len(tail) > 1024 {
		tail = tail[len(tail)-1024:]
	}
	return tail
}
