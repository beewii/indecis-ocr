package ocr

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A PageLayout is a page read, for Markdown: its lines in reading order,
// with their boxes and styles, and its figures.
type PageLayout struct {
	Page    int          `json:"page"`   // its number in its file, from 1 (0: an image)
	Width   float64      `json:"width"`  // its image, in pixels: the unit of the boxes
	Height  float64      `json:"height"` //
	Lines   []LayoutLine `json:"lines"`
	Figures []Figure     `json:"figures,omitempty"`
	Rules   []Box        `json:"rules,omitempty"` // the rules drawn on it: a table's
	// ColumnGap is the narrowest blank between two columns of a table with
	// no rules down, in spaces between words (0: DefaultColumnGap): the
	// page was cut into cells with it, and its tables are found with it.
	ColumnGap float64 `json:"columnGap,omitempty"`
	// WordGap is the blank between two words of its text, in pixels (0:
	// not measured): the unit of ColumnGap.
	WordGap float64 `json:"wordGap,omitempty"`
}

// DefaultColumnGap is the narrowest blank between two columns of a table
// with no rules down, in spaces between words, unless set: narrower, the
// cells of a row read as one. A spreadsheet's export with no borders may
// set its columns closer (1.5, 2), at the risk of cutting text whose words
// are spaced wide. A ratio to the space of the text itself, it holds for
// any type, its tracking, and the resolution of an image.
const DefaultColumnGap = 2.5

// defaultWordEms is a blank between words, in ems, when none is measured:
// a page of single words.
const defaultWordEms = 0.3

// spacing measures blanks on a page in spaces between its words: word,
// the space, in pixels; ratio, the page's ColumnGap (or the default).
type spacing struct{ word, ratio float64 }

// pageSpacing is the spacing of page p, whose lines (as Markdown reads
// them) are h high: its measured word gap, or one from their height.
func pageSpacing(p PageLayout, lines []mdLine, h float64) spacing {
	sp := spacing{word: p.WordGap, ratio: p.ColumnGap}
	if sp.ratio <= 0 {
		sp.ratio = DefaultColumnGap
	}
	if sp.word <= 0 {
		sp.word = defaultWordEms * h / lineEms(lines)
	}
	return sp
}

// blank is the narrowest blank, in pixels, that sets two columns apart:
// scale times the page's column gap (the cells of a table found from its
// rows' blanks want a wider one than the edges of its columns), or the
// column gap itself when set narrower than that.
func (s spacing) blank(scale float64) float64 {
	if s.ratio < DefaultColumnGap {
		return min(scale*DefaultColumnGap, s.ratio) * s.word
	}
	return scale * s.ratio * s.word
}

// The height of a line, in ems: a text layer's boxes span the font's
// ascent and descent; the detector's, read on an image, the ink.
const (
	layerLineEms = 1.1
	imageLineEms = 0.85
)

// lineEms is the height of the lines, in ems: those of a text layer, or
// read on an image, as most are.
func lineEms(lines []mdLine) float64 {
	styled := 0
	for _, l := range lines {
		if l.style != nil {
			styled++
		}
	}
	if 2*styled >= len(lines) {
		return layerLineEms
	}
	return imageLineEms
}

// LayoutOptions sets how Layout cuts a page into cells.
type LayoutOptions struct {
	ColumnGap float64 // in spaces between words (0: DefaultColumnGap), see PageLayout
}

// A LayoutLine is a line of a PageLayout.
type LayoutLine struct {
	Box   Box    `json:"box"`
	Text  string `json:"text"`
	Style *Style `json:"style,omitempty"`
	Bold  bool   `json:"bold,omitempty"`  // a line read on the image, set in bold (MarkBold)
	Words []Word `json:"words,omitempty"` // a line read on the image: its words
}

// Layout makes the layout of a page of w×h pixels, from its lines in
// reading order, its figures and its rules (TextLayer.ScaledRules, or
// FindRules on an image). The lines read on the image (in a picture of a
// PDF page) that a figure holds are left out: they are its text, as are
// all the lines within a figure found on the image (FindFigures: a chart
// drawn with vectors, its labels). A line read on the image is cut where
// a rule down crosses it, and at a wide blank between its characters that
// lines above or below it leave blank too: a table's cells, with or
// without rules.
func Layout(page, w, h int, boxes []Box, lines []Line, figures []Figure, rules []Box, opts ...LayoutOptions) PageLayout {
	p := PageLayout{Page: page, Width: float64(w), Height: float64(h), Figures: figures, Rules: rules}
	for _, o := range opts {
		p.ColumnGap = o.ColumnGap
	}
	var read readSpaces
	p.WordGap, read = wordGap(lines)
	ratio := p.ColumnGap
	if ratio <= 0 {
		ratio = DefaultColumnGap
	}
	gaps := make([][][2]float64, len(lines))
	for i, l := range lines {
		if l.Style == nil {
			gaps[i] = charGaps(boxes[i], l, read, ratio)
		}
	}
	for i, l := range lines {
		b := boxes[i]
		if insideFigure(b, figures, l.Style == nil) {
			continue
		}
		if l.Style == nil && len(l.Chars) > 0 {
			cuts := append(ruleCuts(b, rules), columnCuts(i, gaps, boxes)...)
			p.Lines = append(p.Lines, cutLine(b, l, cuts)...)
			continue
		}
		p.Lines = append(p.Lines, LayoutLine{Box: b, Text: l.Text, Style: l.Style})
	}
	return p
}

// A Word is a word of a line read on an image, and where it is across:
// MarkBold weighs each.
type Word struct {
	Text   string  `json:"text"`
	X0, X1 float64 `json:"-"`
	Bold   bool    `json:"bold,omitempty"`
}

// ruleCuts are where rules down cross a line (box b), running past it over
// and under it: a letter's stem does not.
func ruleCuts(b Box, rules []Box) []float64 {
	h := b.Y1 - b.Y0
	var cuts []float64
	for _, r := range rules {
		x := (r.X0 + r.X1) / 2
		if r.Y1-r.Y0 >= ruleAspect*(r.X1-r.X0) && r.Y0 <= b.Y0-0.25*h && r.Y1 >= b.Y1+0.25*h && x > b.X0+0.5*h && x < b.X1-0.5*h {
			cuts = append(cuts, x)
		}
	}
	return cuts
}

// cellScale is the narrowest blank between two cells of a table with no
// rules, in column gaps (spacing.blank); alignedLines the lines near that
// must leave the same blank.
const (
	cellScale    = 1.25
	alignedLines = 2
)

