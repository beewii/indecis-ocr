package ocr

import (
	"strings"
	"testing"

	"github.com/beewii/indecis-ocr/internal/pdf"
)

// mdPage is a page of 600×800 pixels; each line is "size|text" set at x,
// one under the other from y (pixels and points alike), with bold lines
// marked "b".
type mdLineSpec struct {
	x, y float64
	size float64
	bold bool
	text string
}

func mdPage(n int, specs ...mdLineSpec) PageLayout {
	p := PageLayout{Page: n, Width: 600, Height: 800}
	for _, s := range specs {
		w := float64(len([]rune(s.text))) * s.size / 2
		p.Lines = append(p.Lines, LayoutLine{
			Box:   Box{s.x, s.y, s.x + w, s.y + 1.2*s.size},
			Text:  s.text,
			Style: &Style{Size: s.size, Bold: s.bold},
		})
	}
	return p
}

// body is a column of body lines at 10 points from y.
func body(y float64, lines ...string) []mdLineSpec {
	var out []mdLineSpec
	for i, l := range lines {
		out = append(out, mdLineSpec{x: 50, y: y + 12*float64(i), size: 10, text: l})
	}
	return out
}

func TestMarkdownBlocks(t *testing.T) {
	specs := []mdLineSpec{{x: 50, y: 100, size: 20, text: "Le titre"}}
	specs = append(specs, mdLineSpec{x: 50, y: 150, size: 10, bold: true, text: "1. Introduction"})
	specs = append(specs, body(170, "Un paragraphe sur deux lignes, dont un mot cou-", "pé en fin de ligne.")...)
	specs = append(specs, mdLineSpec{x: 50, y: 210, size: 10, text: "• une puce"})
	specs = append(specs, mdLineSpec{x: 50, y: 222, size: 10, text: "• une autre"})
	specs = append(specs, mdLineSpec{x: 70, y: 234, size: 10, text: "– en dessous"})
	specs = append(specs, mdLineSpec{x: 290, y: 780, size: 10, text: "3"}) // page number
	md, files := Markdown([]PageLayout{mdPage(1, specs...)}, MarkdownOptions{})
	want := `# Le titre

## 1. Introduction

Un paragraphe sur deux lignes, dont un mot coupé en fin de ligne.

- une puce
- une autre
  - en dessous
`
	if md != want || len(files) != 0 {
		t.Errorf("got\n%s\nwant\n%s", md, want)
	}
}

func TestMarkdownSpans(t *testing.T) {
	gs := word("Un", 100, 100)
	bold := word("mot", 115, 100)
	for i := range bold {
		bold[i].Bold = true
	}
	gs = append(append(gs, bold...), word("gras*", 135, 100)...)
	l := layerLines(gs, nil, 600, 800, false)
	if len(l.Lines) != 1 || l.Lines[0].Style == nil || len(l.Lines[0].Style.Spans) != 3 {
		t.Fatalf("lines %+v", l.Lines)
	}
	p := PageLayout{Width: 600, Height: 800, Lines: []LayoutLine{{Box: l.Boxes[0], Text: l.Lines[0].Text, Style: l.Lines[0].Style}}}
	md, _ := Markdown([]PageLayout{p}, MarkdownOptions{})
	if want := "Un **mot** gras\\*\n"; md != want {
		t.Errorf("got %q, want %q", md, want)
	}
}

