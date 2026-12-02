package ocr

import (
	"fmt"
	"image"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/beewii/indecis-ocr/internal/pdf"
)

// A PDF is an open PDF file, whose pages' text layers can be read instead
// of recognized: a born-digital page holds its text, with no reading
// errors. The pages themselves are not rendered: reading a page without a
// sound text layer (a scan) takes an image of it. A PDF keeps what it
// measures on its pages: it is not safe for concurrent use.
type PDF struct {
	pages   []*pdf.Page
	gutters map[[2]int][][2]float64 // by page and way, its text layer's (pageGutters)
	words   map[int]float64         // by page, its blank between words (pageWord)
	// Math writes the formulas of the text layers as LaTeX between
	// dollars ($\frac{1}{2}$), where they are set with math fonts.
	Math bool
	// ColumnGap is the narrowest blank, in spaces between words, that cuts
	// a line of a text layer into a table's cells (0: DefaultColumnGap).
	ColumnGap float64
}

// OpenPDF reads the structure of a PDF file.
func OpenPDF(data []byte) (*PDF, error) {
	f, err := pdf.Open(data)
	if err != nil {
		return nil, err
	}
	return &PDF{pages: f.Pages()}, nil
}

// NumPages is the number of pages of the file.
func (p *PDF) NumPages() int { return len(p.pages) }

// The checks that decide whether a text layer is the page's text, as Indra
// OCR's: an OCR layer over a scan is drawn invisibly, a broken font map
// gives characters with no text, text with no ink under it is hidden or
// misplaced.
const (
	maxInvisible = 0.05  // share of invisible characters
	maxBadChars  = 0.005 // share of characters with no text
	maxUnmapped  = 0.05  // share of named glyphs that are no known character
	maxNoInk     = 0.03  // share of lines with no ink under them
	inkLevel     = 160   // grey level below which a pixel is ink
)

// A TextLayer is the text of a page as its PDF draws it, in lines.
type TextLayer struct {
	Width, Height float64 // the page as shown, in points
	Turns         int     // quarter turns (clockwise) of the page that set most of its text upright
	Boxes         []Box   // the lines, in points on the page turned upright
	Lines         []Line
	Pictures      []Picture // the images it draws (see Figures)
	Rules         []Box     // the rules it draws (thin rectangles, straight strokes), in points on the page turned upright
	Chars         int       // characters drawn, spaces excluded
	Trusted       bool      // the layer passed the checks: it is the page's text
	Reason        string    // why it did not
	// OCRLayer: the text is drawn invisibly over a scan, by the OCR that
	// made the file. Its lines are there, not trusted: TrustOCR uses them.
	OCRLayer bool
	bad      string // the layer's font map is broken

	gutters      [][2]float64 // where level lines were cut at a gutter (splitGutters)
	wantsGutters bool         // a gap could have been cut at the page before's gutters
	wordEm       float64      // the blank between its words, in ems (wordEms)
	wordSure     bool         // measured on enough of them
}

// TrustOCR uses an OCR layer as the page's text when it passes the other
// checks: an OCR engine's reading of the scan, which may be better or
// worse than indecis's own.
func (t *TextLayer) TrustOCR() {
	if t.OCRLayer && t.bad == "" && len(t.Lines) > 0 {
		t.Trusted, t.Reason = true, ""
	}
}

// layerLines lays out the glyphs of page i in lines. Gaps of level lines
// that too few lines show to be gutters are cut at the gutters of the page
// before or after, if set the same way: a table's first or last rows, on
// the foot or the top of a page.
func (p *PDF) layerLines(i int, glyphs []pdf.Glyph, rules []pdf.Rule) *TextLayer {
	w, h := p.pages[i].Size()
	t := p.measured(i, glyphs, rules, nil)
	if t.wantsGutters && t.Turns == 0 {
		var known [][2]float64
		if i > 0 {
			known = append(known, p.pageGutters(i-1, -1, gutterPages)...)
		}
		if i+1 < len(p.pages) {
			known = append(known, p.pageGutters(i+1, 1, gutterPages)...)
		}
		if len(known) > 0 {
			t = layerLines(glyphs, rules, w, h, p.Math, p.ColumnGap, t.wordEm, known)
		}
	}
	return t
}

// measured lays out the glyphs of page i in lines, its blank between words
// taken from a page near when too few are measured on it (nearWord).
func (p *PDF) measured(i int, glyphs []pdf.Glyph, rules []pdf.Rule, known [][2]float64) *TextLayer {
	w, h := p.pages[i].Size()
	t := layerLines(glyphs, rules, w, h, p.Math, p.ColumnGap, 0, known)
	if !t.wordSure {
		if word := p.nearWord(i); word > 0 {
			t = layerLines(glyphs, rules, w, h, p.Math, p.ColumnGap, word, known)
		}
	}
	return t
}

// gutterPages is the most pages a table's gutters are taken over.
const gutterPages = 8

