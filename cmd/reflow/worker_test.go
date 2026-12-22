package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestWorkerRejectsArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"worker", "extra"}, &stdout, &stderr); code != exitUsage {
		t.Fatalf("exit code = %d, want %d", code, exitUsage)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), "worker") {
		t.Errorf("stderr = %q, want usage text", stderr.String())
	}
}

func TestHelpDoesNotMentionWorker(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		t.Run(arg, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run([]string{arg}, &stdout, &stderr); code != exitOK {
				t.Fatalf("exit code = %d, want %d", code, exitOK)
			}
			if strings.Contains(stdout.String(), "worker") {
				t.Errorf("help text mentions the hidden worker subcommand:\n%s", stdout.String())
			}
		})
	}
}
