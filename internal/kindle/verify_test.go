package kindle

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/epub"
)

func buildVariant(t *testing.T, b *Builder, book epub.Book) []byte {
	t.Helper()
	data := bookBytes(t, book)
	out, err := b.Build(context.Background(), data)
	if err != nil {
		t.Fatalf("Build variant: %v", err)
	}
	return out
}

func expectMismatch(t *testing.T, side *epubSide, azw3 []byte, secrets []string) error {
	t.Helper()
	err := verify(side, azw3)
	if !errors.Is(err, ErrMismatch) {
		t.Fatalf("verify err = %v, want ErrMismatch", err)
	}
	msg := err.Error()
	for _, secret := range secrets {
		if strings.Contains(msg, secret) {
			t.Errorf("mismatch error carries book text %q: %v", secret, msg)
		}
	}
	return err
}

func TestVerifierCatchesMutations(t *testing.T) {
	b := requireKindling(t)
	originalData := bookBytes(t, richBook(t))
	originalAzw3, err := b.Build(context.Background(), originalData)
	if err != nil {
		t.Fatalf("Build original: %v", err)
	}
	originalSide, err := parseEPUB(originalData)
	if err != nil {
		t.Fatalf("parseEPUB: %v", err)
	}
	if err := verify(originalSide, originalAzw3); err != nil {
		t.Fatalf("valid build failed verify: %v", err)
	}

	secrets := []string{
		"Quetzalflame", "Alpha", "Beta", "Gamma", "HeadA", "CellA",
		"Detail Okapi", "Doubled Spaces", "Part Zebra", "Part Rhino", "Part Yak",
		"Quill Chapter", "Second Quill", "Zorvath", "Figure one",
	}

	t.Run("lost word", func(t *testing.T) {
		variant := richBook(t)
		old := "Quetzalflame opened the river gate quietly."
		if !strings.Contains(variant.Chapters[0].Body, old) {
			t.Fatal("fixture lacks the expected sentence")
		}
		variant.Chapters[0].Body = strings.Replace(variant.Chapters[0].Body, old, "The river gate stayed quiet.", 1)
		azw3 := buildVariant(t, b, variant)
		expectMismatch(t, originalSide, azw3, secrets)
	})

	t.Run("lost image", func(t *testing.T) {
		variant := richBook(t)
		imgTag := `<img src="../images/fig-001.png" alt="Diagram"/>`
		if !strings.Contains(variant.Chapters[0].Body, imgTag) {
			t.Fatal("fixture lacks the expected image tag")
		}
		variant.Chapters[0].Body = strings.Replace(variant.Chapters[0].Body, imgTag, "", 1)
		azw3 := buildVariant(t, b, variant)
		err := expectMismatch(t, originalSide, azw3, secrets)
		if !strings.Contains(err.Error(), "image count") {
			t.Errorf("err = %v, want image count mismatch", err)
		}
	})

	t.Run("lost contents entry", func(t *testing.T) {
		variant := richBook(t)
		if len(variant.Chapters[0].Sections) == 0 {
			t.Fatal("fixture has no sections")
		}
		variant.Chapters[0].Sections = variant.Chapters[0].Sections[:len(variant.Chapters[0].Sections)-1]
		azw3 := buildVariant(t, b, variant)
		err := expectMismatch(t, originalSide, azw3, secrets)
		if !strings.Contains(err.Error(), "contents entry count") {
			t.Errorf("err = %v, want contents entry count mismatch", err)
		}
	})

	t.Run("renamed contents entry", func(t *testing.T) {
		variant := richBook(t)
		variant.Chapters[0].Sections[0].Title = "Part Rhino"
		azw3 := buildVariant(t, b, variant)
		err := expectMismatch(t, originalSide, azw3, secrets)
		if !strings.Contains(err.Error(), "label differs") && !strings.Contains(err.Error(), "contents entry") {
			t.Errorf("err = %v, want contents label mismatch", err)
		}
	})

	t.Run("flattened contents entry", func(t *testing.T) {
		variant := richBook(t)
		for i := range variant.Chapters[0].Sections {
			variant.Chapters[0].Sections[i].Level = 2
		}
		azw3 := buildVariant(t, b, variant)
		err := expectMismatch(t, originalSide, azw3, secrets)
		if !strings.Contains(err.Error(), "depth differs") {
			t.Errorf("err = %v, want contents depth mismatch", err)
		}
	})

	t.Run("truncated file", func(t *testing.T) {
		truncated := originalAzw3[:len(originalAzw3)/2]
		err := expectMismatch(t, originalSide, truncated, secrets)
		if !strings.Contains(err.Error(), "cannot be decoded") {
			t.Errorf("err = %v, want decode failure", err)
		}
	})
}