// pageGutters are the gutters of page i's text layer (splitGutters,
// rowGutters), from x to x, nil for a page set sideways; those it takes
// from the pages before it (dir -1) or after it (dir 1) with them, page by
// page, depth pages at most: a table over pages, its rows few on each.
func (p *PDF) pageGutters(i, dir, depth int) [][2]float64 {
	key := [2]int{i, dir}
	if g, ok := p.gutters[key]; ok {
		return g
	}
	pg := p.pages[i]
	w, h := pg.Size()
	glyphs, rules := pg.Text()
	t := p.measured(i, glyphs, rules, nil)
	if t.wantsGutters && t.Turns == 0 {
		if n := i + dir; n >= 0 && n < len(p.pages) && depth > 1 {
			if known := p.pageGutters(n, dir, depth-1); len(known) > 0 {
				t = layerLines(glyphs, rules, w, h, p.Math, p.ColumnGap, t.wordEm, known)
			}
		}
	}
	var g [][2]float64
	if t.Turns == 0 {
		g = append(t.gutters, rowGutters(t.Boxes)...)
	}
	if p.gutters == nil {
		p.gutters = map[[2]int][][2]float64{}
	}
	p.gutters[key] = g
	return g
}

// rowGutters are the gutters between the lines of a page side by side
// (boxes): the blank that three rows or more leave between two of their
// lines, half a line high wide at least.
func rowGutters(boxes []Box) [][2]float64 {
	var gaps [][2]float64
	for i, a := range boxes {
		h := a.Y1 - a.Y0
		next := math.Inf(1) // the nearest line on its right, on its row
		for j, b := range boxes {
			if j != i && b.X0 >= a.X1 && min(a.Y1, b.Y1)-max(a.Y0, b.Y0) > 0.5*h {
				next = min(next, b.X0)
			}
		}
		if !math.IsInf(next, 1) && next-a.X1 >= 0.5*h {
			gaps = append(gaps, [2]float64{a.X1, next})
		}
	}
	// Blanks that overlap, together: their common part.
	sort.Slice(gaps, func(i, j int) bool { return gaps[i][0] < gaps[j][0] })
	var out [][2]float64
	for i := 0; i < len(gaps); {
		lo, hi := gaps[i][0], gaps[i][1]
		j := i + 1
		for ; j < len(gaps) && gaps[j][0] < hi; j++ {
			lo, hi = max(lo, gaps[j][0]), min(hi, gaps[j][1])
		}
		if j-i >= 3 && hi > lo {
			out = append(out, [2]float64{lo, hi})
		}
		i = j
	}
	return out
}

// TextLayer reads the text layer of page i (from 0) and checks it.
func (p *PDF) TextLayer(i int) (*TextLayer, error) {
	if i < 0 || i >= len(p.pages) {
		return nil, fmt.Errorf("pdf: no page %d", i+1)
	}
	pg := p.pages[i]
	w, h := pg.Size()
	glyphs, rules, images := pg.Content()
	t := p.layerLines(i, glyphs, rules)
	for _, r := range rules {
		x0, y0, x1, y1 := turnBox(r.X0, r.Y0, r.X1, r.Y1, w, h, t.Turns)
		t.Rules = append(t.Rules, Box{x0, y0, x1, y1})
	}
	for _, im := range images {
		x0, y0, x1, y1 := turnBox(im.X0, im.Y0, im.X1, im.Y1, w, h, t.Turns)
		t.Pictures = append(t.Pictures, Picture{Box: Box{x0, y0, x1, y1}, Key: im.Key, img: im})
	}
	return t, nil
}

// layerGlyph is a glyph in the frame of its line: u along the baseline, v
// across it, downwards.
type layerGlyph struct {
	text           string
	u0, v0, u1, v1 float64
	size           float64
	space          bool
	style          spanStyle
	neutral        bool // a math font's: its style is the text's around it
}

type layerLine struct {
	angle  int // the baseline's direction on the page, in degrees
	glyphs []layerGlyph
	u0, v0 float64
	u1, v1 float64
	size   float64
}

