package convert

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/testpdf"
)

func coloredRect(x0, y0, x1, y1 float64, r, g, b float64) testpdf.Path {
	return testpdf.Path{
		Ops:     []testpdf.PathOp{{Op: "re", Args: []float64{x0, y0, x1 - x0, y1 - y0}}},
		Fill:    true,
		FillRGB: [3]float64{r, g, b},
	}
}

func zipFiles(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("epub is not a zip: %v", err)
	}
	out := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		out[f.Name] = b
	}
	return out
}

func runConvert(t *testing.T, pdf []byte) Result {
	t.Helper()
	converter, err := New(Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer converter.Close()
	result, err := converter.Run(context.Background(), bytes.NewReader(pdf), int64(len(pdf)), DocOptions{Name: "figures.pdf"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return result
}

func figureImageFromEPUB(t *testing.T, files map[string][]byte) (string, image.Image) {
	t.Helper()
	for name, data := range files {
		if !strings.HasPrefix(name, "OEBPS/images/") || strings.Contains(name, "cover") {
			continue
		}
		var img image.Image
		var err error
		switch {
		case strings.HasSuffix(name, ".png"):
			img, err = png.Decode(bytes.NewReader(data))
		case strings.HasSuffix(name, ".jpg"), strings.HasSuffix(name, ".jpeg"):
			img, err = jpeg.Decode(bytes.NewReader(data))
		default:
			continue
		}
		if err == nil {
			return name, img
		}
	}
	t.Fatal("no figure image found in EPUB")
	return "", nil
}

func bodyTextOutsideFigures(html string) string {
	var b strings.Builder
	for {
		i := strings.Index(html, "<figure")
		if i < 0 {
			b.WriteString(html)
			break
		}
		b.WriteString(html[:i])
		html = html[i:]
		j := strings.Index(html, "</figure>")
		if j < 0 {
			break
		}
		html = html[j+len("</figure>"):]
	}
	return b.String()
}

func TestSyntheticVectorFigureWithCaption(t *testing.T) {
	bodyLines := []testpdf.Line{
		{Text: "The quick brown fox jumps over the lazy dog while the printer hums quietly in the background.", Size: 12, X: 72, Y: 790},
		{Text: "This second prose line keeps the character-weighted body font size stable at twelve points.", Size: 12, X: 72, Y: 776},
		{Text: "More ordinary prose sits above the diagram so captions and labels are smaller than body text.", Size: 12, X: 72, Y: 762},
		{Text: "The paragraph below the figure continues with ordinary body sized reading text for the page.", Size: 12, X: 72, Y: 390},
		{Text: "A final line of prose appears under the caption and above the bottom margin of the page.", Size: 12, X: 72, Y: 376},
	}
	pdf := testpdf.Build(1,
		testpdf.WithPaths(1,
			coloredRect(100, 480, 190, 570, 0.85, 0.25, 0.25),
			coloredRect(196, 480, 286, 570, 0.25, 0.5, 0.85),
			testpdf.Path{
				Ops:       []testpdf.PathOp{{Op: "m", Args: []float64{200, 525}}, {Op: "c", Args: []float64{205, 540, 210, 510, 215, 525}}},
				Stroke:    true,
				LineWidth: 2,
				StrokeRGB: [3]float64{0.1, 0.1, 0.1},
			},
		),
		testpdf.WithPages(
			append(append([]testpdf.Line{}, bodyLines[:3]...),
				testpdf.Line{Text: "1) Data", Size: 8, X: 115, Y: 525},
				testpdf.Line{Text: "2) Model", Size: 8, X: 210, Y: 525},
				testpdf.Line{Text: "Figure 1. Synthetic vector flow with labels", Size: 9, X: 100, Y: 448},
				bodyLines[3], bodyLines[4],
			),
		),
	)

	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)

	if got := strings.Count(body, "<figure"); got != 1 {
		t.Fatalf("figure count = %d, want 1:\n%s", got, body)
	}
	if got := strings.Count(body, "<figcaption"); got != 1 {
		t.Fatalf("figcaption count = %d, want 1:\n%s", got, body)
	}
	if !strings.Contains(body, "<figcaption>Figure 1. Synthetic vector flow with labels</figcaption>") {
		t.Errorf("caption missing from figcaption:\n%s", body)
	}
	if !strings.Contains(body, `alt="1) Data 2) Model"`) {
		t.Errorf("labels missing from figure alt:\n%s", body)
	}
	outside := bodyTextOutsideFigures(body)
	if strings.Contains(outside, "1) Data") || strings.Contains(outside, "2) Model") {
		t.Errorf("figure labels leaked into body text:\n%s", outside)
	}
	if !strings.Contains(result.Text, "Figure 1. Synthetic vector flow with labels") {
		t.Errorf("ParagraphText missing caption: %q", result.Text)
	}
}

func TestSyntheticTiledNegativeDFigures(t *testing.T) {
	const w, h = 20, 20
	rgb := make([]byte, w*h*3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			o := (y*w + x) * 3
			if y < h/2 {
				rgb[o] = 255 // sample top half red
			} else {
				rgb[o+2] = 255 // sample bottom half blue
			}
		}
	}
	spec := testpdf.FlateImage(rgb, w, h)
	pdf := testpdf.Build(1,
		testpdf.WithLines(
			testpdf.Line{Text: "The quick brown fox jumps over the lazy dog while the printer hums quietly in the background.", Size: 12, X: 72, Y: 790},
			testpdf.Line{Text: "This second prose line keeps the character-weighted body font size stable at twelve points.", Size: 12, X: 72, Y: 776},
			testpdf.Line{Text: "Figure 2. Tiled screenshot with flipped image matrices", Size: 9, X: 100, Y: 440},
			testpdf.Line{Text: "More ordinary prose sits below the figure and keeps the body text size dominant.", Size: 12, X: 72, Y: 360},
		),
		testpdf.WithImageAt(1, spec, [6]float64{100, 0, 0, -100, 100, 560}),
		testpdf.WithImageAt(1, spec, [6]float64{100, 0, 0, -100, 200, 560}),
	)

	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)
	if got := strings.Count(body, "<figure"); got != 1 {
		t.Fatalf("figure count = %d, want 1:\n%s", got, body)
	}
	files := zipFiles(t, result.EPUB)
	name, img := figureImageFromEPUB(t, files)
	if !strings.HasSuffix(name, ".jpg") {
		t.Errorf("tiled raster figure = %s, want jpeg (.jpg)", name)
	}
	b := img.Bounds()
	// The source samples are red on top and blue on bottom, drawn with a
	// negative d matrix. PDFium flips them when painting, so the displayed
	// upright figure is blue on top and red on bottom; raw samples would be
	// the wrong way up.
	top := img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/4)
	bottom := img.At(b.Min.X+b.Dx()/2, b.Min.Y+3*b.Dy()/4)
	tr, tg, tb, _ := top.RGBA()
	br, bg, bb, _ := bottom.RGBA()
	if tb>>8 < 180 || tr>>8 > 90 || tg>>8 > 90 {
		t.Errorf("top pixel = (%d,%d,%d), want blue (upright rendered flip)", tr>>8, tg>>8, tb>>8)
	}
	if br>>8 < 180 || bg>>8 > 90 || bb>>8 > 90 {
		t.Errorf("bottom pixel = (%d,%d,%d), want red (upright rendered flip)", br>>8, bg>>8, bb>>8)
	}
}

