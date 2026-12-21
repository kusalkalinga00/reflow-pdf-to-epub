package render

import "fmt"

// equationXHTML renders one rasterised display equation.
func equationXHTML(p Paragraph, a *assets) string {
	if p.Image == nil {
		return ""
	}
	alt := p.Alt
	if alt == "" {
		alt = "Equation"
	}
	return fmt.Sprintf("<figure class=\"equation\"><img src=\"../images/%s\" alt=\"%s\"/></figure>\n",
		a.add(p.Image), escape(alt))
}