// known are the gutters of the page before, where a line's gaps may be cut
// (splitGutters).
func layerLines(glyphs []pdf.Glyph, rules []pdf.Rule, w, h float64, formulas bool, columnGap, wordEm float64, known [][2]float64) *TextLayer {
	t := &TextLayer{Width: w, Height: h}
	invisible, bad, unmapped := 0, 0, 0
	quarters := [4]int{}
	for _, g := range glyphs {
		if g.Space {
			continue
		}
		t.Chars++
		if g.Invisible {
			invisible++
		}
		switch {
		case !g.Known || g.Text != "" && badText(g.Text):
			bad++
		case g.Text == "" || privateUse(g.Text):
			unmapped++
		}
		quarters[quarter(g.Dx, g.Dy)]++
	}
	switch {
	case t.Chars == 0:
		t.Reason = "no text layer"
		return t
	case float64(bad) > maxBadChars*float64(t.Chars) || float64(unmapped) > maxUnmapped*float64(t.Chars):
		t.Reason = fmt.Sprintf("broken font map (%d characters with no text, %d unknown glyphs)", bad, unmapped)
		t.bad = t.Reason
	case float64(invisible) > maxInvisible*float64(t.Chars):
		t.Reason = fmt.Sprintf("invisible text %.0f%% (an OCR layer)", 100*float64(invisible)/float64(t.Chars))
		t.OCRLayer = true
	default:
		t.Trusted = true
	}
	// A page set sideways: most of its text runs up or down.
	for q := 1; q < 4; q++ {
		if 2*quarters[q] > t.Chars {
			t.Turns = (4 - q) % 4
		}
	}
	if t.Turns%2 == 1 {
		t.Width, t.Height = h, w
	}
	if formulas && t.Turns == 0 {
		glyphs = mathGlyphs(glyphs, rules)
	}
	var lines []*layerLine
	var cur *layerLine
	for _, g := range glyphs {
		if b, ok := bullets[g.Text]; ok {
			g.Text = b // a symbol font's bullet
		}
		if g.Invisible && !t.OCRLayer || !g.Space && (!g.Known || badText(g.Text) || privateUse(g.Text)) {
			// Glyphs with no text are dropped: a math delimiter's pieces.
			continue
		}
		x0, y0, x1, y1 := turnBox(g.X0, g.Y0, g.X1, g.Y1, w, h, t.Turns)
		dx, dy := turnDir(g.Dx, g.Dy, t.Turns)
		if x1 < 0 || y1 < 0 || x0 > t.Width || y0 > t.Height {
			continue // off the page
		}
		angle := int(math.Round(math.Atan2(dy, dx) * 180 / math.Pi))
		// The glyph box in the frame of its baseline.
		u0, v0, u1, v1 := frameBox(x0, y0, x1, y1, dx, dy)
		lg := layerGlyph{text: g.Text, u0: u0, v0: v0, u1: u1, v1: v1, size: max(g.Size, 0.1), space: g.Space,
			style: spanStyle{g.Bold, g.Italic, g.Mono}, neutral: mathFont(g.Font) || strings.Contains(g.Text, "$")}
		if cur != nil && cur.accepts(lg, angle) {
			cur.add(lg)
			continue
		}
		if g.Space {
			continue // a space starts no line
		}
		cur = &layerLine{angle: angle, u0: u0, v0: v0, u1: u1, v1: v1, size: lg.size}
		cur.glyphs = []layerGlyph{lg}
		lines = append(lines, cur)
	}
	ratio := DefaultColumnGap
	if columnGap > 0 {
		ratio = columnGap
	}
	lines = mergeLines(lines)
	word, sure := wordEms(lines)
	if wordEm > 0 {
		word, sure = wordEm, true
	}
	t.wordEm, t.wordSure = word, sure
	lines, t.gutters, t.wantsGutters = splitGutters(lines, ratio, word, known)
	if t.Turns == 0 {
		lines = splitAtFrames(lines, rules)
	}
	for _, l := range lines {
		l.dropCap()
	}
	for _, l := range lines {
		text, style := l.text()
		if strings.TrimSpace(text) == "" {
			continue
		}
		if formulas {
			text = joinFormulaWords(text)
		}
		style.check(text)
		t.Boxes = append(t.Boxes, l.box())
		t.Lines = append(t.Lines, Line{Text: text, Confidence: 1, Style: style, WordGap: word * l.size})
	}
	if formulas {
		t.Boxes, t.Lines = joinFormulaRows(t.Boxes, t.Lines)
	}
	return t
}

// badText reports text that is no text: empty, a replacement character or
// a control character.
func badText(s string) bool {
	if s == "" {
		return true
	}
	for _, r := range s {
		if r == unicode.ReplacementChar || unicode.IsControl(r) && r != '\t' {
			return true
		}
	}
	return false
}

// privateUse reports text in Unicode's private use area: a symbol font's
// codes (Wingdings, pieces of math delimiters), no characters.
func privateUse(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Co, r) {
			return true
		}
	}
	return false
}

// quarter is the quarter turn of a baseline direction: 0 left to right,
// 1 top to bottom, 2 right to left, 3 bottom to top.
func quarter(dx, dy float64) int {
	a := math.Atan2(dy, dx) / (math.Pi / 2)
	return ((int(math.Round(a)) % 4) + 4) % 4
}

// turnBox maps a box of a w×h page to the page turned clockwise by turns
// quarter turns.
func turnBox(x0, y0, x1, y1, w, h float64, turns int) (float64, float64, float64, float64) {
	switch turns {
	case 1:
		return h - y1, x0, h - y0, x1
	case 2:
		return w - x1, h - y1, w - x0, h - y0
	case 3:
		return y0, w - x1, y1, w - x0
	}
	return x0, y0, x1, y1
}

