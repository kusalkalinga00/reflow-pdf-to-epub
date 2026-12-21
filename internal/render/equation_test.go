package render

import (
	"strings"
	"testing"

	"github.com/kusalkalinga00/reflow-pdf-to-epub/internal/idm"
)

func TestEquationXHTMLRendersCenteredFigureWithAlt(t *testing.T) {
	img := &idm.Image{Data: []byte("equation-png"), MediaType: "image/png"}
	got := equationXHTML(Paragraph{Kind: idm.KindEquation, Image: img}, &assets{})
	want := "<figure class=\"equation\"><img src=\"../images/fig-001.png\" alt=\"Equation\"/></figure>\n"
	if got != want {
		t.Errorf("equationXHTML = %q, want %q", got, want)
	}
}

func TestEquationXHTMLKeepsCustomAltAndEscapesIt(t *testing.T) {
	img := &idm.Image{Data: []byte("equation-png-2"), MediaType: "image/png"}
	got := equationXHTML(Paragraph{Kind: idm.KindEquation, Alt: `x < y & "z"`, Image: img}, &assets{})
	if !strings.Contains(got, `<figure class="equation"><img src="../images/fig-001.png" alt="x &lt; y &amp; &#34;z&#34;"/></figure>`) {
		t.Errorf("equationXHTML = %q, want escaped custom alt inside the equation figure", got)
	}
}

func TestEquationXHTMLSkipsMissingImage(t *testing.T) {
	if got := equationXHTML(Paragraph{Kind: idm.KindEquation, Alt: "Equation"}, &assets{}); got != "" {
		t.Errorf("equationXHTML without image = %q, want empty", got)
	}
}