// charGaps are the blanks of a line read on an image, between its
// characters, ratio spaces between words wide at least (read: as the
// recognizer's characters show them).
func charGaps(b Box, l Line, read readSpaces, ratio float64) [][2]float64 {
	word, letter := read.word, read.letter
	if word <= 0 {
		// Nothing measured on the page: from the line's height.
		h := b.Y1 - b.Y0
		word, letter = defaultWordEms*h/imageLineEms, imageLetterEms*h/imageLineEms
	}
	var out [][2]float64
	last := math.Inf(-1)
	for _, c := range l.Chars {
		if strings.TrimSpace(c.Text) == "" {
			continue
		}
		if c.X0-last-letter >= ratio*word && !math.IsInf(last, -1) {
			out = append(out, [2]float64{last, c.X0})
		}
		last = max(last, c.X1)
	}
	return out
}

// imageLetterEms is the blank the recognizer's characters leave between
// two letters of a word, in ems, when none is measured: its characters are
// narrower than the letters.
const imageLetterEms = 0.35

// readSpaces are the blanks between the characters a recognizer reads on an
// image, in pixels: letter, between two letters of a word; word, a space
// between two words, with letter taken off (the blank as wide as the
// space: the characters' boxes are narrower than the letters).
type readSpaces struct{ word, letter float64 }

// wordGap is the blank between the words of a page, in pixels: the lines
// of a text layer measure theirs (Line.WordGap); those read on an image,
// as their characters show it (and the spaces measured). 0 when the page
// has too few words.
func wordGap(lines []Line) (float64, readSpaces) {
	var layer, words, letters []float64
	for _, l := range lines {
		if l.Style != nil {
			if l.WordGap > 0 {
				layer = append(layer, l.WordGap)
			}
			continue
		}
		last, space := math.Inf(-1), false
		for _, c := range l.Chars {
			if strings.TrimSpace(c.Text) == "" {
				space = true
				continue
			}
			if !math.IsInf(last, -1) {
				if space {
					words = append(words, c.X0-last)
				} else {
					letters = append(letters, c.X0-last)
				}
			}
			last, space = c.X1, false
		}
	}
	median := func(v []float64) float64 {
		sort.Float64s(v)
		return v[len(v)/2]
	}
	if len(layer) >= len(lines)/2 && len(layer) > 0 {
		return median(layer), readSpaces{}
	}
	if len(words) < minWordGaps || len(letters) < minWordGaps {
		return 0, readSpaces{}
	}
	read := readSpaces{letter: median(letters)}
	read.word = max(median(words)-read.letter, 0.1*read.letter)
	return read.word, read
}

// minWordGaps is the fewest gaps from which the blank between words is
// measured.
const minWordGaps = 5

// columnCuts are the middles of the blanks of line i that alignedLines
// other lines near it (eight line heights over or under) leave blank too,
// across them or at their end: a column's edge, not a gap between words.
func columnCuts(i int, gaps [][][2]float64, boxes []Box) []float64 {
	b := boxes[i]
	h := b.Y1 - b.Y0
	var cuts []float64
	for _, g := range gaps[i] {
		m := (g[0] + g[1]) / 2
		n := 0
		for j, o := range boxes {
			if j == i || math.Abs((o.Y0+o.Y1)/2-(b.Y0+b.Y1)/2) > 8*h {
				continue
			}
			aligned := o.X1 <= m && o.X1 >= g[0]-2*h || o.X0 >= m && o.X0 <= g[1]+2*h // a cell's piece either side
			for _, og := range gaps[j] {
				aligned = aligned || og[0] < m && og[1] > m
			}
			if aligned {
				n++
			}
		}
		if n >= alignedLines {
			cuts = append(cuts, m)
		}
	}
	return cuts
}

// cutLine cuts a line read on an image at the given x, between its
// characters, into pieces with their words.
func cutLine(b Box, l Line, cuts []float64) []LayoutLine {
	sort.Float64s(cuts)
	var out []LayoutLine
	for k := 0; k <= len(cuts); k++ {
		lo, hi := math.Inf(-1), math.Inf(1)
		if k > 0 {
			lo = cuts[k-1]
		}
		if k < len(cuts) {
			hi = cuts[k]
		}
		var sb strings.Builder
		var words []Word
		x0, x1 := math.Inf(1), math.Inf(-1)
		inWord := false
		for _, c := range l.Chars {
			if m := center(c); m < lo || m >= hi {
				continue
			}
			sb.WriteString(c.Text)
			if strings.TrimSpace(c.Text) == "" {
				inWord = false
				continue
			}
			x0, x1 = min(x0, c.X0), max(x1, c.X1)
			if !inWord {
				words = append(words, Word{X0: c.X0, X1: c.X1})
				inWord = true
			}
			w := &words[len(words)-1]
			w.Text += c.Text
			w.X1 = max(w.X1, c.X1)
		}
		t := strings.TrimSpace(sb.String())
		if t == "" {
			continue
		}
		piece := LayoutLine{Box: Box{max(b.X0, x0), b.Y0, min(b.X1, x1), b.Y1}, Text: NormalizeText(t), Words: words}
		if len(cuts) == 0 {
			piece.Box, piece.Text = b, l.Text
		}
		out = append(out, piece)
	}
	return out
}

// insideFigure reports a line mostly within a figure: any figure for a
// line read on the image, a figure found on the image (no key) for a line
// of a text layer.
func insideFigure(b Box, figures []Figure, read bool) bool {
	for _, f := range figures {
		if (read || f.Key == "") && covered(b, []Box{f.Box}) > 0.5 {
			return true
		}
	}
	return false
}

// MarkdownOptions sets the Markdown of a document.
type MarkdownOptions struct {
	// Math: the text holds formulas as LaTeX between dollars (PDF.Math),
	// which are kept as they are, and set apart when alone on their line.
	Math bool
	// Images is the folder of the figures' files, in the links to them
	// (images: images/p2-1.png). Empty, the files are named without one.
	Images string
	// Notes writes the footnotes as Markdown footnotes ("[^3]: …", from
	// the number that starts each), not as paragraphs.
	Notes bool
}

// A File is a file a Markdown document links to.
type File struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

// Markdown writes a document, its pages in order, as Markdown: headings
// from the size of the text, or its weight or capitals when it stands
// alone; lists from their marks (bullets, numbers, letters); bold, italic
// and code from the fonts of a text layer; a paragraph cut by a page or a
// column joined again; figures where they stand in the reading order,
// linked to the files it returns. The running heads and feet repeated on
// half the pages, page numbers and pictures repeated on many pages (a
// logo) are left out.
func Markdown(pages []PageLayout, o MarkdownOptions) (string, []File) {
	d := &mdDoc{opts: o, names: map[string]string{}}
	d.lines(pages)
	var blocks []*block
	for pi, p := range pages {
		blocks = append(blocks, d.pageBlocks(pi, p)...)
	}
	blocks = joinTables(blocks)
	blocks = joinBroken(blocks)
	d.levels(blocks)
	return d.write(blocks), d.files
}