func turnDir(dx, dy float64, turns int) (float64, float64) {
	for range turns {
		dx, dy = -dy, dx
	}
	return dx, dy
}

// frameBox is the box of the corners of (x0, y0, x1, y1) in the frame of
// the baseline direction (dx, dy).
func frameBox(x0, y0, x1, y1, dx, dy float64) (u0, v0, u1, v1 float64) {
	u0, v0, u1, v1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, c := range [4][2]float64{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}} {
		u := c[0]*dx + c[1]*dy
		v := -c[0]*dy + c[1]*dx
		u0, u1 = min(u0, u), max(u1, u)
		v0, v1 = min(v0, v), max(v1, v)
	}
	return
}

// gapSplit is the widest gap within a line, in ems: wider gaps separate
// columns or table cells, as the detector cuts lines at wide gaps.
const gapSplit = 1.5

// accepts reports whether g goes on the line: same direction, about the
// same baseline, and next along it (a little back for kerning and
// overprinted accents).
func (l *layerLine) accepts(g layerGlyph, angle int) bool {
	if angle != l.angle {
		return false
	}
	h := min(l.v1-l.v0, g.v1-g.v0)
	if g.space {
		return g.u0 >= l.u1-0.5*l.size && g.u0-l.u1 < gapSplit*l.size
	}
	overlap := min(l.v1, g.v1) - max(l.v0, g.v0)
	if overlap < sameLine(l.size, g.size)*h {
		return false
	}
	last := l.glyphs[len(l.glyphs)-1]
	return g.u0 >= last.u0-0.3*l.size && g.u0-l.u1 < gapSplit*max(l.size, g.size)
}

// sameLine is the vertical overlap, × the smaller height, from which
// glyphs of sizes a and b are on one line: less for a sub- or superscript.
func sameLine(a, b float64) float64 {
	if min(a, b) < 0.85*max(a, b) {
		return 0.25
	}
	return 0.5
}

func (l *layerLine) add(g layerGlyph) {
	l.glyphs = append(l.glyphs, g)
	if g.space {
		return
	}
	l.u0, l.u1 = min(l.u0, g.u0), max(l.u1, g.u1)
	// The line keeps the height of its main text: a superscript does not
	// stretch it.
	if g.size >= 0.8*l.size {
		l.v0, l.v1 = min(l.v0, g.v0), max(l.v1, g.v1)
	}
	l.size = max(l.size, g.size)
}

// dropCap gives a line that starts with a drop cap, a letter set over
// several lines, the height and size of its text.
func (l *layerLine) dropCap() {
	ink := l.ink()
	if len(ink) < 6 {
		return
	}
	first := 0
	for i, g := range ink {
		if g.u0 < ink[first].u0 {
			first = i
		}
	}
	var sizes []float64
	for i, g := range ink {
		if i != first {
			sizes = append(sizes, g.size)
		}
	}
	sort.Float64s(sizes)
	med := sizes[len(sizes)/2]
	if ink[first].size < 1.8*med {
		return
	}
	l.v0, l.v1 = math.Inf(1), math.Inf(-1)
	for i, g := range ink {
		if i != first && g.size >= 0.8*med {
			l.v0, l.v1 = min(l.v0, g.v0), max(l.v1, g.v1)
		}
	}
	l.size = med
}

// mergeLines joins the pieces of a line drawn apart (a page that draws
// word by word, or a line's end after a footnote mark) along each baseline.
func mergeLines(lines []*layerLine) []*layerLine {
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].angle != lines[j].angle {
			return lines[i].angle < lines[j].angle
		}
		return lines[i].u0 < lines[j].u0
	})
	var out []*layerLine
	for _, l := range lines {
		merged := false
		for k := len(out) - 1; k >= 0 && k >= len(out)-200; k-- {
			o := out[k]
			if o.angle != l.angle {
				break
			}
			h := min(o.v1-o.v0, l.v1-l.v0)
			overlap := min(o.v1, l.v1) - max(o.v0, l.v0)
			gap := l.u0 - o.u1
			if overlap >= sameLine(o.size, l.size)*h && gap >= -0.3*h && gap < gapSplit*max(o.size, l.size) {
				for _, g := range l.glyphs {
					o.add(g)
				}
				o.u0 = min(o.u0, l.u0)
				merged = true
				break
			}
		}
		if !merged {
			out = append(out, l)
		}
	}
	return out
}

