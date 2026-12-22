package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/worker"
)

// workerCmd is the child side of the web server's conversion workers. It is
// deliberately absent from the usage text: people run reflow, not its workers.
func workerCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: reflow worker")
		return exitUsage
	}
	if err := worker.Serve(context.Background(), os.Stdin, stdout, stderr); err != nil {
		fmt.Fprintln(stderr, "reflow:", err)
		return exitFailure
	}
	return exitOK
}