// Thresholds of the Markdown layout.
const (
	runningBand      = 0.1  // the top and bottom of a page, in page heights, where running heads and feet are
	headingSize      = 1.15 // the size of a heading's text, × the body text's
	headingOCR       = 1.4  // the same, for lines read on an image (their height)
	styleBreak       = 0.12 // a change of text size that ends a block, relative
	maxHeadingLen    = 200  // the most characters of a heading
	maxBoldLen       = 120  // the most characters of a heading set apart only by its weight
	maxHeadingRun    = 4    // headings in a row from which they are no headings
	maxSizeLevels    = 3    // heading levels told apart by size
	noteSize         = 0.9  // the most size of a footnote's text, × the body text's
	noteSizeNumbered = 0.95 // the same, for a footnote that starts with its number
)

var (
	// A list item's mark: a bullet, or a number, letter or roman number
	// followed by "." or ")", or in parentheses.
	bulletMark = regexp.MustCompile(`^(?:[•●○◦▪■□►▸‣⁃➢➔✓◆❖❑]\s*|[-–—*·]\s+)`)
	numberMark = regexp.MustCompile(`^(?:\(?(?:\d{1,3}|[a-z]|[ivx]{1,5})[.)]|\((?:\d{1,3}|[a-zA-Z]|[ivxIVX]{1,5})\)|[A-Z][)])\s+`)
	pageNumber = regexp.MustCompile(`(?i)^[\s\-–—.|]*(?:(?:page|p\.|pp\.)\s*)?(?:\d{1,4}|[ivxlc]{1,7})(?:\s*(?:/|sur|of|de)\s*\d{1,4})?[\s\-–—.|]*$`)
	digits     = regexp.MustCompile(`\d+`)
)

type mdDoc struct {
	opts  MarkdownOptions
	body  float64      // the size of the body text, in points
	drop  map[int]bool // lines (by mdLine.id) left out: running heads and feet
	all   [][]mdLine   // the lines, page by page
	figs  [][]Figure   // the figures kept, page by page
	names map[string]string
	files []File
	carry *carry // the table that ends the page before
}

type mdLine struct {
	id    int
	box   Box
	text  string
	style *Style
	bold  bool    // read on the image, in bold
	words []Word  // read on the image: its words, some maybe in bold
	rel   float64 // its size, × the body text's
}

// lines sets the lines of the document, the running heads and feet left
// out, with their size relative to the body text.
func (d *mdDoc) lines(pages []PageLayout) {
	// The body text's size: the commonest, by characters.
	sizes := map[float64]int{}
	for _, p := range pages {
		for _, l := range p.Lines {
			if l.Style != nil {
				sizes[math.Round(l.Style.Size*2)/2] += utf8.RuneCountInString(l.Text)
			}
		}
	}
	for s, n := range sizes {
		if n > sizes[d.body] || n == sizes[d.body] && s < d.body {
			d.body = s
		}
	}
	running := runningLines(pages)
	repeated := repeatedFigures(pages)
	id := 0
	for pi, p := range pages {
		// Lines read on the image: their height, against the page's commonest.
		var hs []float64
		for _, l := range p.Lines {
			if l.Style == nil {
				for range utf8.RuneCountInString(l.Text) {
					hs = append(hs, l.Box.Y1-l.Box.Y0)
				}
			}
		}
		sort.Float64s(hs)
		var ls []mdLine
		for li, l := range p.Lines {
			id++
			if running[[2]int{pi, li}] {
				continue
			}
			m := mdLine{id: id, box: l.Box, text: strings.TrimSpace(l.Text), style: l.Style, bold: l.Bold, words: l.Words, rel: 1}
			switch {
			case l.Style != nil && d.body > 0:
				m.rel = math.Round(l.Style.Size*2) / 2 / d.body
			case l.Style == nil && len(hs) > 0:
				m.rel = (l.Box.Y1 - l.Box.Y0) / max(hs[len(hs)/2], 1)
			}
			if m.text != "" {
				ls = append(ls, m)
			}
		}
		d.all = append(d.all, ls)
		var fs []Figure
		for _, f := range p.Figures {
			if !repeated[f.Key] {
				fs = append(fs, f)
			}
		}
		d.figs = append(d.figs, fs)
	}
}

// inBand reports whether b is in the top or bottom band of a page h high:
// -1 top, 1 bottom, 0 neither.
func inBand(b Box, h float64) int {
	c := (b.Y0 + b.Y1) / 2
	switch {
	case c < runningBand*h:
		return -1
	case c > (1-runningBand)*h:
		return 1
	}
	return 0
}

