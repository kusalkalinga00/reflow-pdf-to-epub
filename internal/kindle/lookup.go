package kindle

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Builder converts EPUB bytes to AZW3 bytes. It is safe for concurrent use.
type Builder struct {
	name string
}

// New locates kindling-cli.
//
// KINDLING_BIN is the explicit installation; a `kindling-cli` on PATH is next,
// then the installer's .kindling/<version>/kindling-cli under the working
// directory, so `make kindling` + `./bin/reflow` works without an exported
// variable.
func New() (*Builder, error) {
	if bin := os.Getenv("KINDLING_BIN"); bin != "" {
		// #nosec G703 -- the path is operator configuration from the
		// environment, not request data; stat is only a presence check before
		// passing it to the subprocess.
		info, err := os.Stat(bin)
		if err != nil || info.IsDir() {
			return nil, fmt.Errorf("%w: %s", ErrUnavailable, bin)
		}
		return &Builder{name: bin}, nil
	}

	if path, err := exec.LookPath("kindling-cli"); err == nil {
		return &Builder{name: path}, nil
	}

	matches, _ := filepath.Glob(filepath.Join(".kindling", "*", "kindling-cli"))
	var newest string
	var newestTime int64 = -1
	for _, match := range matches {
		// #nosec G703 -- installer layout under the working directory; stat is
		// only a presence and age check before passing it to the subprocess.
		info, err := os.Stat(match)
		if err != nil || info.IsDir() {
			continue
		}
		if mtime := info.ModTime().UnixNano(); mtime > newestTime {
			newest = match
			newestTime = mtime
		}
	}
	if newest != "" {
		return &Builder{name: newest}, nil
	}

	return nil, fmt.Errorf("%w: set KINDLING_BIN or install kindling-cli", ErrUnavailable)
}
