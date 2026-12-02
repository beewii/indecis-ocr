package ocr

import (
	"image"
	"sort"
	"strings"
	"unicode"
)

// What a page image says of its layout beyond its lines: the weight of
// lines read on it, and its figures (pictures, drawings, charts).
const (
	boldStem        = 1.35  // a line's stems this many times as thick as the page's, at least: bold
	boldWord        = 1.3   // a word's stems this many times as thick as its line's other words: bold
	figureBlocks    = 400   // blocks across the page's longer side, to find figures
	figureDilate    = 2     // blocks of blank bridged within a figure
	minFigureFrac   = 0.01  // the least area of a figure, × the page's
	minFigureSide   = 0.05  // its least width, × the page's (its height: 0.6 times that)
	minFigureFill   = 0.08  // the least share of its blocks holding ink
	minFigureOwn    = 0.2   // the least share of its ink under no line of text nor rule
	maxFigureProse  = 3     // the most lines of three words or more within it (labels are shorter)
	maxFigureFrac   = 0.9   // the most area of a figure, × the page's
	maxFigureAspect = 8     // the most a figure is longer than wide, or wider than high
	figureMargin    = 0.004 // the margin cropped round a figure, × the page's longer side
)

// MarkBold sets Bold on the lines of p read on its image (no style) whose
// strokes are thicker than the page's other lines (stem), boldStem times
// the page's median at least;
// in the other lines, on the words of three letters or more that are.
// page is the image the boxes are measured on.
func MarkBold(p *PageLayout, page *image.Gray) {
	stems := make([]float64, len(p.Lines))
	var all []float64
	for i, l := range p.Lines {
		if l.Style != nil || len([]rune(l.Text)) < 4 {
			continue
		}
		if s := stem(page, l.Box); s > 0 {
			stems[i] = s
			all = append(all, s)
		}
	}
	if len(all) < 3 {
		return
	}
	sort.Float64s(all)
	med := all[len(all)/2]
	for i := range p.Lines {
		l := &p.Lines[i]
		if stems[i] >= boldStem*med {
			l.Bold = true
			continue
		}
		// Words in bold within a line, each weighed on its own: most of
		// them thick, the line is in bold; else a word stands out when it
		// is thicker still (a single measure is noisy).
		ratio := make([]float64, len(l.Words))
		long, thick := 0, 0
		for k, w := range l.Words {
			if len([]rune(w.Text)) < 3 {
				continue
			}
			ratio[k] = stemOf(page, Box{w.X0, l.Box.Y0, w.X1, l.Box.Y1}, 1) / med
			long++
			if ratio[k] >= boldStem {
				thick++
			}
		}
		if long >= 2 && 10*thick >= 6*long {
			l.Bold = true
			continue
		}
		// A word in bold stands out from the other words of its line.
		var rs []float64
		for _, r := range ratio {
			if r > 0 {
				rs = append(rs, r)
			}
		}
		if len(rs) < 4 {
			continue
		}
		sort.Float64s(rs)
		local := rs[len(rs)/2]
		for k := range l.Words {
			l.Words[k].Bold = ratio[k] >= boldWord*local && ratio[k] >= boldStem
		}
	}
}

// stem is how thick the strokes of the letters in box are, over its
// height. The ink is what is darker than halfway between the box's paper
// and its darkest.
func stem(page *image.Gray, b Box) float64 { return stemOf(page, b, 2) }

// stemOf is stem for a box at least wide line heights wide.
func stemOf(page *image.Gray, b Box, wide int) float64 {
	r := image.Rect(int(b.X0), int(b.Y0), int(b.X1), int(b.Y1)).Intersect(page.Rect)
	h := r.Dy()
	if h < 6 || r.Dx() < wide*h {
		return 0
	}
	var hist [256]int
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := page.Pix[(y-page.Rect.Min.Y)*page.Stride:]
		for x := r.Min.X; x < r.Max.X; x++ {
			hist[row[x-page.Rect.Min.X]]++
		}
	}
	n := r.Dx() * h
	pct := func(q float64) int {
		c := 0
		for v, k := range hist {
			c += k
			if float64(c) >= q*float64(n) {
				return v
			}
		}
		return 255
	}
	dark, paper := pct(0.03), pct(0.7)
	if paper-dark < 40 {
		return 0
	}
	cut := uint8((dark + paper) / 2)
	// The strokes' width: twice the ink's area over its outline (a stroke
	// w wide and l long has an area of wl and an outline of 2l), whatever
	// the letters' shapes.
	ink := func(x, y int) bool {
		return image.Pt(x, y).In(r) && page.Pix[(y-page.Rect.Min.Y)*page.Stride+x-page.Rect.Min.X] < cut
	}
	area, edge := 0, 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if !ink(x, y) {
				continue
			}
			area++
			if !ink(x-1, y) || !ink(x+1, y) || !ink(x, y-1) || !ink(x, y+1) {
				edge++
			}
		}
	}
	if edge < 20 {
		return 0
	}
	return 2 * float64(area) / float64(edge) / float64(h)
}

