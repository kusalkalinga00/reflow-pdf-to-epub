package main

import (
	"bytes"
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
