package ocr

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

// paper is a white page, with ink drawn by fill.
func paper(w, h int) (*image.Gray, func(x0, y0, x1, y1 int, v uint8)) {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	return img, func(x0, y0, x1, y1 int, v uint8) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetGray(x, y, color.Gray{v})
			}
		}
	}
}

// textLine draws a line of letters h high with stems of the given width.
func textLine(fill func(x0, y0, x1, y1 int, v uint8), x, y, h, n, stem int) Box {
	for k := range n {
		lx := x + k*h*6/10
		fill(lx, y, lx+stem, y+h, 0)
		fill(lx, y+h/2, lx+h/3, y+h/2+2, 0)
	}
	return Box{float64(x), float64(y), float64(x + n*h*6/10), float64(y + h)}
}

func TestMarkBold(t *testing.T) {
	img, fill := paper(800, 400)
	p := PageLayout{Width: 800, Height: 400}
	for i, s := range []int{3, 3, 3, 6} {
		b := textLine(fill, 20, 20+40*i, 24, 30, s)
		p.Lines = append(p.Lines, LayoutLine{Box: b, Text: "une ligne de texte"})
	}
	MarkBold(&p, img)
	for i, l := range p.Lines {
		if l.Bold != (i == 3) {
			t.Errorf("line %d bold %v", i, l.Bold)
		}
	}
}

func TestFindFigures(t *testing.T) {
	img, fill := paper(1000, 1400)
	var boxes []Box
	var lines []Line
	add := func(b Box, text string) {
		boxes = append(boxes, b)
		lines = append(lines, Line{Text: text})
	}
	for i := range 6 {
		add(textLine(fill, 100, 100+40*i, 24, 40, 3), "du texte courant sur la page")
	}
	// A chart: a frame, bars, a label under it.
	fill(200, 500, 202, 900, 0)
	fill(200, 898, 700, 900, 0)
	for k := range 5 {
		fill(250+90*k, 900-60*(k+1), 300+90*k, 898, 90)
	}
	add(textLine(fill, 400, 910, 20, 4, 2), "0 10")
	figs := FindFigures(img, boxes, lines, nil, nil)
	if len(figs) != 1 {
		t.Fatalf("%d figures: %+v", len(figs), figs)
	}
	if b := figs[0].Box; b.X0 > 200 || b.Y0 > 560 || b.X1 < 700 || b.Y1 < 930 {
		t.Errorf("figure %+v, want the chart and its label", b)
	}
	// The same page as a sub-image of a larger one: the same figure, in
	// the larger one's coordinates.
	big := image.NewGray(image.Rect(0, 0, 1100, 1500))
	draw.Draw(big, big.Rect, image.White, image.Point{}, draw.Src)
	sub := image.Rect(50, 60, 1050, 1460)
	draw.Draw(big, sub, img, image.Point{}, draw.Src)
	var moved []Box
	for _, b := range boxes {
		moved = append(moved, Box{b.X0 + 50, b.Y0 + 60, b.X1 + 50, b.Y1 + 60})
	}
	subFigs := FindFigures(big.SubImage(sub).(*image.Gray), moved, lines, nil, nil)
	if w := figs[0].Box; len(subFigs) != 1 || subFigs[0].Box != (Box{w.X0 + 50, w.Y0 + 60, w.X1 + 50, w.Y1 + 60}) {
		t.Errorf("in a sub-image: %+v, want %+v moved by (50, 60)", subFigs, w)
	}
	// Running text alone is no figure, nor a photographed page (a dark
	// background round lines of text).
	img2, fill2 := paper(1000, 1400)
	fill2(0, 0, 1000, 1400, 60)
	fill2(150, 150, 850, 1250, 255)
	var b2 []Box
	var l2 []Line
	for i := range 20 {
		b2 = append(b2, textLine(fill2, 200, 200+45*i, 24, 30, 3))
		l2 = append(l2, Line{Text: "Kopi Susu Kolonel 25.000"})
	}
	if figs := FindFigures(img2, b2, l2, nil, nil); len(figs) != 0 {
		t.Errorf("a photographed page: %d figures", len(figs))
	}
}

func TestMarkBoldWord(t *testing.T) {
	// A line of words, one of them in bold.
	img, fill := paper(1000, 200)
	var words []Word
	x := 20
	for k := range 6 {
		stem := 3
		if k == 2 {
			stem = 6
		}
		b := textLine(fill, x, 50, 24, 5, stem)
		words = append(words, Word{Text: "abcde", X0: b.X0, X1: b.X1})
		x = int(b.X1) + 20
	}
	p := PageLayout{Lines: []LayoutLine{{Box: Box{20, 50, float64(x), 74}, Text: "abcde abcde abcde abcde abcde abcde", Words: words}}}
	for i := range 3 { // the page's other lines, regular
		b := textLine(fill, 20, 100+30*i, 24, 30, 3)
		p.Lines = append(p.Lines, LayoutLine{Box: b, Text: "une ligne de texte"})
	}
	MarkBold(&p, img)
	if p.Lines[0].Bold {
		t.Fatal("the whole line in bold")
	}
	for k, w := range p.Lines[0].Words {
		if w.Bold != (k == 2) {
			t.Errorf("word %d bold %v", k, w.Bold)
		}
	}
}
