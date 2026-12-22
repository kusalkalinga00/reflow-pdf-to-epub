package worker

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/convert"
)

// TestHelperProcess is re-executed as the worker child by the process tests.
// It exits before returning, so the test binary's own PASS line never reaches
// the protocol stream.
func TestHelperProcess(t *testing.T) {
	mode := helperMode()
	if mode == "" {
		return
	}
	if mode == "auto" {
		data, _ := os.ReadFile(os.Getenv("REFLOW_WORKER_MODE_FILE"))
		mode = strings.TrimSpace(string(data))
	}

	writePIDFiles()

	switch mode {
	case "serve":
		if dump := os.Getenv("REFLOW_WORKER_DUMP"); dump != "" {
			data, _ := json.Marshal(struct {
				Argv []string `json:"argv"`
				Env  []string `json:"env"`
			}{os.Args, os.Environ()})
			if err := os.WriteFile(dump, data, 0o600); err != nil {
				fmt.Fprintln(os.Stderr, "dump:", err)
				os.Exit(2)
			}
		}
		if err := Serve(context.Background(), os.Stdin, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "worker:", err)
			os.Exit(1)
		}
		os.Exit(0)

	case "raw":
		consumeRequest()
		if file := os.Getenv("REFLOW_WORKER_RAW_FILE"); file != "" {
			data, err := os.ReadFile(file)
			if err != nil {
				fmt.Fprintln(os.Stderr, "raw:", err)
				os.Exit(2)
			}
			if _, err := os.Stdout.Write(data); err != nil {
				os.Exit(2)
			}
		}
		if marker := os.Getenv("REFLOW_WORKER_EXIT_MARKER"); marker != "" {
			_ = os.WriteFile(marker, []byte("exited"), 0o600)
		}
		os.Exit(envInt("REFLOW_WORKER_EXIT", 0))

	case "raw-linger":
		consumeRequest()
		writeRawFile()
		os.Stdout.Close()
		hang()

	case "raw-stderr-grandchild":
		consumeRequest()
		spawnGrandchildWithStderr()
		writeRawFile()
		os.Exit(envInt("REFLOW_WORKER_EXIT", 0))

	case "barrier":
		consumeRequest()
		if release := os.Getenv("REFLOW_WORKER_RELEASE"); release != "" {
			// Giving up must fail the job: a child that finished anyway would
			// let two conversions run one after the other and still pass.
			deadline := time.Now().Add(5 * time.Second)
			for {
				if _, err := os.Stat(release); err == nil {
					break
				}
				if time.Now().After(deadline) {
					os.Exit(3)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		payload, _ := json.Marshal(resultWire{Pages: 1})
		os.Stdout.Write(frameBytes(frameResult, payload))
		os.Stdout.Write(frameBytes(frameEPUB, []byte("EPUB")))
		os.Exit(0)

	case "error-no-read":
		// Close the input first and wait, so the parent's write fails well
		// before the error frame arrives.
		_ = os.Stdin.Close()
		time.Sleep(100 * time.Millisecond)
		payload, _ := json.Marshal(errorWire{
			Kind:    kindEncrypted,
			Message: "pdf requires a password: it is encrypted",
		})
		os.Stdout.Write(frameBytes(frameError, payload))
		os.Exit(2)

	case "close-stdin-hang":
		_ = os.Stdin.Close()
		hang()

	case "error-hang":
		consumeRequest()
		spawnGrandchild()
		kind := os.Getenv("REFLOW_WORKER_ERROR_KIND")
		if kind == "" {
			kind = kindOther
		}
		message := os.Getenv("REFLOW_WORKER_ERROR_MESSAGE")
		if message == "" {
			message = "failed"
		}
		payload, _ := json.Marshal(errorWire{Kind: kind, Message: message})
		os.Stdout.Write(frameBytes(frameError, payload))
		hang()

	case "exit-no-result":
		consumeRequest()
		os.Exit(0)

	case "crash":
		consumeRequest()
		spawnGrandchild()
		if file := os.Getenv("REFLOW_WORKER_STDERR_FILE"); file != "" {
			data, _ := os.ReadFile(file)
			os.Stderr.Write(data)
		}
		os.Exit(envInt("REFLOW_WORKER_EXIT", 2))

	case "hang":
		consumeRequest()
		spawnGrandchild()
		hang()

	case "parent":
		pdf := os.Getenv("REFLOW_WORKER_PDF")
		f, err := os.Open(pdf)
		if err != nil {
			fmt.Fprintln(os.Stderr, "parent:", err)
			os.Exit(2)
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			fmt.Fprintln(os.Stderr, "parent:", err)
			os.Exit(2)
		}
		validate := os.Getenv("REFLOW_WORKER_PARENT_VALIDATE") == "1"
		ocr := os.Getenv("REFLOW_WORKER_PARENT_OCR") == "1"
		runner, err := NewRunner(1, Options{
			Command:  helperCommand("serve"),
			OCR:      ocr,
			Validate: validate,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "parent:", err)
			os.Exit(2)
		}
		_, err = runner.Run(context.Background(), f, info.Size(), convert.DocOptions{Name: "book.pdf"})
		if err != nil {
			fmt.Fprintln(os.Stderr, "parent run:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(2)
}

func writeRawFile() {
	file := os.Getenv("REFLOW_WORKER_RAW_FILE")
	if file == "" {
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "raw:", err)
		os.Exit(2)
	}
	if _, err := os.Stdout.Write(data); err != nil {
		os.Exit(2)
	}
}

func spawnGrandchildWithStderr() {
	file := os.Getenv("REFLOW_WORKER_GRANDCHILD_PIDFILE")
	if file == "" {
		return
	}
	cmd := exec.Command("sleep", "300")
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "grandchild:", err)
		return
	}
	_ = os.WriteFile(file, []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
}

func helperMode() string {
	for i, arg := range os.Args {
		if arg == "--" && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
	}
	return ""
}

func helperCommand(mode string) []string {
	return []string{os.Args[0], "-test.run=^TestHelperProcess$", "--", mode}
}

func envInt(name string, fallback int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func writePIDFiles() {
	pid := os.Getpid()
	if dir := os.Getenv("REFLOW_WORKER_PIDDIR"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, strconv.Itoa(pid)), []byte(strconv.Itoa(pid)), 0o600)
	}
	if file := os.Getenv("REFLOW_WORKER_PIDFILE"); file != "" {
		_ = os.WriteFile(file, []byte(strconv.Itoa(pid)), 0o600)
	}
}

func spawnGrandchild() {
	file := os.Getenv("REFLOW_WORKER_GRANDCHILD_PIDFILE")
	if file == "" {
		return
	}
	cmd := exec.Command("sleep", "300")
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "grandchild:", err)
		return
	}
	_ = os.WriteFile(file, []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
}

func consumeRequest() {
	var lenBuf [4]byte
	if _, err := io.ReadFull(os.Stdin, lenBuf[:]); err != nil {
		os.Exit(2)
	}
	n := binary.BigEndian.Uint32(lenBuf[:])
	header := make([]byte, n)
	if _, err := io.ReadFull(os.Stdin, header); err != nil {
		os.Exit(2)
	}
	var req struct {
		Size int64 `json:"size"`
	}
	if err := json.Unmarshal(header, &req); err != nil {
		os.Exit(2)
	}
	if req.Size > 0 {
		if _, err := io.CopyN(io.Discard, os.Stdin, req.Size); err != nil {
			os.Exit(2)
		}
	}
}

func hang() {
	for {
		time.Sleep(time.Hour)
	}
}