func TestSyntheticSidebarAndListingBarStayText(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithLines(
			testpdf.Line{Text: "The quick brown fox jumps over the lazy dog while the printer hums quietly in the background.", Size: 12, X: 72, Y: 790},
			testpdf.Line{Text: "This second prose line keeps the character-weighted body font size stable at twelve points.", Size: 12, X: 72, Y: 776},
			testpdf.Line{Text: "More ordinary prose sits above the sidebar and listing bar without any figure caption.", Size: 12, X: 72, Y: 762},
			testpdf.Line{Text: "Sidebar prose line one stays in the reading flow.", Size: 12, X: 370, Y: 680},
			testpdf.Line{Text: "Sidebar prose line two stays in the reading flow.", Size: 12, X: 370, Y: 666},
			testpdf.Line{Text: "Sidebar prose line three stays in the reading flow.", Size: 12, X: 370, Y: 652},
			testpdf.Line{Text: "Sidebar prose line four stays in the reading flow.", Size: 12, X: 370, Y: 638},
			testpdf.Line{Text: "Listing 2.1 Synthetic listing title bar", Size: 11, X: 82, Y: 305},
			testpdf.Line{Text: "The closing prose line remains ordinary body text.", Size: 12, X: 72, Y: 250},
		),
		testpdf.WithPaths(1,
			coloredRect(360, 520, 540, 700, 0.97, 0.96, 0.91),
			coloredRect(72, 300, 480, 318, 0.44, 0.65, 0.8),
		),
	)

	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)
	if strings.Contains(body, "<figure") || strings.Contains(body, "<img") {
		t.Fatalf("sidebar/listing bar was rasterized as a figure:\n%s", body)
	}
	for _, want := range []string{
		"Sidebar prose line one stays in the reading flow.",
		"Sidebar prose line four stays in the reading flow.",
		"Listing 2.1 Synthetic listing title bar",
	} {
		if !strings.Contains(result.Text, want) {
			t.Errorf("text %q missing from reading text: %q", want, result.Text)
		}
	}
}