// runningLines are the running heads and feet of pages (page, line): lines
// at the top or bottom of the page whose text, numbers aside, comes back
// at the same place, as high and set as far left, right or centred, on a
// third of the pages or more, one of the numbers of its row at most
// changed (the page's number; a table's row changes more); and page
// numbers. A line of numbers only
// that is no page number, a line within a table's rules or in a row of
// one, is a table's cell, not a head, and does not count as one where it
// comes back: the first or last rows of tables run on from page to page,
// their words and numbers coming back.
func runningLines(pages []PageLayout) map[[2]int]bool {
	key := func(s string) string {
		return strings.Join(strings.Fields(strings.ToLower(digits.ReplaceAllString(s, "#"))), " ")
	}
	type place struct {
		page int
		box  Box // in page heights and widths
		h    float64
		cell bool     // a table's
		nums []string // its row's numbers
	}
	rowNums := func(lines []LayoutLine, b Box) []string {
		h := b.Y1 - b.Y0
		cy := (b.Y0 + b.Y1) / 2
		var row []LayoutLine
		for _, l := range lines {
			if math.Abs((l.Box.Y0+l.Box.Y1)/2-cy) < 0.5*h {
				row = append(row, l)
			}
		}
		sort.Slice(row, func(i, j int) bool { return row[i].Box.X0 < row[j].Box.X0 })
		var nums []string
		for _, l := range row {
			nums = append(nums, digits.FindAllString(l.Text, -1)...)
		}
		return nums
	}
	cell := func(l LayoutLine, p PageLayout) bool {
		return strings.IndexFunc(l.Text, unicode.IsLetter) < 0 || ruledCell(l.Box, p.Rules, len(rowOf(p.Lines, l.Box))) || tableRow(p.Lines, l.Box)
	}
	at := map[string][]place{}
	rel := func(b Box, p PageLayout) Box {
		return Box{b.X0 / p.Width, b.Y0 / p.Height, b.X1 / p.Width, b.Y1 / p.Height}
	}
	for pi, p := range pages {
		for _, l := range p.Lines {
			if band := inBand(l.Box, p.Height); band != 0 {
				k := fmt.Sprint(band, key(l.Text))
				at[k] = append(at[k], place{pi, rel(l.Box, p), (l.Box.Y1 - l.Box.Y0) / p.Height, cell(l, p), rowNums(p.Lines, l.Box)})
			}
		}
	}
	// The pages where a line's text comes back at its place.
	count := func(k string, a place, w float64) int {
		pages := map[int]bool{}
		for _, b := range at[k] {
			if b.cell || len(a.nums) != len(b.nums) {
				continue
			}
			changed := 0
			for k := range a.nums {
				if a.nums[k] != b.nums[k] {
					changed++
				}
			}
			if b.page != a.page && changed > 1 {
				continue
			}
			ay, by := (a.box.Y0+a.box.Y1)/2, (b.box.Y0+b.box.Y1)/2
			tol := 2 * a.h * w // two line heights, across
			if math.Abs(ay-by) < 0.5*a.h && (math.Abs(a.box.X0-b.box.X0) < tol || math.Abs(a.box.X1-b.box.X1) < tol || math.Abs(a.box.X0+a.box.X1-b.box.X0-b.box.X1) < 2*tol) {
				pages[b.page] = true
			}
		}
		return len(pages)
	}
	// A third of the pages: heads may alternate between left and right pages.
	need := max(2, (len(pages)+2)/3)
	out := map[[2]int]bool{}
	for pi, p := range pages {
		for li, l := range p.Lines {
			band := inBand(l.Box, p.Height)
			if band == 0 {
				continue
			}
			// A page's number, alone on its row (not a table's cell, nor a
			// piece of a line the detector cut).
			if pageNumber.MatchString(l.Text) && len(rowOf(p.Lines, l.Box)) == 1 {
				out[[2]int{pi, li}] = true
				continue
			}
			if len(pages) < 2 || cell(l, p) {
				continue
			}
			a := place{pi, rel(l.Box, p), (l.Box.Y1 - l.Box.Y0) / p.Height, false, rowNums(p.Lines, l.Box)}
			if count(fmt.Sprint(band, key(l.Text)), a, p.Height/p.Width) >= need {
				out[[2]int{pi, li}] = true
			}
		}
	}
	return out
}

// ruledCell reports a line (box b, pieces lines side by side on its row)
// in a table's cell: between rules across just over and under it; crossed
// on its row by three rules down or more; or, a row of two cells or more,
// between two rules across as wide (a table with rules over and under it
// only).
func ruledCell(b Box, rules []Box, pieces int) bool {
	h := b.Y1 - b.Y0
	cx, cy := (b.X0+b.X1)/2, (b.Y0+b.Y1)/2
	over, under, down := false, false, 0
	var above, below []Box // rules across over it and under it
	for _, r := range joinRules(rules, ruleTouch*h) {
		w, t := r.X1-r.X0, r.Y1-r.Y0
		switch {
		case w >= ruleAspect*t && r.X0 <= cx && r.X1 >= cx:
			y := (r.Y0 + r.Y1) / 2
			if y <= b.Y0+0.25*h {
				over = over || y >= b.Y0-2*h
				above = append(above, r)
			}
			if y >= b.Y1-0.25*h {
				under = under || y <= b.Y1+2*h
				below = append(below, r)
			}
		case t >= ruleAspect*w && r.Y0 <= cy && r.Y1 >= cy:
			down++
		}
	}
	if over && under || down >= 3 {
		return true
	}
	if pieces >= 2 {
		for _, a := range above {
			for _, z := range below {
				if math.Abs(a.X0-z.X0) < h && math.Abs(a.X1-z.X1) < h {
					return true
				}
			}
		}
	}
	return false
}

// rowOf is the lines on the row of b, b among them: their middles within
// half a line height of its.
func rowOf(lines []LayoutLine, b Box) []Box {
	h := b.Y1 - b.Y0
	cy := (b.Y0 + b.Y1) / 2
	var out []Box
	for _, l := range lines {
		if math.Abs((l.Box.Y0+l.Box.Y1)/2-cy) < 0.5*h {
			out = append(out, l.Box)
		}
	}
	return out
}

// tableRow reports a line (box b) in a row of a table with no rules: a row
// of three cells or more, next to another (less than two lines and a half
// apart) of as many, each cell over or under one of its; or a row of two
// cells, next to two such rows on one side, as far apart (a running head
// stands further from the text than its lines from each other).
func tableRow(lines []LayoutLine, b Box) bool {
	row := rowOf(lines, b)
	if len(row) < 2 {
		return false
	}
	h := b.Y1 - b.Y0
	mid := func(r Box) float64 { return (r.Y0 + r.Y1) / 2 }
	// The row next to r on side dir (1 under, -1 over), aligned with it.
	next := func(r []Box, at Box, dir float64) []Box {
		var best []Box
		dist := math.Inf(1)
		for _, l := range lines {
			o := l.Box
			d := dir * (mid(o) - mid(at))
			gap := dir * (o.Y0 - at.Y1)
			if dir < 0 {
				gap = at.Y0 - o.Y1
			}
			if d <= 0.5*h || gap >= 2.5*h || d >= dist {
				continue
			}
			n := rowOf(lines, o)
			if len(n) < len(r) {
				continue
			}
			aligned := 0
			for _, c := range r {
				for _, e := range n {
					if min(c.X1, e.X1) > max(c.X0, e.X0) {
						aligned++
						break
					}
				}
			}
			if aligned == len(r) {
				best, dist = n, d
			}
		}
		return best
	}
	for _, dir := range []float64{1, -1} {
		n1 := next(row, b, dir)
		if n1 == nil {
			continue
		}
		if len(row) >= 3 {
			return true
		}
		n2 := next(n1, n1[0], dir)
		if n2 != nil && math.Abs(math.Abs(mid(n1[0])-mid(b))-math.Abs(mid(n2[0])-mid(n1[0]))) < 0.25*h {
			return true
		}
	}
	return false
}

// repeatedFigures are the pictures drawn on many pages: on three pages and
// half of them, or on half of them at the top or bottom (a logo).
func repeatedFigures(pages []PageLayout) map[string]bool {
	all, edge := map[string]int{}, map[string]int{}
	for _, p := range pages {
		seen := map[string]bool{}
		for _, f := range p.Figures {
			if f.Key == "" || seen[f.Key] {
				continue
			}
			seen[f.Key] = true
			all[f.Key]++
			if inBand(f.Box, p.Height) != 0 {
				edge[f.Key]++
			}
		}
	}
	half := (len(pages) + 1) / 2
	out := map[string]bool{}
	for k, n := range all {
		if n >= max(3, half) || len(pages) >= 2 && edge[k] >= max(2, half) {
			out[k] = true
		}
	}
	return out
}