// splitGutters cuts lines across a narrow column gutter: at a gap of at
// least ratio spaces between words (word, the page's, in ems; the line's
// own, if wider: a justified line's), when at least
// gutterLines lines near it are blank there too, or when the gap holds one
// of the known gutters overlaps it (the page before's: the last rows of a
// table, too few to show its gutters, on the next page). It returns the
// gutters it cut at (the blank strips found there), and whether a gap of a
// level line could have been cut at a known gutter.
func splitGutters(lines []*layerLine, ratio, word float64, known [][2]float64) (out []*layerLine, gutters [][2]float64, wanted bool) {
	const gutterLines = 3
	for i, l := range lines {
		ink := l.ink()
		own := medianWordGap(ink, ratio*word)
		start := 0
		var pieces []*layerLine
		for k := 1; k < len(ink); k++ {
			a, b := ink[k-1], ink[k]
			gap := b.u0 - a.u1
			// In the size of the glyphs either side: a drop cap's would
			// hide the gutter of the line it starts.
			if gap < ratio*max(own, word*max(a.size, b.size)) {
				continue
			}
			// A strip of the gap, narrow (a column's gutter may be narrower
			// than the gap of a line), at its middle or nearer either end (a table's column edge, its cells set
			// centred or right in one column and left in the next), blank
			// in the rows near: rows with a line near the strip, or with
			// text either side of it (a table's short cells in wide
			// columns), none across it.
			w := min(gap/8, 0.15*l.size)
			steps := int(math.Ceil(gap / w))
			n := 0
			c := 0.0
			type rowState struct{ near, left, right, across bool }
			for step := 1; step < steps && n < gutterLines; step++ {
				c = a.u1 + gap*float64(step)/float64(steps)
				rows := map[int]*rowState{}
				for j, o := range lines {
					if j == i || o.angle != l.angle || abs(o.v0-l.v0) > 12*l.size || abs(o.v0-l.v0) < 0.5*l.size {
						continue
					}
					k := int(math.Round(o.v0 / (0.5 * l.size)))
					r := rows[k]
					if r == nil {
						r = &rowState{}
						rows[k] = r
					}
					switch {
					case o.inkWithin(c-w, c+w):
						r.across = true
					case o.u1 >= c-2*l.size-gap && o.u0 <= c+2*l.size+gap:
						r.near = true
					}
					r.left = r.left || o.u1 <= c-w
					r.right = r.right || o.u0 >= c+w
				}
				n = 0
				for _, r := range rows {
					if !r.across && (r.near || r.left && r.right) {
						n++
					}
				}
			}
			if n >= gutterLines {
				if l.angle == 0 {
					gutters = append(gutters, [2]float64{c - w, c + w})
				}
			} else if l.angle == 0 {
				wanted = true
				in := false
				for _, k := range known {
					if k[0] < b.u0-0.1*b.size && k[1] > a.u1+0.1*a.size {
						in = true
						gutters = append(gutters, [2]float64{max(k[0], a.u1), min(k[1], b.u0)})
						break
					}
				}
				if !in {
					continue
				}
			} else {
				continue
			}
			pieces = append(pieces, l.piece(ink[start:k]))
			start = k
		}
		if start == 0 {
			out = append(out, l)
			continue
		}
		out = append(out, append(pieces, l.piece(ink[start:]))...)
	}
	return out, gutters, wanted
}

// splitAtFrames cuts lines at a table's edge, a gap in a line where rules
// across, one above it and one below, both end, and where a rule down
// crosses them. A table set in one column
// of two draws its rows close to the other column's lines, nearer than
// the gutters splitGutters finds (its cells' gaps are wide too).
func splitAtFrames(lines []*layerLine, rules []pdf.Rule) []*layerLine {
	var bs []Box
	for _, r := range rules {
		bs = append(bs, Box{r.X0, r.Y0, r.X1, r.Y1})
	}
	var wide, tall []Box
	for _, r := range joinRules(bs, 1) {
		switch {
		case r.X1-r.X0 >= 4*(r.Y1-r.Y0):
			wide = append(wide, r)
		case r.Y1-r.Y0 >= 4*(r.X1-r.X0):
			tall = append(tall, r)
		}
	}
	if len(wide) < 2 && len(tall) == 0 {
		return lines
	}
	var out []*layerLine
	for _, l := range lines {
		if l.angle != 0 {
			out = append(out, l)
			continue
		}
		ink := l.ink()
		start := 0
		var pieces []*layerLine
		for k := 1; k < len(ink); k++ {
			a, b := ink[k-1], ink[k]
			gap := b.u0 - a.u1
			if !(gap >= 0.5*l.size && frameEdge(wide, a.u1, b.u0, l.v0, l.v1, l.size) || gap >= 0.25*l.size && crossed(tall, a.u1, b.u0, l.v0, l.v1, l.size)) {
				continue
			}
			pieces = append(pieces, l.piece(ink[start:k]))
			start = k
		}
		if start == 0 {
			out = append(out, l)
			continue
		}
		out = append(out, append(pieces, l.piece(ink[start:]))...)
	}
	return out
}

// crossed reports a rule down through the gap x0..x1 of a line (v0..v1): a
// table's cells, which its lines must not join.
func crossed(rules []Box, x0, x1, v0, v1, size float64) bool {
	for _, r := range rules {
		x := (r.X0 + r.X1) / 2
		if x >= x0-0.1*size && x <= x1+0.1*size && r.Y0 <= v0+0.3*size && r.Y1 >= v1-0.3*size {
			return true
		}
	}
	return false
}

