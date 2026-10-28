package ocr

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/beewii/indecis-ocr/internal/pdf"
)

// cell is a line of text at x, y, 10 high, 5 a character.
func cell(text string, x, y float64) mdLineSpec {
	return mdLineSpec{x: x, y: y, size: 10, text: text}
}

func TestMarkdownBooktabs(t *testing.T) {
	// A caption, then a table with rules over and under its header and
	// under its body, columns found from the blanks between them.
	specs := []mdLineSpec{cell("Table 1. Some values", 50, 80)}
	for i, row := range [][]string{{"Name", "Size", "Note"}, {"alpha", "1", "first"}, {"beta", "22", "second one"}, {"gamma", "333", "third"}} {
		y := 110 + 14*float64(i)
		if i > 0 {
			y += 6
		}
		for k, c := range row {
			specs = append(specs, cell(c, 50+120*float64(k), y))
		}
	}
	p := mdPage(1, specs...)
	p.Rules = []Box{{48, 104, 400, 105}, {48, 125, 400, 126}, {48, 180, 400, 181}}
	md, _ := Markdown([]PageLayout{p}, MarkdownOptions{})
	want := `Table 1. Some values

| Name | Size | Note |
| --- | --- | --- |
| alpha | 1 | first |
| beta | 22 | second one |
| gamma | 333 | third |
`
	if md != want {
		t.Errorf("got\n%s\nwant\n%s", md, want)
	}
}

func TestMarkdownGrid(t *testing.T) {
	// A grid, a cell of two lines, a bar in a cell.
	specs := []mdLineSpec{
		cell("Key", 55, 105), cell("Value", 155, 105),
		cell("a|b", 55, 125), cell("one", 155, 125), cell("two", 155, 137),
		cell("c", 55, 155), cell("three", 155, 155),
	}
	p := mdPage(1, specs...)
	for _, y := range []float64{100, 120, 150, 170} {
		p.Rules = append(p.Rules, Box{50, y, 300, y + 1})
	}
	for _, x := range []float64{50, 150, 300} {
		p.Rules = append(p.Rules, Box{x, 100, x + 1, 171})
	}
	md, _ := Markdown([]PageLayout{p}, MarkdownOptions{})
	want := "| Key | Value |\n| --- | --- |\n| a\\|b | one two |\n| c | three |\n"
	if md != want {
		t.Errorf("got\n%s\nwant\n%s", md, want)
	}
}

func TestMarkdownChartNoTable(t *testing.T) {
	// A chart's frame: tick labels round a wide blank plot.
	specs := []mdLineSpec{cell("100", 40, 100), cell("50", 40, 200), cell("0", 40, 300),
		cell("0", 60, 320), cell("10", 160, 320), cell("20", 260, 320)}
	p := mdPage(1, specs...)
	p.Rules = []Box{{55, 95, 300, 96}, {55, 315, 300, 316}, {55, 95, 56, 316}, {300, 95, 301, 316}, {170, 95, 171, 316}}
	md, _ := Markdown([]PageLayout{p}, MarkdownOptions{})
	if strings.Contains(md, "|") {
		t.Errorf("a chart read as a table:\n%s", md)
	}
}

func TestFindRules(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 600, 400))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	ink := func(x0, y0, x1, y1 int) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetGray(x, y, color.Gray{0})
			}
		}
	}
	ink(50, 100, 550, 102) // rules across
	ink(50, 300, 550, 302)
	ink(50, 100, 52, 302) // rules down
	ink(300, 100, 302, 302)
	ink(100, 150, 400, 190) // a dark block: no rule
	rules := FindRules(img)
	across, down := 0, 0
	for _, r := range rules {
		if r.X1-r.X0 > r.Y1-r.Y0 {
			across++
		} else {
			down++
		}
	}
	if across != 2 || down != 2 {
		t.Errorf("%d rules across, %d down: %+v", across, down, rules)
	}
	// A line read across a rule down is cut there.
	l := Line{Text: "ab cd", Chars: []Char{{Text: "a", X0: 260, X1: 270}, {Text: "b", X0: 270, X1: 280}, {Text: " ", X0: 280, X1: 310},
		{Text: "c", X0: 310, X1: 320}, {Text: "d", X0: 320, X1: 330}}}
	pieces := cutAtRules(Box{255, 200, 335, 220}, l, rules)
	if len(pieces) != 2 || pieces[0].Text != "ab" || pieces[1].Text != "cd" {
		t.Errorf("pieces %+v", pieces)
	}
}

func TestLayerTableEdge(t *testing.T) {
	// A table row in the left column, the right column's line next to it,
	// 1 em apart, drawn as one line: cut where the table's rules end.
	gs := append(word("cell", 50, 100), word("text", 160, 100)...)
	rules := []pdf.Rule{{X0: 40, Y0: 80, X1: 150, Y1: 81}, {X0: 40, Y0: 120, X1: 150, Y1: 121}}
	var lines []*layerLine
	for _, g := range gs {
		x0, y0, x1, y1 := g.X0, g.Y0, g.X1, g.Y1
		lg := layerGlyph{text: g.Text, u0: x0, v0: y0, u1: x1, v1: y1, size: 10}
		if len(lines) == 0 {
			lines = append(lines, &layerLine{u0: x0, v0: y0, u1: x1, v1: y1, size: 10, glyphs: []layerGlyph{lg}})
			continue
		}
		lines[0].add(lg)
	}
	out := splitAtFrames(lines, rules)
	if len(out) != 2 {
		t.Fatalf("%d pieces, want 2", len(out))
	}
}