type blockKind int

const (
	paraBlock blockKind = iota
	headingBlock
	itemBlock
	codeBlock
	formulaBlock
	figureBlock
	noteBlock // a footnote: a paragraph in small type at the page's end
	tableBlock
)

type block struct {
	kind   blockKind
	lines  []mdLine
	page   int
	tier   string       // a heading's tier: its size, or how it stands out
	level  int          // a heading's level, from 1
	link   string       // a figure's
	marker string       // a list item's mark, as written
	cells  [][][]mdLine // a table's, by row and column
	cols   []float64    // a table's columns, their left edges in page widths
	spans  [][2]float64 // a table's columns' text, in page widths (columnSpans)
	width  float64      // a table's page's width, in its lines' unit
}

// pageBlocks cuts the lines of page pi into blocks, and puts its figures
// among them.
func (d *mdDoc) pageBlocks(pi int, p PageLayout) []*block {
	lines := d.all[pi]
	var blocks []*block
	var cur *block
	// Tables first: their lines make their cells, not blocks.
	inTable := map[int]*mdTable{}
	tables := findTables(lines, p.Rules, lineHeight(lines), pageSpacing(p, lines, lineHeight(lines)))
	if d.carry != nil {
		taken := map[int]bool{}
		for _, t := range tables {
			for _, i := range t.lines {
				taken[i] = true
			}
		}
		if t := carriedRows(lines, taken, d.carry, p.Width, lineHeight(lines)); t != nil {
			tables = append(tables, t)
		}
	}
	for _, t := range tables {
		for _, i := range t.lines {
			inTable[i] = t
		}
	}
	placed := map[*mdTable]bool{}
	for li, l := range lines {
		if t, ok := inTable[li]; ok {
			if !placed[t] {
				placed[t] = true
				blocks = append(blocks, t.block(lines, pi, p.Width))
			}
			cur = nil
			continue
		}
		mark := listMark(l.text)
		if cur != nil {
			prev := cur.lines[len(cur.lines)-1]
			a, b := prev.box, l.box
			h := min(a.Y1-a.Y0, b.Y1-b.Y0)
			sameRow := min(a.Y1, b.Y1)-max(a.Y0, b.Y0) > 0.5*h && b.X0 >= a.X1-0.5*h
			if sameRow && isMark(prev.text) && len(cur.lines) == 1 {
				// A bullet set apart from its text, by a tab.
				cur.lines = append(cur.lines, l)
				continue
			}
			gap := b.Y0 - a.Y1
			overlap := min(a.X1, b.X1) - max(a.X0, b.X0)
			// Below the previous line: its middle lower (boxes of a tall
			// glyph overlap the line above).
			below := (b.Y0+b.Y1)/2-(a.Y0+a.Y1)/2 >= 0.3*h
			brk := !sameRow && (gap > 0.8*h || !below || overlap <= 0)
			if !brk && !sameRow {
				switch {
				case mark != "" && (bulletMark.MatchString(l.text) || cur.kind == itemBlock || endsSentence(prev.text)):
					brk = true
				case math.Abs(l.rel-prev.rel) > styleBreak*max(l.rel, prev.rel):
					brk = true
				case wholeBold(l) != wholeBold(prev) || wholeMono(l) != wholeMono(prev):
					brk = true
				case endsSentence(prev.text) && prev.box.X1 < blockRight(cur)-3*h && justified(cur, h):
					// The short last line of a justified paragraph.
					brk = true
				}
			}
			if !brk {
				cur.lines = append(cur.lines, l)
				continue
			}
		}
		cur = &block{lines: []mdLine{l}, page: pi}
		blocks = append(blocks, cur)
	}
	for _, b := range blocks {
		if b.kind != tableBlock {
			d.classify(b)
		}
	}
	// Footnotes: the paragraphs in small type that end the page; a little
	// smaller only, when they start with a note's number (11 points, notes
	// in 10).
	for i := len(blocks) - 1; i >= 0; i-- {
		b := blocks[i]
		most := noteSize
		if noteMark.MatchString(b.lines[0].text) {
			most = noteSizeNumbered
		}
		small := true
		for _, l := range b.lines {
			small = small && l.style != nil && l.rel <= most
		}
		if !small || b.kind != paraBlock && b.kind != itemBlock {
			break
		}
		b.kind = noteBlock
	}
	// A table that ends the page may go on over the next.
	d.carry = nil
	for i := len(blocks) - 1; i >= 0; i-- {
		if k := blocks[i].kind; k == noteBlock || k == figureBlock {
			continue
		}
		if b := blocks[i]; b.kind == tableBlock {
			d.carry = &carry{b.cols, b.spans, rowBlank(b.cells) / b.width}
		}
		break
	}
	return d.placeFigures(pi, p, blocks)
}

// justified reports a block whose lines but the last end together, as a
// justified paragraph's: two lines at least.
func justified(b *block, h float64) bool {
	if len(b.lines) < 3 {
		return false
	}
	right := blockRight(b)
	for _, l := range b.lines[:len(b.lines)-1] {
		if l.box.X1 < right-h {
			return false
		}
	}
	return true
}

func blockRight(b *block) float64 {
	x := 0.0
	for _, l := range b.lines {
		x = max(x, l.box.X1)
	}
	return x
}

// listMark is the list mark a line starts with, "" when none.
func listMark(s string) string {
	if m := bulletMark.FindString(s); m != "" {
		return m
	}
	return numberMark.FindString(s)
}

// isMark reports a line that is a list mark alone.
func isMark(s string) bool {
	m := listMark(s + " ")
	return m != "" && strings.TrimSpace(m) == strings.TrimSpace(s)
}

// endsSentence reports a line that ends a sentence: its last character,
// closing quotes and brackets aside, is a full stop, a colon or the like.
func endsSentence(s string) bool {
	s = strings.TrimRight(s, " »\"”’')]")
	r, _ := utf8.DecodeLastRuneInString(s)
	return strings.ContainsRune(".!?:;…", r)
}

func wholeBold(l mdLine) bool {
	return l.bold || l.style != nil && (l.style.Bold || len(l.style.Spans) > 0 && allSpans(l.style.Spans, func(s Span) bool { return s.Bold }))
}

func wholeMono(l mdLine) bool {
	return l.style != nil && (l.style.Mono || len(l.style.Spans) > 0 && allSpans(l.style.Spans, func(s Span) bool { return s.Mono }))
}

func allSpans(spans []Span, f func(Span) bool) bool {
	for _, s := range spans {
		if strings.TrimSpace(s.Text) != "" && !f(s) {
			return false
		}
	}
	return true
}