// FindFigures finds the figures of a page image: the regions of ink that
// no line of running text (boxes, lines) covers, nor a figure already
// found (known), with ink of their own beyond their labels and rules:
// photographs, drawings, charts drawn with vectors, maps. Each is
// cropped from the page, in gray, as PNG. A region that holds lines of
// running text (a photographed page, a receipt on a table) is none.
func FindFigures(page *image.Gray, boxes []Box, lines []Line, rules []Box, known []Figure) []Figure {
	if o := page.Rect.Min; o != (image.Point{}) {
		// A sub-image: found from its corner, the boxes moved there and back.
		dx, dy := float64(o.X), float64(o.Y)
		move := func(bs []Box, dx, dy float64) []Box {
			out := make([]Box, len(bs))
			for i, b := range bs {
				out[i] = Box{b.X0 + dx, b.Y0 + dy, b.X1 + dx, b.Y1 + dy}
			}
			return out
		}
		kn := make([]Figure, len(known))
		for i, f := range known {
			kn[i] = f
			kn[i].Box = move([]Box{f.Box}, -dx, -dy)[0]
		}
		zero := &image.Gray{Pix: page.Pix, Stride: page.Stride, Rect: image.Rect(0, 0, page.Rect.Dx(), page.Rect.Dy())}
		out := FindFigures(zero, move(boxes, -dx, -dy), lines, move(rules, -dx, -dy), kn)
		for i := range out {
			out[i].Box = move([]Box{out[i].Box}, dx, dy)[0]
		}
		return out
	}
	W, H := page.Rect.Dx(), page.Rect.Dy()
	bs := max(4, max(W, H)/figureBlocks)
	bw, bh := (W+bs-1)/bs, (H+bs-1)/bs
	// Ink: darker than the paper by a margin, so that the light grays of a
	// chart or a photograph count, and not a yellowed paper.
	var hist [256]int
	for y := 0; y < H; y++ {
		for _, v := range page.Pix[y*page.Stride : y*page.Stride+W] {
			hist[v]++
		}
	}
	paper, c := 255, 0
	for v, k := range hist {
		c += k
		if c >= W*H*7/10 {
			paper = v
			break
		}
	}
	cut := uint8(max(100, min(220, paper-50)))
	// A dark pixel with a dark neighbour, right or below: a stroke's, not
	// a speck of a scanner's noise.
	dark := func(x, y int) bool {
		row := page.Pix[y*page.Stride:]
		return row[x] < cut && (x+1 < W && row[x+1] < cut || y+1 < H && page.Pix[(y+1)*page.Stride+x] < cut)
	}
	ink := make([]bool, bw*bh)
	for by := 0; by < bh; by++ {
		for bx := 0; bx < bw; bx++ {
			n := 0
			for y := by * bs; y < min(H, (by+1)*bs); y++ {
				for x := bx * bs; x < min(W, (bx+1)*bs); x++ {
					if dark(x, y) {
						n++
					}
				}
			}
			ink[by*bw+bx] = n >= 2
		}
	}
	// Lines of running text and known figures are blanked: the ink left
	// grows regions, a figure with its labels (short lines) and axes
	// (rules). Ink under no line nor rule is the figure's own: it must be
	// a good share of a region, else the region is a table or a list.
	mask := func(bs0 []Box, pad int) []bool {
		m := make([]bool, len(ink))
		for _, b := range bs0 {
			x0, y0 := max(0, int(b.X0)/bs-pad), max(0, int(b.Y0)/bs-pad)
			x1, y1 := min(bw-1, int(b.X1)/bs+pad), min(bh-1, int(b.Y1)/bs+pad)
			for y := y0; y <= y1; y++ {
				for x := x0; x <= x1; x++ {
					m[y*bw+x] = true
				}
			}
		}
		return m
	}
	var prose, kb []Box
	for i, b := range boxes {
		if longWords(lines[i].Text) >= 4 {
			prose = append(prose, b)
		}
	}
	for _, f := range known {
		kb = append(kb, f.Box)
	}
	proseM, textM, ruleM, knownM := mask(prose, 0), mask(boxes, 0), mask(rules, 1), mask(kb, 1)
	own := make([]bool, len(ink))
	for i := range ink {
		own[i] = ink[i] && !textM[i] && !ruleM[i] && !knownM[i]
		ink[i] = ink[i] && !proseM[i] && !knownM[i]
	}
	// Ink blocks bridged over small blanks, in connected regions.
	grown := make([]bool, len(ink))
	for y := 0; y < bh; y++ {
		for x := 0; x < bw; x++ {
			if !ink[y*bw+x] {
				continue
			}
			for dy := -figureDilate; dy <= figureDilate; dy++ {
				for dx := -figureDilate; dx <= figureDilate; dx++ {
					if xx, yy := x+dx, y+dy; xx >= 0 && yy >= 0 && xx < bw && yy < bh {
						grown[yy*bw+xx] = true
					}
				}
			}
		}
	}
	label := make([]int, len(ink))
	var out []Figure
	region := 0
	for start := range grown {
		if !grown[start] || label[start] != 0 {
			continue
		}
		region++
		stack := []int{start}
		label[start] = region
		x0, y0, x1, y1, filled, mine := bw, bh, -1, -1, 0, 0
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := i%bw, i/bw
			if ink[i] {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				filled++
			}
			if own[i] {
				mine++
			}
			for _, j := range []int{i - 1, i + 1, i - bw, i + bw} {
				if j < 0 || j >= len(grown) || (j == i-1 && x == 0) || (j == i+1 && x == bw-1) {
					continue
				}
				if grown[j] && label[j] == 0 {
					label[j] = region
					stack = append(stack, j)
				}
			}
		}
		if x1 < 0 {
			continue
		}
		b := Box{float64(x0 * bs), float64(y0 * bs), float64(min(W, (x1+1)*bs)), float64(min(H, (y1+1)*bs))}
		w, h := b.X1-b.X0, b.Y1-b.Y0
		blocks := (x1 - x0 + 1) * (y1 - y0 + 1)
		if w*h < minFigureFrac*float64(W*H) || w < minFigureSide*float64(W) || h < 0.6*minFigureSide*float64(H) ||
			float64(filled) < minFigureFill*float64(blocks) || w*h > maxFigureFrac*float64(W*H) ||
			float64(mine) < minFigureOwn*float64(filled) {
			continue
		}
		// A band along the page (a scan's shadow, a binding) is none.
		if max(w/h, h/w) > maxFigureAspect {
			continue
		}
		b = withLabels(b, boxes, lines)
		prose := 0
		for i, l := range boxes {
			if covered(l, []Box{b}) > 0.5 && longWords(lines[i].Text) >= 3 {
				prose++
			}
		}
		if prose > maxFigureProse {
			continue
		}
		m := figureMargin * float64(max(W, H))
		b = Box{max(0, b.X0-m), max(0, b.Y0-m), min(float64(W), b.X1+m), min(float64(H), b.Y1+m)}
		data, err := cropPNG(page, b)
		if err != nil {
			continue
		}
		out = append(out, Figure{Box: b, Ext: "png", Data: data})
	}
	return mergeFigures(page, out)
}

