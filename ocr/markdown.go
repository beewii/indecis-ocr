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
func Layout(page, w, h int, boxes []Box, lines []Line, figures []Figure, rules []Box) PageLayout {
	p := PageLayout{Page: page, Width: float64(w), Height: float64(h), Figures: figures, Rules: rules}
	gaps := make([][][2]float64, len(lines))
	for i, l := range lines {
		if l.Style == nil {
			gaps[i] = charGaps(boxes[i], l)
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

// cellGap is the narrowest blank between two cells of a table with no
// rules, in line heights; alignedLines the lines near that must leave the
// same blank.
const (
	cellGap      = 1.0
	alignedLines = 2
)

// charGaps are the blanks of a line read on an image, cellGap line heights
// wide at least, between its characters.
func charGaps(b Box, l Line) [][2]float64 {
	h := b.Y1 - b.Y0
	var out [][2]float64
	last := math.Inf(-1)
	for _, c := range l.Chars {
		if strings.TrimSpace(c.Text) == "" {
			continue
		}
		if c.X0-last >= cellGap*h && !math.IsInf(last, -1) {
			out = append(out, [2]float64{last, c.X0})
		}
		last = max(last, c.X1)
	}
	return out
}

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
// at the top or bottom of the page whose text, numbers aside, comes back at
// the same end of a third of the pages or more; and page numbers.
func runningLines(pages []PageLayout) map[[2]int]bool {
	key := func(s string) string {
		return strings.Join(strings.Fields(strings.ToLower(digits.ReplaceAllString(s, "#"))), " ")
	}
	count := map[string]int{}
	for _, p := range pages {
		seen := map[string]bool{}
		for _, l := range p.Lines {
			if band := inBand(l.Box, p.Height); band != 0 {
				k := fmt.Sprint(band, key(l.Text))
				if !seen[k] {
					seen[k] = true
					count[k]++
				}
			}
		}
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
			if pageNumber.MatchString(l.Text) || len(pages) >= 2 && count[fmt.Sprint(band, key(l.Text))] >= need {
				out[[2]int{pi, li}] = true
			}
		}
	}
	return out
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
}

// pageBlocks cuts the lines of page pi into blocks, and puts its figures
// among them.
func (d *mdDoc) pageBlocks(pi int, p PageLayout) []*block {
	lines := d.all[pi]
	var blocks []*block
	var cur *block
	// Tables first: their lines make their cells, not blocks.
	inTable := map[int]*mdTable{}
	for _, t := range findTables(lines, p.Rules, lineHeight(lines)) {
		for _, i := range t.lines {
			inTable[i] = t
		}
	}
	placed := map[*mdTable]bool{}
	for li, l := range lines {
		if t, ok := inTable[li]; ok {
			if !placed[t] {
				placed[t] = true
				blocks = append(blocks, t.block(lines, pi))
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
func (t *mdTable) block(lines []mdLine, pi int) *block {
	b := &block{kind: tableBlock, page: pi}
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