// classify sets the kind of a block: a formula alone, code, a heading, a
// list item, or a paragraph.
func (d *mdDoc) classify(b *block) {
	text := b.text()
	first := b.lines[0]
	n := utf8.RuneCountInString(text)
	all := func(f func(mdLine) bool) bool {
		for _, l := range b.lines {
			if !f(l) {
				return false
			}
		}
		return true
	}
	rel := 0.0
	for _, l := range b.lines {
		rel = max(rel, l.rel)
	}
	letters, upper := 0, 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
			if unicode.IsUpper(r) {
				upper++
			}
		}
	}
	last, _ := utf8.DecodeLastRuneInString(text)
	headingLike := letters > 0 && n <= maxHeadingLen && len(b.lines) <= 3 && !strings.ContainsRune(",;", last)
	styled := first.style != nil
	switch {
	case d.opts.Math && all(func(l mdLine) bool { _, _, ok := pureFormula(l.text); return ok }):
		b.kind = formulaBlock
	case styled && all(wholeMono):
		b.kind = codeBlock
	case headingLike && styled && rel >= headingSize:
		b.kind, b.tier = headingBlock, fmt.Sprintf("s%06.1f", first.style.Size)
	case headingLike && !styled && rel >= headingOCR && len(b.lines) <= 2:
		b.kind, b.tier = headingBlock, fmt.Sprintf("s%06.1f", 10*rel)
	case headingLike && all(wholeBold) && rel >= 0.95 && len(b.lines) <= 2 && n <= maxBoldLen && (last != '.' || len(strings.Fields(text)) <= 6) && last != ':':
		b.kind, b.tier = headingBlock, "t-bold"
	case headingLike && len(b.lines) == 1 && letters >= 4 && upper == letters && n <= 60 && rel >= 0.95 && listMark(text) == "":
		b.kind, b.tier = headingBlock, "t-caps"
	case listMark(text) != "":
		b.kind, b.marker = itemBlock, strings.TrimSpace(listMark(text))
	}
}

// placeFigures puts the page's figures among its blocks, where they come
// in the reading order of its lines and figures together.
func (d *mdDoc) placeFigures(pi int, p PageLayout, blocks []*block) []*block {
	figs := d.figs[pi]
	if len(figs) == 0 {
		return blocks
	}
	var boxes []Box
	for _, b := range blocks {
		for _, l := range b.lines {
			boxes = append(boxes, l.box)
		}
	}
	nl := len(boxes)
	for _, f := range figs {
		boxes = append(boxes, f.Box)
	}
	// A figure goes after the lines it follows in that order.
	after := make([]int, len(figs))
	seen := 0
	for _, i := range ReadingOrder(boxes) {
		if i < nl {
			seen++
		} else {
			after[i-nl] = seen
		}
	}
	page := p.Page
	if page == 0 {
		page = pi + 1
	}
	var out []*block
	k, line := 0, 0
	emit := func(upTo int) {
		for f := range figs {
			if after[f] <= upTo && after[f] >= 0 {
				out = append(out, &block{kind: figureBlock, page: pi, link: d.figureName(page, &k, figs[f])})
				after[f] = -1
			}
		}
	}
	for _, b := range blocks {
		emit(line)
		out = append(out, b)
		line += len(b.lines)
	}
	emit(line)
	return out
}

// figureName names the file of a figure, and keeps it: the same picture
// drawn again is the same file.
func (d *mdDoc) figureName(page int, k *int, f Figure) string {
	if n, ok := d.names[f.Key]; ok && f.Key != "" {
		return n
	}
	*k++
	name := fmt.Sprintf("p%d-%d.%s", page, *k, f.Ext)
	if d.opts.Images != "" {
		name = d.opts.Images + "/" + name
	}
	d.names[f.Key] = name
	d.files = append(d.files, File{Name: name, Data: f.Data})
	return name
}

// joinBroken joins a paragraph cut by a page or a column: it ends without
// a sentence's end, and the next one, on another page or up in another
// column, goes on in lower case. Figures and footnotes between them go
// after.
func joinBroken(blocks []*block) []*block {
	var out []*block
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		out = append(out, b)
		if b.kind != paraBlock && b.kind != itemBlock {
			continue
		}
		for {
			j := i + 1
			for j < len(blocks) && (blocks[j].kind == figureBlock || blocks[j].kind == noteBlock) {
				j++
			}
			if j >= len(blocks) || blocks[j].kind != paraBlock {
				break
			}
			n := blocks[j]
			last, first := b.lines[len(b.lines)-1], n.lines[0]
			r, _ := utf8.DecodeRuneInString(first.text)
			moved := n.page != b.page || first.box.Y0 < last.box.Y0
			if endsSentence(last.text) || !unicode.IsLower(r) || !moved {
				break
			}
			b.lines = append(b.lines, n.lines...)
			out = append(out, blocks[i+1:j]...)
			i = j
		}
	}
	return out
}

// levels sets the level of the headings. A run of maxHeadingRun headings
// or more, with nothing between them, are no headings: the labels of a
// drawing. The others are ranked by tier: their text size, the largest
// first (maxSizeLevels levels, the smaller sizes on the last of them), then
// bold, then capitals.
func (d *mdDoc) levels(blocks []*block) {
	for i := 0; i < len(blocks); {
		j := i
		for j < len(blocks) && blocks[j].kind == headingBlock {
			j++
		}
		if j-i >= maxHeadingRun {
			for _, b := range blocks[i:j] {
				b.kind = paraBlock
			}
		}
		i = max(j, i+1)
	}
	tiers := map[string]bool{}
	for _, b := range blocks {
		if b.kind == headingBlock {
			tiers[b.tier] = true
		}
	}
	var sizes, others []string
	for t := range tiers {
		if t[0] == 's' {
			sizes = append(sizes, t)
		} else {
			others = append(others, t)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(sizes))) // zero-padded: the largest first
	sort.Strings(others)                             // t-bold, t-caps
	level := map[string]int{}
	for i, t := range sizes {
		level[t] = min(i, maxSizeLevels-1) + 1
	}
	next := min(len(sizes), maxSizeLevels) + 1
	for i, t := range others {
		level[t] = min(6, next+i)
	}
	for _, b := range blocks {
		if b.kind == headingBlock {
			b.level = level[b.tier]
		}
	}
}

