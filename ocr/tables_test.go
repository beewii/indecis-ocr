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
	pieces := cutLine(Box{255, 200, 335, 220}, l, ruleCuts(Box{255, 200, 335, 220}, rules))
	if len(pieces) != 2 || pieces[0].Text != "ab" || pieces[1].Text != "cd" || len(pieces[1].Words) != 1 || pieces[1].Words[0].Text != "cd" {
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

func TestMarkdownLooseTable(t *testing.T) {
	// Rows of cells with no rules, a caption over them.
	specs := []mdLineSpec{cell("Names and sizes of things", 50, 80)}
	for i, row := range [][]string{{"Name", "Size", "Colour"}, {"alpha", "12", "red"}, {"beta", "7", "green"}, {"gamma", "130", "blue"}} {
		for k, c := range row {
			specs = append(specs, cell(c, 50+100*float64(k), 110+14*float64(i)))
		}
	}
	md, _ := Markdown([]PageLayout{mdPage(1, specs...)}, MarkdownOptions{})
	want := "Names and sizes of things\n\n| Name | Size | Colour |\n| --- | --- | --- |\n| alpha | 12 | red |\n| beta | 7 | green |\n| gamma | 130 | blue |\n"
	if md != want {
		t.Errorf("got\n%s\nwant\n%s", md, want)
	}
	// Two columns of running text side by side are no table.
	var prose []mdLineSpec
	for i := range 6 {
		y := 110 + 14*float64(i)
		prose = append(prose, cell("a line of running text in the left column", 50, y), cell("and another one in the right column here", 300, y))
	}
	if md, _ := Markdown([]PageLayout{mdPage(1, prose...)}, MarkdownOptions{}); strings.Contains(md, "|") {
		t.Errorf("columns of text read as a table:\n%s", md)
	}
	// Nor is a list whose bullets are set apart from their text.
	var list []mdLineSpec
	for i, item := range []string{"first", "second", "third", "fourth"} {
		y := 110 + 14*float64(i)
		list = append(list, cell("•", 50, y), cell(item, 70, y))
	}
	if md, _ := Markdown([]PageLayout{mdPage(1, list...)}, MarkdownOptions{}); strings.Contains(md, "|") || !strings.Contains(md, "- first") {
		t.Errorf("a list read as a table:\n%s", md)
	}
}

func TestLayoutColumnCuts(t *testing.T) {
	// Three lines read on an image, each with a wide blank at x 100..140:
	// cut there. A fourth line, of words a space apart, is not.
	line := func(y float64, left, right string) (Box, Line) {
		var cs []Char
		x := 20.0
		for _, r := range left {
			cs = append(cs, Char{Text: string(r), X0: x, X1: x + 8})
			x += 8
		}
		x = 140
		for _, r := range right {
			cs = append(cs, Char{Text: string(r), X0: x, X1: x + 8})
			x += 8
		}
		return Box{20, y, x, y + 20}, Line{Text: left + " " + right, Chars: cs}
	}
	var boxes []Box
	var lines []Line
	for i, row := range [][2]string{{"alpha", "12"}, {"beta", "7"}, {"gamma", "130"}} {
		b, l := line(100+30*float64(i), row[0], row[1])
		boxes, lines = append(boxes, b), append(lines, l)
	}
	p := Layout(0, 400, 400, boxes, lines, nil, nil)
	if len(p.Lines) != 6 || p.Lines[0].Text != "alpha" || p.Lines[1].Text != "12" || len(p.Lines[0].Words) != 1 {
		t.Errorf("lines %+v", p.Lines)
	}
}

func TestMarkdownGridHeaderAbove(t *testing.T) {
	// A grid whose first line sits over its top rule: no panic, a table.
	specs := []mdLineSpec{cell("Key", 55, 92), cell("Value", 155, 92), cell("a", 55, 125), cell("one", 155, 125), cell("b", 55, 155), cell("two", 155, 155)}
	p := mdPage(1, specs...)
	for _, y := range []float64{100, 120, 150, 170} {
		p.Rules = append(p.Rules, Box{50, y, 300, y + 1})
	}
	for _, x := range []float64{50, 150, 300} {
		p.Rules = append(p.Rules, Box{x, 85, x + 1, 171})
	}
	md, _ := Markdown([]PageLayout{p}, MarkdownOptions{})
	if !strings.Contains(md, "| a | one |") {
		t.Errorf("got\n%s", md)
	}
}

func TestMarkdownGridGroupedNumbers(t *testing.T) {
	// A price list drawn as a grid: codes in groups of three digits, a
	// table, not a chart's ticks. Its last rows sit at the bottom of each
	// page, their numbers running on from page to page: cells, not feet.
	var pages []PageLayout
	codes := [][]string{{"4 800 010", "3 759 532", "0 659 431"}, {"2 704 201", "2 580 002", "0 607 580"}}
	for n, page := range codes {
		var specs []mdLineSpec
		for i, code := range page {
			y := 705 + 25*float64(i)
			specs = append(specs, cell("Item "+string(rune('A'+3*n+i)), 55, y), cell(code, 155, y), cell("149,31", 255, y), cell("143,34", 335, y))
		}
		p := mdPage(n+1, specs...)
		for i := range 4 {
			y := 700 + 25*float64(i)
			p.Rules = append(p.Rules, Box{50, y, 400, y + 1})
		}
		for _, x := range []float64{50, 150, 250, 330, 400} {
			p.Rules = append(p.Rules, Box{x, 700, x + 1, 776})
		}
		pages = append(pages, p)
	}
	md, _ := Markdown(pages, MarkdownOptions{})
	for _, want := range []string{"| Item A | 4 800 010 | 149,31 | 143,34 |", "| Item F | 0 607 580 | 149,31 | 143,34 |"} {
		if !strings.Contains(md, want) {
			t.Errorf("no row %q in\n%s", want, md)
		}
	}
}

func TestStackedTicks(t *testing.T) {
	lines := []mdLine{{text: "4 800 010"}, {text: "0 200 400"}, {text: "1 250 000"}, {text: "10"}, {text: "20"}, {text: "30"}}
	rows := [][][]int{{{0}, {1}, {2}, {3, 4, 5}}}
	if n := stackedTicks(lines, rows); n != 2 {
		t.Errorf("stackedTicks = %d, want 2 (an axis on one line, ticks stacked)", n)
	}
}