// frameEdge reports rules across, at least 10 ems long, that end within
// the gap x0..x1: one above the line (v0..v1) and one below, or one just
// above or below it.
func frameEdge(rules []Box, x0, x1, v0, v1, size float64) bool {
	above, below := false, false
	for _, r := range rules {
		if r.X1-r.X0 < 10*size {
			continue
		}
		ends := r.X1 >= x0-0.2*size && r.X1 <= x1+0.2*size || r.X0 >= x0-0.2*size && r.X0 <= x1+0.2*size
		if !ends {
			continue
		}
		above = above || r.Y1 <= v0+0.2*size
		below = below || r.Y0 >= v1-0.2*size
		// A caption just over the table, a note just under it.
		if r.Y0 >= v1-0.2*size && r.Y0 <= v1+2.5*size || r.Y1 <= v0+0.2*size && r.Y1 >= v0-2.5*size {
			return true
		}
	}
	return above && below
}

// ink is the line's glyphs other than spaces, with the spaces that follow
// each kept in its piece by piece.
func (l *layerLine) ink() []layerGlyph {
	var gs []layerGlyph
	for _, g := range l.glyphs {
		if !g.space {
			gs = append(gs, g)
		}
	}
	return gs
}

// medianWordGap is the median gap between the words of a line, the gaps
// of most ems or more (a gutter, a table's columns) left out: a line of
// two cells of a word each has none.
func medianWordGap(ink []layerGlyph, most float64) float64 {
	var gaps []float64
	for k := 1; k < len(ink); k++ {
		size := min(ink[k].size, ink[k-1].size)
		if gap := ink[k].u0 - ink[k-1].u1; gap > spaceGap*size && gap < most*max(ink[k].size, ink[k-1].size) {
			gaps = append(gaps, gap)
		}
	}
	if len(gaps) == 0 {
		return 0
	}
	sort.Float64s(gaps)
	return gaps[len(gaps)/2]
}

func (l *layerLine) inkWithin(a, b float64) bool {
	for _, g := range l.glyphs {
		if !g.space && g.u1 > a && g.u0 < b {
			return true
		}
	}
	return false
}

func (l *layerLine) piece(gs []layerGlyph) *layerLine {
	p := &layerLine{angle: l.angle, u0: gs[0].u0, v0: l.v0, u1: gs[0].u1, v1: l.v1, size: l.size}
	for _, g := range gs {
		p.glyphs = append(p.glyphs, g)
		p.u0, p.u1 = min(p.u0, g.u0), max(p.u1, g.u1)
	}
	return p
}

func (l *layerLine) box() Box {
	// Back from the line's frame to the page.
	a := float64(l.angle) * math.Pi / 180
	dx, dy := math.Cos(a), math.Sin(a)
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, c := range [4][2]float64{{l.u0, l.v0}, {l.u1, l.v0}, {l.u0, l.v1}, {l.u1, l.v1}} {
		x := c[0]*dx - c[1]*dy
		y := c[0]*dy + c[1]*dx
		x0, x1 = min(x0, x), max(x1, x)
		y0, y1 = min(y0, y), max(y1, y)
	}
	return Box{x0, y0, x1, y1}
}

// wordEms is the blank between two words of a page's lines, in ems: across
// the spaces it draws (with its tracking), or, drawing none (TeX), its
// gaps between glyphs as wide as a space, the narrower (a table's cells
// set apart by wider ones may outnumber them); defaultWordEms with too
// few. It reports whether enough were measured: two spaces drawn, or
// minSureGaps gaps.
func wordEms(lines []*layerLine) (float64, bool) {
	var across, gaps []float64
	for _, l := range lines {
		var last *layerGlyph
		space := false
		for k := range l.glyphs {
			g := &l.glyphs[k]
			if g.space {
				space = true
				continue
			}
			if last != nil {
				size := min(g.size, last.size)
				gap := (g.u0 - last.u1) / size
				switch {
				case space:
					across = append(across, gap)
				case gap > spaceGap && gap < gapSplit:
					gaps = append(gaps, gap)
				}
			}
			last, space = g, false
		}
	}
	median := func(v []float64) float64 {
		sort.Float64s(v)
		return v[len(v)/2]
	}
	switch {
	case len(across) >= 2: // a space drawn is a space
		return max(spaceGap, median(across)), true
	case len(gaps) >= minWordGaps:
		sort.Float64s(gaps)
		return gaps[len(gaps)/4], len(gaps) >= minSureGaps
	}
	return defaultWordEms, false
}

// minSureGaps is the fewest gaps between glyphs, no space drawn, that
// measure a page's blank between words: fewer may be a table's columns
// only.
const minSureGaps = 20