// write writes the blocks as Markdown.
func (d *mdDoc) write(blocks []*block) string {
	var sb strings.Builder
	var stack []listLevel // the open list's levels
	for i, b := range blocks {
		if b.kind != itemBlock {
			stack = stack[:0]
		}
		if i > 0 {
			if b.kind == itemBlock && blocks[i-1].kind == itemBlock {
				sb.WriteString("\n")
			} else {
				sb.WriteString("\n\n")
			}
		}
		switch b.kind {
		case headingBlock:
			sb.WriteString(strings.Repeat("#", b.level) + " " + b.inline(d.opts.Math, false))
		case figureBlock:
			sb.WriteString("![](" + b.link + ")")
		case formulaBlock:
			for k, l := range b.lines {
				tex, tail, _ := pureFormula(l.text)
				if k > 0 {
					sb.WriteString("\n\n")
				}
				sb.WriteString("$$\n" + tex)
				if m := eqNumber.FindStringSubmatch(tail); m != nil {
					sb.WriteString(" \\tag{" + m[1] + "}")
				}
				sb.WriteString("\n$$")
			}
		case codeBlock:
			sb.WriteString(b.code())
		case noteBlock:
			if d.opts.Notes {
				sb.WriteString(b.notes(d.opts.Math))
			} else {
				sb.WriteString(escapeStart(b.inline(d.opts.Math, true)))
			}
		case tableBlock:
			sb.WriteString(b.table(d.opts.Math))
		case itemBlock:
			x := b.lines[0].box.X0
			h := b.lines[0].box.Y1 - b.lines[0].box.Y0
			for len(stack) > 0 && x < stack[len(stack)-1].x-0.8*h {
				stack = stack[:len(stack)-1]
			}
			if len(stack) == 0 || x > stack[len(stack)-1].x+0.8*h {
				stack = append(stack, listLevel{x: x})
			}
			mark := mdMark(b.marker)
			indent := ""
			for _, l := range stack[:len(stack)-1] {
				indent += strings.Repeat(" ", l.width)
			}
			stack[len(stack)-1].width = len(mark) + 1
			sb.WriteString(indent + mark + " " + b.inline(d.opts.Math, true))
		default:
			sb.WriteString(escapeStart(b.inline(d.opts.Math, true)))
		}
	}
	if sb.Len() > 0 {
		sb.WriteString("\n")
	}
	return sb.String()
}

type listLevel struct {
	x     float64 // where its marks are
	width int     // its mark and the space after it
}

var eqNumber = regexp.MustCompile(`\(\s*([0-9]+[a-z]?|[A-Z]?[0-9.]+)\s*\)`)

// mdMark is a list mark in Markdown: a number stays ("3."), a bullet is
// "-", other marks (letters, roman numbers) follow a "-", kept in the text.
func mdMark(m string) string {
	if n := strings.TrimRight(m, ".)"); n != "" && strings.Trim(n, "0123456789") == "" && !strings.HasPrefix(m, "(") {
		return n + "."
	}
	return "-"
}

// text is the block's text, its lines joined, a word cut at a line's end
// joined again.
func (b *block) text() string {
	var s string
	for _, l := range b.lines {
		s = joinLines(s, l.text)
	}
	return s
}

// joinLines joins a line to the text before it: by a space, or with no
// hyphen when it cuts a word that goes on in lower case.
func joinLines(s, next string) string {
	if s == "" {
		return next
	}
	if strings.HasSuffix(s, "-") {
		before, _ := utf8.DecodeLastRuneInString(strings.TrimSuffix(s, "-"))
		first, _ := utf8.DecodeRuneInString(next)
		if unicode.IsLetter(before) && unicode.IsLower(first) {
			return strings.TrimSuffix(s, "-") + next
		}
	}
	return s + " " + next
}

// inline is the block's text in Markdown: escaped, its list mark left out,
// bold, italic and code marked when styles.
func (b *block) inline(withMath, styles bool) string {
	// A paragraph read on an image with many words in bold is in bold: the
	// weight of a word alone is a noisy measure.
	words, bold := 0, 0
	for _, l := range b.lines {
		for _, w := range l.words {
			if len([]rune(w.Text)) >= 3 {
				words++
				if w.Bold || l.bold {
					bold++
				}
			}
		}
	}
	allBold := words >= 6 && 10*bold >= 4*words
	var spans []Span
	for k, l := range b.lines {
		ls := []Span{{Text: l.text}}
		ls[0].Bold = (l.bold || allBold && l.style == nil) && styles
		if l.style == nil && styles && !l.bold && !allBold && someBold(l.words) {
			ls = wordSpans(l.words)
		}
		if l.style != nil && styles {
			if len(l.style.Spans) > 0 {
				ls = append([]Span(nil), l.style.Spans...)
			} else {
				ls[0].spanStyle = spanStyle{l.style.Bold, l.style.Italic, l.style.Mono}
			}
		}
		if k == 0 && b.kind == itemBlock && (mdMark(b.marker) != "-" || bulletMark.MatchString(b.marker+" ")) {
			ls = dropMark(ls)
		}
		if k > 0 && len(spans) > 0 && len(ls) > 0 {
			// The join: a space, or none for a cut word.
			prev := &spans[len(spans)-1]
			joined := joinLines(prev.Text, ls[0].Text)
			if strings.HasPrefix(joined, prev.Text+" ") {
				prev.Text += " "
			} else {
				prev.Text = strings.TrimSuffix(prev.Text, "-")
			}
		}
		spans = append(spans, ls...)
	}
	// Spans of one style together, then written.
	var merged []Span
	for _, s := range spans {
		if n := len(merged); n > 0 && merged[n-1].spanStyle == s.spanStyle {
			merged[n-1].Text += s.Text
			continue
		}
		merged = append(merged, s)
	}
	var sb strings.Builder
	for _, s := range merged {
		core := strings.TrimSpace(s.Text)
		if core == "" {
			sb.WriteString(s.Text)
			continue
		}
		lead := s.Text[:strings.Index(s.Text, core)]
		trail := s.Text[len(lead)+len(core):]
		sb.WriteString(lead)
		switch {
		case s.Mono && !strings.Contains(core, "$"):
			fence := "`"
			if strings.Contains(core, "`") {
				fence = "``"
			}
			sb.WriteString(fence + core + fence)
		case s.Bold && s.Italic:
			sb.WriteString("***" + escape(core, withMath) + "***")
		case s.Bold:
			sb.WriteString("**" + escape(core, withMath) + "**")
		case s.Italic:
			sb.WriteString("*" + escape(core, withMath) + "*")
		default:
			sb.WriteString(escape(core, withMath))
		}
		sb.WriteString(trail)
	}
	return strings.TrimSpace(sb.String())
}

// dropMark leaves the list mark out of a line's first spans.
func dropMark(spans []Span) []Span {
	for len(spans) > 0 {
		t := strings.TrimLeft(spans[0].Text, " ")
		m := listMark(t)
		if m == "" && isMark(t) {
			m = t
		}
		if m == "" {
			return spans
		}
		spans[0].Text = t[len(m):]
		if strings.TrimSpace(spans[0].Text) != "" {
			return spans
		}
		spans = spans[1:]
		if len(spans) > 0 {
			spans[0].Text = strings.TrimLeft(spans[0].Text, " ")
		}
		return spans
	}
	return spans
}

