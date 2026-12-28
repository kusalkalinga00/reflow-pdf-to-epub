package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestLockedLogfSerializesConcurrentWrites(t *testing.T) {
	var buf bytes.Buffer
	logf := lockedLogf(&buf)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				logf("line %d\n", j)
			}
		}()
	}
	wg.Wait()
	if got := strings.Count(buf.String(), "\n"); got != 400 {
		t.Errorf("lines = %d, want 400", got)
	}
}

type fakeKindleBuilder struct {
	out []byte
	err error
}

func (f fakeKindleBuilder) Build(context.Context, []byte) ([]byte, error) {
	return f.out, f.err
}

func TestKindleAdapterLogsFailuresAndPassesThemThrough(t *testing.T) {
	boom := errors.New("kindle exploded")
	cancelled := fmt.Errorf("kindle: build: %w", context.Canceled)

	tests := []struct {
		name    string
		builder fakeKindleBuilder
		wantLog bool
	}{
		{name: "failure is logged", builder: fakeKindleBuilder{err: boom}, wantLog: true},
		{name: "timeout is logged", builder: fakeKindleBuilder{err: context.DeadlineExceeded}, wantLog: true},
		{name: "cancelled build is silent", builder: fakeKindleBuilder{err: cancelled}},
		{name: "success is silent", builder: fakeKindleBuilder{out: []byte("azw3")}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var logged []string
			adapter := kindleAdapter{
				builder: tc.builder,
				logf: func(format string, args ...any) {
					logged = append(logged, fmt.Sprintf(format, args...))
				},
			}
			out, err := adapter.Build(context.Background(), []byte("epub"))

			if err != tc.builder.err {
				t.Fatalf("error = %v, want the builder's error unchanged (%v)", err, tc.builder.err)
			}
			if tc.builder.err == nil && string(out) != string(tc.builder.out) {
				t.Errorf("output = %q, want %q", out, tc.builder.out)
			}
			if !tc.wantLog {
				if len(logged) != 0 {
					t.Errorf("logged %v, want silence", logged)
				}
				return
			}
			if len(logged) != 1 {
				t.Fatalf("logged %d lines, want 1: %v", len(logged), logged)
			}
			if !strings.Contains(logged[0], tc.builder.err.Error()) || !strings.HasSuffix(logged[0], "\n") {
				t.Errorf("log line = %q, want the error and a newline", logged[0])
			}
		})
	}
}