func TestMarkdownPages(t *testing.T) {
	// A running head on each page, a paragraph going on over the page
	// break, a footnote between, a logo on every page and a figure.
	logo := Figure{Box: Box{500, 10, 560, 60}, Key: "logo", Ext: "png", Data: []byte("logo")}
	fig := Figure{Box: Box{50, 300, 400, 500}, Key: "fig", Ext: "jpg", Data: []byte("fig")}
	var pages []PageLayout
	for n := 1; n <= 3; n++ {
		specs := []mdLineSpec{{x: 50, y: 20, size: 9, text: "Revue des choses, 2024"}}
		switch n {
		case 1:
			specs = append(specs, body(100, "Une phrase qui se poursuit sur la")...)
			specs = append(specs, mdLineSpec{x: 50, y: 700, size: 8, text: "1 Une note."})
		case 2:
			specs = append(specs, body(100, "page suivante.")...)
		case 3:
			specs = append(specs, body(100, "Avant la figure.")...)
			specs = append(specs, body(600, "Après la figure.")...)
		}
		p := mdPage(n, specs...)
		p.Figures = []Figure{logo}
		if n == 3 {
			p.Figures = append(p.Figures, fig)
		}
		pages = append(pages, p)
	}
	md, files := Markdown(pages, MarkdownOptions{Images: "img"})
	want := `Une phrase qui se poursuit sur la page suivante.

1 Une note.

Avant la figure.

![](img/p3-1.jpg)

Après la figure.
`
	if md != want {
		t.Errorf("got\n%s\nwant\n%s", md, want)
	}
	if len(files) != 1 || files[0].Name != "img/p3-1.jpg" || string(files[0].Data) != "fig" {
		t.Errorf("files %+v", files)
	}
}

func TestMarkdownEscape(t *testing.T) {
	for _, c := range []struct {
		in, want string
		math     bool
	}{
		{"a*b_c [x](y) <z> 5 $", `a\*b\_c [x\](y) \<z> 5 \$`, false},
		{"soit $a_1*b$ et c_2", `soit $a_1*b$ et c\_2`, true},
	} {
		if got := escape(c.in, c.math); got != c.want {
			t.Errorf("escape(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := escapeStart("12. pas une liste"); got != `12\. pas une liste` {
		t.Errorf("escapeStart: %q", got)
	}
}

func TestLayerDropCap(t *testing.T) {
	// A 30-point W over three lines, then the text at 10 points.
	gs := []pdf.Glyph{{Text: "W", X0: 50, X1: 75, Y0: 92, Y1: 124, Dx: 1, Size: 30, Known: true}}
	gs = append(gs, word("orldwide", 76, 100)...)
	l := layerLines(gs, nil, 600, 800, false)
	if len(l.Lines) != 1 || l.Lines[0].Text != "Worldwide" {
		t.Fatalf("lines %+v", l.Lines)
	}
	if b := l.Boxes[0]; b.Y1-b.Y0 > 12 {
		t.Errorf("box %+v: the drop cap's height", b)
	}
	if !strings.Contains(l.Lines[0].Text, "W") || l.Lines[0].Style.Size != 10 {
		t.Errorf("style %+v", l.Lines[0].Style)
	}
}

// Footnotes, in small type at a page's end, as Markdown footnotes.
func TestMarkdownNotes(t *testing.T) {
	line := func(y float64, text string, size float64) LayoutLine {
		return LayoutLine{Box: Box{X0: 100, Y0: y, X1: 900, Y1: y + size*2}, Text: text, Style: &Style{Size: size}}
	}
	page := PageLayout{Page: 1, Width: 1000, Height: 1400, Lines: []LayoutLine{
		line(200, "Le texte du rapport cite une source qui suit.", 11),
		line(230, "Une seconde phrase du même paragraphe, assez longue, qui va", 11),
		line(260, "jusqu'au bout de la ligne et continue encore sur la suivante, et", 11),
		line(290, "encore une ligne pour que le texte courant soit le plus fréquent.", 11),
		line(1200, "1 Moro M.-R., Brison J.-L., 2016, rapport Mission bien-être,", 8),
		line(1220, "novembre.", 8),
		line(1240, "2 Haut conseil de la famille, 2019.", 8),
	}}
	md, _ := Markdown([]PageLayout{page}, MarkdownOptions{Notes: true})
	want := "[^1]: Moro M.-R., Brison J.-L., 2016, rapport Mission bien-être, novembre.\n[^2]: Haut conseil de la famille, 2019."
	if !strings.Contains(md, want) {
		t.Errorf("notes:\n%s\nwant\n%s", md, want)
	}
	md, _ = Markdown([]PageLayout{page}, MarkdownOptions{})
	if strings.Contains(md, "[^") || !strings.Contains(md, "1 Moro") {
		t.Errorf("without Notes:\n%s", md)
	}
}