// mdEscaper escapes what Markdown reads as marks within a line; a bracket
// only where it could make a link.
var mdEscaper = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "](", `\](`, "][", `\][`, "<", `\<`)

// escape escapes the characters Markdown would read as marks, formulas
// ($…$) left as they are when withMath, else their dollars escaped.
func escape(s string, withMath bool) string {
	if !withMath {
		return strings.ReplaceAll(mdEscaper.Replace(s), "$", `\$`)
	}
	var sb strings.Builder
	at := 0
	for _, loc := range formulaSpan.FindAllStringIndex(s, -1) {
		sb.WriteString(mdEscaper.Replace(s[at:loc[0]]))
		sb.WriteString(s[loc[0]:loc[1]])
		at = loc[1]
	}
	sb.WriteString(mdEscaper.Replace(s[at:]))
	return sb.String()
}

var blockStart = regexp.MustCompile(`^(#|>|[-+]\s|\d+[.)]\s)`)

// escapeStart escapes a mark Markdown would read at the start of a block:
// a heading's, a quote's, a list item's.
func escapeStart(s string) string {
	m := blockStart.FindString(s)
	if m == "" {
		return s
	}
	if m[0] >= '0' && m[0] <= '9' {
		return m[:len(m)-2] + `\` + s[len(m)-2:]
	}
	return `\` + s
}

// code is a block of monospaced lines as a fenced code block, its lines
// indented as the page sets them.
func (b *block) code() string {
	x0 := math.Inf(1)
	var widths []float64
	for _, l := range b.lines {
		x0 = min(x0, l.box.X0)
		if n := utf8.RuneCountInString(l.text); n > 0 {
			widths = append(widths, (l.box.X1-l.box.X0)/float64(n))
		}
	}
	sort.Float64s(widths)
	cw := 1.0
	if len(widths) > 0 {
		cw = max(widths[len(widths)/2], 1e-6)
	}
	fence := "```"
	var sb strings.Builder
	for _, l := range b.lines {
		if strings.Contains(l.text, "```") {
			fence = "~~~"
		}
		sb.WriteString(strings.Repeat(" ", int(math.Round((l.box.X0-x0)/cw))) + l.text + "\n")
	}
	return fence + "\n" + sb.String() + fence
}

// lineHeight is the median height of lines.
func lineHeight(lines []mdLine) float64 {
	if len(lines) == 0 {
		return 1
	}
	hs := make([]float64, len(lines))
	for i, l := range lines {
		hs[i] = l.box.Y1 - l.box.Y0
	}
	sort.Float64s(hs)
	return max(hs[len(hs)/2], 1)
}

// block is the table as a block of page pi.
func (t *mdTable) block(lines []mdLine, pi int, width float64) *block {
	b := &block{kind: tableBlock, page: pi, width: width}
	for _, c := range t.cols {
		b.cols = append(b.cols, c/width)
	}
	for _, s := range t.spans {
		b.spans = append(b.spans, [2]float64{s[0] / width, s[1] / width})
	}
	for _, i := range t.lines {
		b.lines = append(b.lines, lines[i])
	}
	for _, row := range t.cells {
		r := make([][]mdLine, len(row))
		for c, cell := range row {
			for _, i := range cell {
				r[c] = append(r[c], lines[i])
			}
		}
		b.cells = append(b.cells, r)
	}
	return b
}

// table writes a table block as a GitHub table, its first row the header.
func (b *block) table(withMath bool) string {
	var sb strings.Builder
	for r, row := range b.cells {
		sb.WriteString("|")
		for _, cell := range row {
			text := ""
			if len(cell) > 0 {
				text = cellText((&block{lines: cell}).inline(withMath, true), withMath)
			}
			sb.WriteString(" " + text + " |")
		}
		sb.WriteString("\n")
		if r == 0 {
			sb.WriteString("|" + strings.Repeat(" --- |", len(row)) + "\n")
		}
	}
	return strings.TrimSuffix(sb.String(), "\n")
}

// cellText escapes the bars of a cell's text, which would end the cell: in
// a formula, as \vert.
func cellText(s string, withMath bool) string {
	if !withMath {
		return strings.ReplaceAll(s, "|", `\|`)
	}
	var sb strings.Builder
	at := 0
	for _, loc := range formulaSpan.FindAllStringIndex(s, -1) {
		sb.WriteString(strings.ReplaceAll(s[at:loc[0]], "|", `\|`))
		sb.WriteString(strings.ReplaceAll(s[loc[0]:loc[1]], "|", `\vert `))
		at = loc[1]
	}
	sb.WriteString(strings.ReplaceAll(s[at:], "|", `\|`))
	return sb.String()
}

func someBold(words []Word) bool {
	for _, w := range words {
		if w.Bold {
			return true
		}
	}
	return false
}

// wordSpans are the words of a line read on an image as spans, the words
// in bold together.
func wordSpans(words []Word) []Span {
	var spans []Span
	for _, w := range words {
		t := NormalizeText(w.Text)
		if n := len(spans); n > 0 && spans[n-1].Bold == w.Bold {
			spans[n-1].Text += " " + t
			continue
		}
		if n := len(spans); n > 0 {
			t = " " + t
		}
		spans = append(spans, Span{Text: t, spanStyle: spanStyle{Bold: w.Bold}})
	}
	return spans
}

// noteMark is the number that starts a footnote.
var noteMark = regexp.MustCompile(`^\(?(\d{1,3})\)?[.)]?\s+`)

// notes writes a block of footnotes as Markdown footnotes: a line that
// starts with a number starts a note, the others go on with it. A note
// with no number is "[^*]".
func (b *block) notes(withMath bool) string {
	var notes []*block
	var marks []string
	for _, l := range b.lines {
		if m := noteMark.FindStringSubmatch(l.text); m != nil || len(notes) == 0 {
			mark := "*"
			if m != nil {
				mark = m[1]
				l.text = l.text[len(m[0]):]
				if l.style != nil {
					// Its spans hold the number: the note goes without
					// its styles.
					st := *l.style
					st.Spans = nil
					l.style = &st
				}
			}
			notes = append(notes, &block{kind: paraBlock, page: b.page})
			marks = append(marks, mark)
		}
		n := notes[len(notes)-1]
		n.lines = append(n.lines, l)
	}
	var sb strings.Builder
	for i, n := range notes {
		if i > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString("[^" + marks[i] + "]: " + n.inline(withMath, true))
	}
	return sb.String()
}