func TestSyntheticVectorCoverBecomesEPUBCover(t *testing.T) {
	pdf := testpdf.Build(2,
		testpdf.WithPaths(1,
			coloredRect(20, 20, 300, 822, 0.35, 0.1, 0.1),
			coloredRect(310, 120, 575, 720, 0.95, 0.75, 0.2),
		),
		testpdf.WithPages(
			[]testpdf.Line{
				{Text: "VECTOR COVER", Size: 24, X: 60, Y: 760},
				{Text: "by Test Author", Size: 12, X: 60, Y: 730},
			},
			[]testpdf.Line{
				{Text: "The quick brown fox jumps over the lazy dog while the printer hums quietly in the background.", Size: 12, X: 72, Y: 790},
				{Text: "This second prose line keeps the character-weighted body font size stable at twelve points.", Size: 12, X: 72, Y: 776},
				{Text: "A third line of ordinary body prose sits on the chapter page after the cover.", Size: 12, X: 72, Y: 762},
			},
		),
	)

	result := runConvert(t, pdf)
	files := zipFiles(t, result.EPUB)
	opf, ok := files["OEBPS/package.opf"]
	if !ok {
		t.Fatal("missing package.opf")
	}
	if !strings.Contains(string(opf), `properties="cover-image"`) {
		t.Errorf("package.opf has no cover-image item:\n%s", opf)
	}
	foundCover := false
	for name := range files {
		if strings.HasPrefix(name, "OEBPS/images/cover.") {
			foundCover = true
		}
	}
	if !foundCover {
		t.Errorf("EPUB has no cover image entry: %v", mapKeys(files))
	}
	body := chapterBody(t, result.EPUB)
	if strings.Contains(body, "VECTOR COVER") || strings.Contains(body, "by Test Author") {
		t.Errorf("cover text stayed in the reading flow:\n%s", body)
	}
	if !strings.Contains(body, "The quick brown fox jumps over the lazy dog") {
		t.Errorf("chapter body missing page two prose:\n%s", body)
	}
}

