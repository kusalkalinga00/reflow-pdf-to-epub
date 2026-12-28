package kindle

import (
	"os"
	"testing"
)

func FuzzDecodeKF8(f *testing.F) {
	seed, err := os.ReadFile("testdata/small.azw3")
	if err != nil {
		f.Fatalf("read fuzz seed: %v", err)
	}
	f.Add(seed)
	f.Fuzz(func(t *testing.T, data []byte) {
		book, err := decodeKF8(data)
		if err != nil {
			return
		}
		_, _ = scanText([]byte(book.html))
	})
}