// pageWord is the blank between the words of page i's text layer, in ems,
// 0 when too few are measured there (wordEms).
func (p *PDF) pageWord(i int) float64 {
	if w, ok := p.words[i]; ok {
		return w
	}
	pg := p.pages[i]
	w, h := pg.Size()
	glyphs, rules := pg.Text()
	t := layerLines(glyphs, rules, w, h, p.Math, p.ColumnGap, 0, nil)
	word := 0.0
	if t.wordSure {
		word = t.wordEm
	}
	if p.words == nil {
		p.words = map[int]float64{}
	}
	p.words[i] = word
	return word
}

// nearWord is the blank between words of the page nearest page i that
// measures it, gutterPages away at most (a page of a few rows of a table,
// all its gaps between columns, has its document's spaces); 0 with none.
func (p *PDF) nearWord(i int) float64 {
	for d := 1; d <= gutterPages; d++ {
		for _, n := range []int{i - d, i + d} {
			if n >= 0 && n < len(p.pages) {
				if w := p.pageWord(n); w > 0 {
					return w
				}
			}
		}
	}
	return 0
}

// spaceGap is the gap between two glyphs, in ems, from which they are
// separate words: the text layers of TeX and others draw no spaces.
const spaceGap = 0.15

// minTrackGaps is the fewest gaps between letters from which a line's
// letter spacing is measured.
const minTrackGaps = 4

// text is the line's text, and its style: the size of most of its
// characters and its spans of bold, italic and monospaced text.
func (l *layerLine) text() (string, *Style) {
	type token struct {
		text   string
		u1     float64
		size   float64
		g      *layerGlyph
		spaced bool // a space comes before it
	}
	var toks []token
	space := false
	for i := range l.glyphs {
		g := &l.glyphs[i]
		if g.space {
			space = true
			continue
		}
		if n := len(toks); n > 0 && !space {
			if c, ok := accent(toks[n-1].g, g); ok {
				// An accent drawn as a glyph of its own, over its letter.
				p := &toks[n-1]
				p.text, p.u1, p.g = c, max(p.u1, g.u1), g
				continue
			}
		}
		toks = append(toks, token{text: g.text, u1: g.u1, size: g.size, g: g, spaced: space})
		space = false
	}
	// The line's letter spacing: a heading in spaced capitals sets its
	// letters as far apart as words are otherwise; its words are then
	// those further apart than its letters by spaceGap. The median of the
	// gaps where no space is drawn: in text set tight it is about 0.
	var gaps []float64
	for i := 1; i < len(toks); i++ {
		if !toks[i].spaced {
			gaps = append(gaps, toks[i].g.u0-toks[i-1].u1)
		}
	}
	track := 0.0
	if len(gaps) >= minTrackGaps {
		sort.Float64s(gaps)
		track = max(0, gaps[len(gaps)/2])
	}
	var sb strings.Builder
	var spans []Span
	sizes := map[float64]int{}
	for i, t := range toks {
		sep := ""
		if i > 0 {
			p := toks[i-1]
			if t.spaced || t.g.u0-p.u1 > track+spaceGap*min(p.size, t.size) || strings.HasSuffix(p.text, "$") && strings.HasPrefix(t.text, "$") {
				sep = " "
			}
		}
		sb.WriteString(sep + t.text)
		if !t.g.neutral {
			sizes[math.Round(t.size*10)/10] += len(t.text)
		}
		st, n := t.g.style, len(spans)
		if t.g.neutral {
			st = spanStyle{}
		}
		if n > 0 && (spans[n-1].spanStyle == st || t.g.neutral) {
			spans[n-1].Text += sep + t.text
		} else {
			spans = append(spans, Span{Text: sep + t.text, spanStyle: st})
		}
	}
	style := &Style{}
	for s, n := range sizes {
		if n > sizes[style.Size] || n == sizes[style.Size] && s > style.Size {
			style.Size = s
		}
	}
	for i := range spans {
		spans[i].Text = collapseSpaces(textReplacer.Replace(Compose(expandLigatures(spans[i].Text))))
	}
	style.Spans = spans
	return NormalizeText(Compose(expandLigatures(sb.String()))), style
}

var combining = map[string]rune{
	"´": '\u0301', "`": '\u0300', "^": '\u0302', "ˆ": '\u0302', "¨": '\u0308', "˜": '\u0303', "~": '\u0303',
	"¸": '\u0327', "ˇ": '\u030C', "˘": '\u0306', "˙": '\u0307', "˚": '\u030A', "˝": '\u030B', "˛": '\u0328', "¯": '\u0304',
	"\u0301": '\u0301', "\u0300": '\u0300', "\u0302": '\u0302', "\u0308": '\u0308', "\u0303": '\u0303', "\u0327": '\u0327',
	"\u030C": '\u030C', "\u0306": '\u0306', "\u0307": '\u0307', "\u030A": '\u030A', "\u030B": '\u030B', "\u0328": '\u0328', "\u0304": '\u0304',
}