// longWords counts the words of three letters or more of a line: running text
// has some, a chart's labels (b c d e, 0 10 20) few.
func longWords(s string) int {
	n := 0
	for _, w := range strings.Fields(s) {
		letters := 0
		for _, r := range w {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		if letters >= 3 {
			n++
		}
	}
	return n
}

// mergeFigures joins figures that overlap (a region found within
// another, grown over the same labels) into one, cropped again.
func mergeFigures(page *image.Gray, figs []Figure) []Figure {
	for merged := true; merged; {
		merged = false
		for i := 0; i < len(figs) && !merged; i++ {
			for j := i + 1; j < len(figs); j++ {
				a, b := figs[i].Box, figs[j].Box
				if min(a.X1, b.X1) <= max(a.X0, b.X0) || min(a.Y1, b.Y1) <= max(a.Y0, b.Y0) {
					continue
				}
				u := Box{min(a.X0, b.X0), min(a.Y0, b.Y0), max(a.X1, b.X1), max(a.Y1, b.Y1)}
				data, err := cropPNG(page, u)
				if err != nil {
					continue
				}
				figs[i] = Figure{Box: u, Ext: "png", Data: data}
				figs = append(figs[:j], figs[j+1:]...)
				merged = true
				break
			}
		}
	}
	return figs
}

// withLabels grows a figure's box over the short lines next to it, a line
// height away at most: its labels, ticks and title. Only those next to the
// box as found: a label's neighbours are not the figure's.
func withLabels(b Box, boxes []Box, lines []Line) Box {
	g := b
	for i, l := range boxes {
		h := l.Y1 - l.Y0
		if longWords(lines[i].Text) >= 4 || l.X1 < b.X0-h || l.X0 > b.X1+h || l.Y1 < b.Y0-h || l.Y0 > b.Y1+h {
			continue
		}
		g = Box{min(g.X0, l.X0), min(g.Y0, l.Y0), max(g.X1, l.X1), max(g.Y1, l.Y1)}
	}
	return g
}