func mapKeys(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestSyntheticJSONBracesJoinedToFigure(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithLines(
			testpdf.Line{Text: "The quick brown fox jumps over the lazy dog while the printer hums quietly in the background.", Size: 12, X: 72, Y: 790},
			testpdf.Line{Text: "This second prose line keeps the character-weighted body font size stable at twelve points.", Size: 12, X: 72, Y: 776},
			testpdf.Line{Text: "More ordinary prose sits above the JSON figure without any figure caption text here.", Size: 12, X: 72, Y: 762},
			testpdf.Line{Text: `{"instruction": "Identify the correct word."}`, Size: 4.2, X: 100, Y: 520, Font: "mono"},
			testpdf.Line{Text: `{"output": "The correct spelling is Occasion."}`, Size: 4.2, X: 100, Y: 450, Font: "mono"},
			testpdf.Line{Text: `{"instruction": "Convert 45 kilometers."}`, Size: 4.2, X: 100, Y: 410, Font: "mono"},
			testpdf.Line{Text: "{", Size: 6.35, X: 72, Y: 516, Font: "mono"},
			testpdf.Line{Text: "}", Size: 6.19, X: 72, Y: 446, Font: "mono"},
			testpdf.Line{Text: "{", Size: 6.02, X: 72, Y: 406, Font: "mono"},
			testpdf.Line{Text: "}", Size: 6.36, X: 72, Y: 404, Font: "mono"},
			testpdf.Line{Text: "Figure 9.1 JSON braces beside mono figure labels", Size: 9, X: 100, Y: 340},
			testpdf.Line{Text: "Ordinary prose below the figure continues with body sized reading text on the page.", Size: 12, X: 72, Y: 300},
		),
		testpdf.WithPaths(1,
			coloredRect(90, 370, 480, 590, 0.95, 0.94, 0.9),
		),
	)

	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)
	if !strings.Contains(body, "<figcaption>Figure 9.1 JSON braces beside mono figure labels</figcaption>") {
		t.Fatalf("figure caption missing:\n%s", body)
	}
	if strings.Contains(body, "<pre") {
		t.Errorf("orphan brace-only code block remains in chapter:\n%s", body)
	}
	for _, brace := range []string{"<p>{</p>", "<p>}</p>", "<p>{\n}</p>"} {
		if strings.Contains(body, brace) {
			t.Errorf("orphan brace paragraph %q remains in chapter:\n%s", brace, body)
		}
	}
}

func TestSyntheticRotatedPageFigureIsUpright(t *testing.T) {
	pdf := testpdf.Build(1,
		testpdf.WithMediaBox(func(int) string { return "[0 0 600 800]" }),
		testpdf.WithRotate(1, 90),
		testpdf.WithLines(
			testpdf.Line{Text: "The quick brown fox jumps over the lazy dog while the printer hums quietly in the background.", Size: 12, X: 60, Y: 760},
			testpdf.Line{Text: "This second prose line keeps the character-weighted body font size stable at twelve points.", Size: 12, X: 60, Y: 746},
			testpdf.Line{Text: "Figure 5. Rotated page figure with colored quadrants", Size: 9, X: 150, Y: 280},
			testpdf.Line{Text: "More ordinary prose sits below the figure and keeps the body text size dominant.", Size: 12, X: 60, Y: 240},
		),
		testpdf.WithPaths(1,
			coloredRect(150, 300, 250, 400, 0.9, 0.15, 0.15),
			coloredRect(250, 400, 350, 500, 0.15, 0.3, 0.9),
		),
	)

	result := runConvert(t, pdf)
	body := chapterBody(t, result.EPUB)
	if got := strings.Count(body, "<figure"); got != 1 {
		t.Fatalf("figure count = %d, want 1:\n%s", got, body)
	}
	files := zipFiles(t, result.EPUB)
	_, img := figureImageFromEPUB(t, files)
	b := img.Bounds()
	// Rotation 90 maps user (x,y) to displayed (y,x); the red block drawn at
	// low user x/y appears top-left, and the blue block at high x/y appears
	// bottom-right when the region is cropped upright.
	topLeft := img.At(b.Min.X+b.Dx()/4, b.Min.Y+b.Dy()/4)
	bottomRight := img.At(b.Min.X+3*b.Dx()/4, b.Min.Y+3*b.Dy()/4)
	r, g, bl, _ := topLeft.RGBA()
	if r>>8 < 170 || g>>8 > 90 || bl>>8 > 90 {
		t.Errorf("top-left = (%d,%d,%d), want red", r>>8, g>>8, bl>>8)
	}
	r, g, bl, _ = bottomRight.RGBA()
	if bl>>8 < 170 || r>>8 > 90 || g>>8 > 110 {
		t.Errorf("bottom-right = (%d,%d,%d), want blue", r>>8, g>>8, bl>>8)
	}
}