// accent combines a spacing accent with the letter it is drawn over (TeX
// draws "é" as "´" and "e"), in either order.
func accent(a, b *layerGlyph) (string, bool) {
	m, ok := combining[a.text]
	letter := b
	if !ok {
		if m, ok = combining[b.text]; !ok {
			return "", false
		}
		a, letter = b, a
	}
	rs := []rune(letter.text)
	if len(rs) != 1 || !unicode.IsLetter(rs[0]) {
		return "", false
	}
	w := a.u1 - a.u0
	overlap := min(a.u1, letter.u1) - max(a.u0, letter.u0)
	if w <= 0 || overlap < 0.5*w {
		return "", false
	}
	return Compose(letter.text + string(m)), true
}

var ligatures = strings.NewReplacer("ﬀ", "ff", "ﬁ", "fi", "ﬂ", "fl", "ﬃ", "ffi", "ﬄ", "ffl", "ﬅ", "st", "ﬆ", "st")

func expandLigatures(s string) string { return ligatures.Replace(s) }

// Scaled returns the layer's lines with their boxes in the pixels of an
// image of the page turned upright, w×h pixels.
func (t *TextLayer) Scaled(w, h int) ([]Box, []Line) {
	sx, sy := float64(w)/t.Width, float64(h)/t.Height
	boxes := make([]Box, len(t.Boxes))
	for i, b := range t.Boxes {
		boxes[i] = Box{b.X0 * sx, b.Y0 * sy, b.X1 * sx, b.Y1 * sy}
	}
	lines := append([]Line(nil), t.Lines...)
	for i := range lines {
		lines[i].WordGap *= sx
	}
	return boxes, lines
}

// ScaledRules returns the layer's rules in the pixels of an image of the
// page turned upright, w×h pixels.
func (t *TextLayer) ScaledRules(w, h int) []Box {
	sx, sy := float64(w)/t.Width, float64(h)/t.Height
	out := make([]Box, len(t.Rules))
	for i, b := range t.Rules {
		out[i] = Box{b.X0 * sx, b.Y0 * sy, b.X1 * sx, b.Y1 * sy}
	}
	return out
}

// CheckInk distrusts the layer when too many of its lines have no ink
// under them in page, an image of the page turned upright.
func (t *TextLayer) CheckInk(page *image.Gray) {
	if !t.Trusted || len(t.Boxes) == 0 {
		return
	}
	boxes, lines := t.Scaled(page.Rect.Dx(), page.Rect.Dy())
	empty := 0
	for i, b := range boxes {
		// A line of accents or pieces of symbols (a wide hat over a
		// formula) is where the font's metrics say, not where its ink is.
		if alnum(lines[i].Text) && !hasInk(page, b) {
			empty++
		}
	}
	if float64(empty) > maxNoInk*float64(len(boxes)) {
		t.Trusted = false
		t.Reason = fmt.Sprintf("%d of %d lines have no ink", empty, len(boxes))
	}
}

func alnum(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Lu, unicode.Ll, unicode.Lt, unicode.Lo, unicode.Nd) {
			return true
		}
	}
	return false
}

func hasInk(page *image.Gray, b Box) bool {
	r := image.Rect(int(b.X0), int(b.Y0), int(math.Ceil(b.X1))+1, int(math.Ceil(b.Y1))+1).Intersect(page.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := page.Pix[(y-page.Rect.Min.Y)*page.Stride:]
		for x := r.Min.X; x < r.Max.X; x++ {
			if row[x-page.Rect.Min.X] < inkLevel {
				return true
			}
		}
	}
	return false
}

// ReadLayerPage reads a page from its text layer and page, an image of it
// turned upright (t.Turns). With a detector and a recognizer, the lines
// the detector finds where the layer has no text (text in a picture) are
// read too. The lines come in reading order.
func ReadLayerPage(t *TextLayer, page *image.Gray, d *Detector, r *Recognizer) ([]Box, []Line) {
	boxes, lines := t.Scaled(page.Rect.Dx(), page.Rect.Dy())
	if d != nil && r != nil {
		var extra []Box
		for _, b := range d.Detect(page) {
			if covered(b, boxes) < 0.2 {
				extra = append(extra, b)
			}
		}
		for i, l := range r.ReadLines(page, extra) {
			boxes = append(boxes, extra[i])
			lines = append(lines, l)
		}
	}
	return Clean(boxes, lines)
}

// covered is the share of b's area that boxes cover (overlaps counted
// once per box).
func covered(b Box, boxes []Box) float64 {
	area := (b.X1 - b.X0) * (b.Y1 - b.Y0)
	if area <= 0 {
		return 1
	}
	s := 0.0
	for _, o := range boxes {
		w := min(b.X1, o.X1) - max(b.X0, o.X0)
		h := min(b.Y1, o.Y1) - max(b.Y0, o.Y0)
		if w > 0 && h > 0 {
			s += w * h
		}
	}
	return min(1, s/area)
}
