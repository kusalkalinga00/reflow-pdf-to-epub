// Command reflow converts PDF files into reflowable EPUB 3 ebooks.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/version"
)

// Exit codes are part of the CLI contract: scripts branch on them.
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

const usageText = `reflow converts PDF files into reflowable EPUB 3 ebooks, and into Kindle AZW3 with kindling-cli.

usage:
  reflow <command> [arguments]

commands:
  convert   convert a PDF into an EPUB (AZW3 with kindling-cli)
  corpus    run the quality corpus and report metrics
  serve     start the local conversion UI
  extract   recover text and print the intermediate document model
  inspect   report the structure and metadata of a PDF
  version   print build version information
  help      print this message

Run "reflow <command> -h" for a command's flags.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is separated from main so the command surface is testable without
// spawning a process.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}

	switch args[0] {
	case "convert":
		return convertCmd(args[1:], stdout, stderr)
	case "corpus":
		return corpusCmd(args[1:], stdout, stderr)
	case "serve":
		return serveCmd(args[1:], stdout, stderr)
	case "extract":
		return extractDoc(args[1:], stdout, stderr)
	case "inspect":
		return inspect(args[1:], stdout, stderr)
	case "worker":
		return workerCmd(args[1:], stdout, stderr)
	case "version", "-v", "--version":
		fmt.Fprintln(stdout, version.String())
		return exitOK
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usageText)
		return exitOK
	default:
		fmt.Fprintf(stderr, "reflow: unknown command %q\n\n%s", args[0], usageText)
		return exitUsage
	}
}
