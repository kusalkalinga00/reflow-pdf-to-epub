package kindle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestNewUsesKindlingBinWhenNonEmpty(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "explicit-kindling")
	writeExecutable(t, bin, "exit 0")
	t.Setenv("KINDLING_BIN", bin)

	b, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if b.name != bin {
		t.Errorf("name = %q, want %q", b.name, bin)
	}
}

func TestNewTreatsEmptyKindlingBinAsUnset(t *testing.T) {
	binDir := t.TempDir()
	bin := filepath.Join(binDir, "kindling-cli")
	writeExecutable(t, bin, "exit 0")
	t.Setenv("KINDLING_BIN", "")
	t.Setenv("PATH", binDir)
	t.Chdir(t.TempDir())

	b, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if b.name != bin {
		t.Errorf("name = %q, want PATH match %q", b.name, bin)
	}
}

func TestNewRejectsMissingOrDirectoryKindlingBin(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "not-installed")
		t.Setenv("KINDLING_BIN", missing)
		_, err := New()
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
		if !strings.Contains(err.Error(), missing) {
			t.Errorf("err = %q, want it to name %q", err, missing)
		}
	})

	t.Run("directory", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("KINDLING_BIN", dir)
		_, err := New()
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
		if !strings.Contains(err.Error(), dir) {
			t.Errorf("err = %q, want it to name %q", err, dir)
		}
	})
}

func TestNewFallsBackToNewestLocalInstall(t *testing.T) {
	work := t.TempDir()
	older := filepath.Join(work, ".kindling", "0.45.0", "kindling-cli")
	newer := filepath.Join(work, ".kindling", "0.46.4", "kindling-cli")
	writeExecutable(t, older, "exit 0")
	writeExecutable(t, newer, "exit 0")
	if err := os.Chtimes(older, time.Unix(1000, 0), time.Unix(1000, 0)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(newer, time.Unix(2000, 0), time.Unix(2000, 0)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KINDLING_BIN", "")
	t.Setenv("PATH", t.TempDir())
	t.Chdir(work)

	b, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if b.name != filepath.Join(".kindling", "0.46.4", "kindling-cli") {
		t.Errorf("name = %q, want newest local install", b.name)
	}
}

func TestNewWithoutAnyInstallation(t *testing.T) {
	t.Setenv("KINDLING_BIN", "")
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())

	_, err := New()
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}
