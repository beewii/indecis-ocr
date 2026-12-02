package ocr

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

// A genTable is a table drawn at random on PDF pages: what FuzzTables
// writes, and the Markdown must give back.
type genTable struct {
	header   []string
	rows     [][]string
	style    int // gridRules, frameRules, rowRules, bookRules, noRules
	stroked  bool
	pieces   bool // rules drawn cell by cell, as a spreadsheet does
	size     float64
	margin   float64 // within a cell, either side of its text
	rowH     float64 // in font sizes
	align    []int   // by column: 0 left, 1 right, 2 centred
	widths   []float64
	pageW    float64
	pageH    float64
	top      float64 // the table's top, from the page's top
	perPage  int     // rows per page (the rest on the next pages)
	title    string
	font     int          // a family of genFonts
	tracking float64      // added after each character, in ems
	repeatHd bool         // the header again on each page
	short    map[int]bool // the rows on a page that holds fewer than shortPiece rows of the table
}

// shortPiece is the fewest rows of a table on a page, its header with
// them, that tell its columns apart (gutterLines, minLooseRows): fewer, they
// go on the table of the page before, in its columns; a table with no page
// of as many is no table.
const shortPiece = 4

// established reports a table with shortPiece rows on a page at least.
func (t *genTable) established() bool {
	return len(t.short) < len(t.rows)
}

const (
	gridRules  = iota // every rule across and down
	frameRules        // a frame, rules down, a rule under the header
	rowRules          // a rule under each row, no rule down
	bookRules         // over and under the header, under the body
	noRules
	numStyles
)

var genWords = []string{"ALBENDIS", "Bidon", "souple", "Flacon", "BOVILIS", "Vaccin", "pompe", "Boite", "ml", "doses",
	"Seringue", "Comprimés", "Pipette", "Spray", "Poudre", "orale", "injectable", "Été", "Crème", "gel"}

// genCell draws the text of a cell of column kind k.
func genCell(r *rand.Rand, k int) string {
	switch k {
	case 0: // a product: a few words, a quantity
		n := 1 + r.IntN(3)
		var ws []string
		for range n {
			ws = append(ws, genWords[r.IntN(len(genWords))])
		}
		if r.IntN(2) == 0 {
			ws = append(ws, fmt.Sprintf("%d %s", 1+r.IntN(500), []string{"ml", "L", "d", "g"}[r.IntN(4)]))
		}
		return strings.Join(ws, " ")
	case 1: // a code in groups of three digits
		return fmt.Sprintf("%d %03d %03d", r.IntN(10), r.IntN(1000), r.IntN(1000))
	case 2: // an amount
		return fmt.Sprintf("%d,%02d", r.IntN([]int{10, 1000, 100000}[r.IntN(3)]), r.IntN(100))
	case 3: // a share
		return fmt.Sprintf("%d%%", r.IntN(100))
	case 4: // a date
		return fmt.Sprintf("%02d/%02d/20%02d", 1+r.IntN(28), 1+r.IntN(12), r.IntN(40))
	default: // a word
		return genWords[r.IntN(len(genWords))]
	}
}

// A genFont is one of the PDF's standard fonts, in roman and bold, with
// the widths of their characters from the space to the tilde, in
// thousandths of an em. FuzzTables draws with one at random, set apart by
// a tracking at random: the tables read must not hang on the type.
type genFont struct {
	name, bold   string
	widths, wide [95]int
}

func monospace(w int) (out [95]int) {
	for i := range out {
		out[i] = w
	}
	return out
}

var genFonts = []genFont{
	{"Helvetica", "Helvetica-Bold", [95]int{
		278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
		556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556,
		1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778,
		667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556,
		333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556,
		556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584,
	}, [95]int{
		278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
		556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 333, 333, 584, 584, 584, 611,
		975, 722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833, 722, 778,
		667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 333, 278, 333, 584, 556,
		333, 556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889, 611, 611,
		611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500, 389, 280, 389, 584,
	}},
	{"Times-Roman", "Times-Bold", [95]int{
		250, 333, 408, 500, 500, 833, 778, 180, 333, 333, 500, 564, 250, 333, 250, 278,
		500, 500, 500, 500, 500, 500, 500, 500, 500, 500, 278, 278, 564, 564, 564, 444,
		921, 722, 667, 667, 722, 611, 556, 722, 722, 333, 389, 722, 611, 889, 722, 722,
		556, 722, 667, 556, 611, 722, 722, 944, 722, 722, 611, 333, 278, 333, 469, 500,
		333, 444, 500, 444, 500, 444, 333, 500, 500, 278, 278, 500, 278, 778, 500, 500,
		500, 500, 333, 389, 278, 500, 500, 722, 500, 500, 444, 480, 200, 480, 541,
	}, [95]int{
		250, 333, 555, 500, 500, 1000, 833, 278, 333, 333, 500, 570, 250, 333, 250, 278,
		500, 500, 500, 500, 500, 500, 500, 500, 500, 500, 333, 333, 570, 570, 570, 500,
		930, 722, 667, 722, 722, 667, 611, 778, 778, 389, 500, 778, 667, 944, 722, 778,
		611, 778, 722, 556, 667, 722, 722, 1000, 722, 722, 667, 333, 278, 333, 581, 500,
		333, 500, 556, 444, 556, 444, 333, 500, 556, 278, 333, 556, 278, 833, 556, 500,
		556, 556, 444, 389, 333, 556, 500, 722, 500, 500, 444, 394, 220, 394, 520,
	}},
	{"Courier", "Courier-Bold", monospace(600), monospace(600)},
}

// width is the width of s in the table's font, roman or bold, size 1.
func (t *genTable) width(s string, bold bool) float64 {
	w, n := 0.0, 0
	for _, c := range s {
		w += t.charWidth(c, bold)
		n++
	}
	return w + float64(max(0, n-1))*t.tracking
}

// charWidth is the width of c in the table's font, roman or bold, size 1,
// its tracking left out: an accented letter as wide as the letter.
func (t *genTable) charWidth(c rune, bold bool) float64 {
	f := genFonts[t.font]
	table := f.widths
	if bold {
		table = f.wide
	}
	switch c {
	case 'É', 'È', 'Ê', 'À':
		c = 'E'
	case 'é', 'è', 'ê', 'ë':
		c = 'e'
	case 'à', 'â':
		c = 'a'
	case 'ô':
		c = 'o'
	case 'ù', 'û':
		c = 'u'
	case 'î', 'ï':
		c = 'i'
	case 'ç':
		c = 'c'
	case 'Ç':
		c = 'C'
	case '\u00a0':
		c = ' '
	}
	if c < ' ' || c > '~' {
		return float64(table['n'-' ']) / 1000
	}
	return float64(table[c-' ']) / 1000
}

func genRandTable(r *rand.Rand) *genTable {
	t := &genTable{style: r.IntN(numStyles), stroked: r.IntN(2) == 0, pieces: r.IntN(2) == 0}
	ncols := 2 + r.IntN(6)
	nrows := 3 + r.IntN(45)
	kinds := []int{0}
	for range ncols - 1 {
		kinds = append(kinds, 1+r.IntN(5))
	}
	t.size = 6 + r.Float64()*8
	t.font = r.IntN(len(genFonts))
	if r.IntN(3) == 0 {
		t.tracking = r.Float64() * 0.1
	}
	t.rowH = 1.3 + r.Float64()*1.2
	t.pageW, t.pageH = 595, 842
	if r.IntN(4) == 0 {
		t.pageW, t.pageH = 842, 595
	}
	if r.IntN(3) > 0 {
		for c := range ncols {
			t.header = append(t.header, []string{"PRODUIT", "CODE", "PRIX", "Remise", "Date", "Unité", "Note"}[min(c, 6)]+fmt.Sprint([]string{"", " HT", " %"}[r.IntN(3)]))
		}
	}
	for range nrows {
		var row []string
		for c := range ncols {
			row = append(row, genCell(r, kinds[c]))
		}
		t.rows = append(t.rows, row)
	}
	t.margin = t.size * (0.15 + 0.6*r.Float64())
	for c := range ncols {
		w := 0.0
		for i, row := range append([][]string{t.header}, t.rows...) {
			if c < len(row) {
				w = max(w, t.width(row[c], i == 0)*t.size)
			}
		}
		t.widths = append(t.widths, w+2*t.margin+t.size*r.Float64()*[]float64{0, 0.5, 3}[r.IntN(3)])
		a := 0
		if kinds[c] != 0 {
			a = r.IntN(3)
		}
		t.align = append(t.align, a)
	}
	if r.IntN(2) == 0 {
		t.title = "Tarif des produits du mois"
	}
	t.top = 40 + r.Float64()*0.6*t.pageH
	t.perPage = nrows
	if r.IntN(3) == 0 {
		t.perPage = 2 + r.IntN(nrows)
		t.repeatHd = r.IntN(2) == 0
	}
	return t
}

// tableWidth is the table's width; it fits the page or the case is
// dropped.
func (t *genTable) tableWidth() float64 {
	w := 0.0
	for _, c := range t.widths {
		w += c
	}
	return w
}

// pdfString writes s as a PDF string in WinAnsiEncoding.
func pdfString(s string) string {
	var b strings.Builder
	b.WriteByte('(')
	for _, c := range s {
		switch {
		case c == '(' || c == ')' || c == '\\':
			b.WriteByte('\\')
			b.WriteRune(c)
		case c < 128:
			b.WriteRune(c)
		case c < 256:
			fmt.Fprintf(&b, "\\%03o", c)
		default:
			b.WriteByte('?')
		}
	}
	b.WriteByte(')')
	return b.String()
}

// pages writes the content streams of the table's pages.
func (t *genTable) pages() []string {
	var out []string
	x0 := (t.pageW - t.tableWidth()) / 2
	rh := t.rowH * t.size
	for start := 0; start < len(t.rows); {
		var c strings.Builder
		y := t.top // from the page's top
		if start > 0 {
			y = 40
		}
		room := t.pageH - 40 - y - rh // what the rows can fill: a header, a title
		if start == 0 && t.title != "" {
			room -= 3 * t.size
		}
		end := min(len(t.rows), start+t.perPage, start+max(1, int(room/rh)))
		n := end - start
		if len(t.header) > 0 && (start == 0 || t.repeatHd) {
			n++
		}
		if n < shortPiece {
			if t.short == nil {
				t.short = map[int]bool{}
			}
			for i := start; i < end; i++ {
				t.short[i] = true
			}
		}
		Y := func(v float64) float64 { return t.pageH - v }
		text := func(s string, x, v, size float64, font string) {
			fmt.Fprintf(&c, "BT /%s %.2f Tf %.3f Tc 1 0 0 1 %.2f %.2f Tm %s Tj ET\n", font, size, t.tracking*size, x, Y(v), pdfString(s))
		}
		if start == 0 && t.title != "" {
			text(t.title, x0, y, 1.4*t.size, "F2")
			y += 3 * t.size
		}
		var rows [][]string
		hdr := -1
		if len(t.header) > 0 && (start == 0 || t.repeatHd) {
			rows = append(rows, t.header)
			hdr = 0
		}
		rows = append(rows, t.rows[start:end]...)
		ys := []float64{y}
		for range rows {
			ys = append(ys, ys[len(ys)-1]+rh)
		}
		xs := []float64{x0}
		for _, w := range t.widths {
			xs = append(xs, xs[len(xs)-1]+w)
		}
		for i, row := range rows {
			font := "F1"
			if i == hdr {
				font = "F2"
			}
			base := ys[i] + 0.5*rh + 0.35*t.size
			for k, s := range row {
				w := t.width(s, i == hdr) * t.size
				x := xs[k] + t.margin
				switch t.align[k] {
				case 1:
					x = xs[k+1] - t.margin - w
				case 2:
					x = (xs[k] + xs[k+1] - w) / 2
				}
				text(s, x, base, t.size, font)
			}
		}
		// The rules.
		across := func(v, a, b float64) {
			if t.stroked {
				fmt.Fprintf(&c, "0.5 w %.2f %.2f m %.2f %.2f l S\n", a, Y(v), b, Y(v))
			} else {
				fmt.Fprintf(&c, "%.2f %.2f %.2f 0.6 re f\n", a, Y(v)-0.3, b-a)
			}
		}
		down := func(x, a, b float64) {
			if t.stroked {
				fmt.Fprintf(&c, "0.5 w %.2f %.2f m %.2f %.2f l S\n", x, Y(a), x, Y(b))
			} else {
				fmt.Fprintf(&c, "%.2f %.2f 0.6 %.2f re f\n", x-0.3, Y(b), b-a)
			}
		}
		rowRule := func(v float64) {
			if t.pieces {
				for k := range t.widths {
					across(v, xs[k], xs[k+1])
				}
				return
			}
			across(v, xs[0], xs[len(xs)-1])
		}
		colRule := func(x float64) {
			if t.pieces {
				for i := range rows {
					down(x, ys[i], ys[i+1])
				}
				return
			}
			down(x, ys[0], ys[len(ys)-1])
		}
		last := len(ys) - 1
		switch t.style {
		case gridRules:
			for _, v := range ys {
				rowRule(v)
			}
			for _, x := range xs {
				colRule(x)
			}
		case frameRules:
			rowRule(ys[0])
			rowRule(ys[last])
			if hdr == 0 {
				rowRule(ys[1])
			}
			for _, x := range xs {
				colRule(x)
			}
		case rowRules:
			for _, v := range ys {
				rowRule(v)
			}
		case bookRules:
			rowRule(ys[0])
			if hdr == 0 {
				rowRule(ys[1])
			}
			rowRule(ys[last])
		}
		fmt.Fprintf(&c, "BT /F1 8 Tf 1 0 0 1 %.2f 20 Tm (%d) Tj ET\n", t.pageW/2, len(out)+1)
		out = append(out, c.String())
		start = end
	}
	return out
}

// minGap is the narrowest blank between two columns, in font sizes: from
// the rightmost end of the text of a column's cells to the leftmost start
// of the next's, the gutter a reader sees.
func (t *genTable) minGap() float64 {
	n := len(t.widths)
	ends, starts := make([]float64, n), make([]float64, n)
	for k := range n {
		ends[k], starts[k] = math.Inf(-1), math.Inf(1)
	}
	for i, row := range append([][]string{t.header}, t.rows...) {
		x := 0.0
		for k, s := range row {
			w := t.width(s, i == 0) * t.size
			a := x + t.margin
			switch t.align[k] {
			case 1:
				a = x + t.widths[k] - t.margin - w
			case 2:
				a = x + (t.widths[k]-w)/2
			}
			starts[k], ends[k] = min(starts[k], a), max(ends[k], a+w)
			x += t.widths[k]
		}
	}
	gap := math.Inf(1)
	for k := 1; k < n; k++ {
		gap = min(gap, starts[k]-ends[k-1])
	}
	return gap / t.size
}

// pdf writes the table's PDF file.
func (t *genTable) pdf() []byte {
	contents := t.pages()
	font := func(base string, bold bool) string {
		var widths strings.Builder
		for c := 32; c < 256; c++ {
			fmt.Fprintf(&widths, "%d ", int(math.Round(1000*t.charWidth(rune(c), bold))))
		}
		return fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /%s /Encoding /WinAnsiEncoding /FirstChar 32 /LastChar 255 /Widths [%s] >>", base, widths.String())
	}
	n := len(contents)
	// 1 catalog, 2 pages, 3 4 fonts, then page and content by pairs.
	objs := []string{"<< /Type /Catalog /Pages 2 0 R >>", "", font(genFonts[t.font].name, false), font(genFonts[t.font].bold, true)}
	var kids []string
	for i, c := range contents {
		pg, ct := 5+2*i, 6+2*i
		kids = append(kids, fmt.Sprintf("%d 0 R", pg))
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		w.Write([]byte(c))
		w.Close()
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>", t.pageW, t.pageH, ct),
			fmt.Sprintf("<< /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream", z.Len(), z.String()))
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n)
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return b.Bytes()
}

// pdfMarkdown reads a PDF's text layer, page by page, into Markdown, as
// indecis-ocr page -format md does with no image of the page; columnGap as
// -column-gap, in spaces between words (0: the default).
func pdfMarkdown(t *testing.T, data []byte, columnGap float64) string {
	t.Helper()
	doc, err := OpenPDF(data)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	doc.ColumnGap = columnGap
	var layouts []PageLayout
	for i := range doc.NumPages() {
		layer, err := doc.TextLayer(i)
		if err != nil {
			t.Fatalf("page %d: %v", i+1, err)
		}
		if !layer.Trusted {
			t.Fatalf("page %d: text layer not trusted: %s", i+1, layer.Reason)
		}
		w, h := int(layer.Width*200/72), int(layer.Height*200/72)
		boxes, lines := layer.Scaled(w, h)
		boxes, lines = Clean(boxes, lines)
		layouts = append(layouts, Layout(i+1, w, h, boxes, lines, nil, layer.ScaledRules(w, h), LayoutOptions{ColumnGap: columnGap}))
	}
	md, _ := Markdown(layouts, MarkdownOptions{})
	return md
}

// mdRows are the rows of the Markdown's tables, their cells' text with no
// emphasis nor escapes, the delimiter rows left out.
func mdRows(md string) [][]string {
	var out [][]string
	for _, l := range strings.Split(md, "\n") {
		if !strings.HasPrefix(l, "|") {
			continue
		}
		l = strings.TrimSpace(l)
		l = strings.TrimSuffix(strings.TrimPrefix(l, "|"), "|")
		var cells []string
		for _, c := range strings.Split(strings.ReplaceAll(l, `\|`, "\x00"), "|") {
			c = strings.ReplaceAll(strings.TrimSpace(c), "\x00", "|")
			c = strings.ReplaceAll(c, "**", "")
			c = strings.ReplaceAll(c, "`", "") // type set monospace, as code
			c = strings.ReplaceAll(c, "\\", "")
			cells = append(cells, c)
		}
		if strings.Trim(strings.Join(cells, ""), "-: ") == "" {
			continue
		}
		out = append(out, cells)
	}
	return out
}

func nonEmpty(cells []string) []string {
	var out []string
	for _, c := range cells {
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

// checkTable reports what the Markdown md lost of the table t: its cells
// all, in order, a row of the table each row of t.
func checkTable(t *genTable, md string, strict bool) []string {
	var errs []string
	// No word lost: each as many times in the Markdown as in the table.
	words := map[string]int{}
	for _, w := range strings.Fields(strings.NewReplacer("**", " ", "`", "", "\\", "", "|", " ").Replace(md)) {
		words[w]++
	}
	want := map[string]int{}
	for _, row := range t.rows {
		for _, c := range row {
			for _, w := range strings.Fields(c) {
				want[w]++
			}
		}
	}
	for w, n := range want {
		if words[w] < n {
			errs = append(errs, fmt.Sprintf("word %q lost: %d of %d", w, words[w], n))
		}
	}
	if !strict {
		return errs
	}
	// One table, over its pages, its header once.
	tables := 0
	for _, l := range strings.Split(md, "\n") {
		if strings.HasPrefix(l, "| --- |") {
			tables++
		}
	}
	if tables != 1 {
		errs = append(errs, fmt.Sprintf("%d tables, not one", tables))
	}
	got := mdRows(md)
	if len(t.header) > 0 {
		n := 0
		for _, r := range got {
			if strings.Join(nonEmpty(r), " ¦ ") == strings.Join(t.header, " ¦ ") {
				n++
			}
		}
		if n != 1 {
			errs = append(errs, fmt.Sprintf("header written %d times", n))
		}
	}
	k := 0
	for i, row := range t.rows {
		want := strings.Join(row, " ¦ ")
		found := false
		for j := k; j < len(got); j++ {
			if strings.Join(nonEmpty(got[j]), " ¦ ") == want {
				found, k = true, j+1
				break
			}
		}
		if !found {
			errs = append(errs, fmt.Sprintf("row %d not a table row: %s", i, want))
		}
		if len(errs) > 8 {
			break
		}
	}
	return errs
}

// FuzzTables draws tables at random on the pages of PDF files (rules or
// none, filled or stroked, whole or cell by cell, any size, over pages)
// and checks that their Markdown loses no word and, when its columns can be
// told apart, gives back each row as a table row.
//
//	go test ./ocr -run '^$' -fuzz FuzzTables -fuzztime 1m
func FuzzTables(f *testing.F) {
	for seed := range uint64(100) {
		f.Add(seed, uint64(0))
	}
	f.Fuzz(func(t *testing.T, s1, s2 uint64) {
		tb := genRandTable(rand.New(rand.NewPCG(s1, s2)))
		if tb.tableWidth() > tb.pageW-40 {
			t.Skip("too wide for the page")
		}
		// Columns with no rules down are told apart by the blank between
		// them, DefaultColumnGap at least: narrower, the cells of a row make
		// one line, and only no word may be lost; unless the column gap is
		// set under the table's, as a user would.
		gap := tb.userGap(s2)
		md := pdfMarkdown(t, tb.pdf(), gap)
		strict := (tb.style == gridRules || tb.style == frameRules || tb.apart() || gap > 0) && tb.established()
		// A table that no page shows as one, its rows few on each: a cell
		// alone at the same place on two pages may be taken for a running
		// head, as nothing tells them apart.
		if !tb.established() {
			return
		}
		if errs := checkTable(tb, md, strict); len(errs) > 0 {
			t.Errorf("column gap set %.2f spaces, %s\n%s\nMarkdown:\n%s", gap, tb.describe(), strings.Join(errs, "\n"), md)
		}
	})
}

func (t *genTable) describe() string {
	return fmt.Sprintf("font %s tracking %.2f gap %.2f em, style %s stroked %v pieces %v size %.1f rowH %.2f cols %d rows %d header %v perPage %d repeatHd %v top %.0f page %.0fx%.0f align %v",
		genFonts[t.font].name, t.tracking, t.minGap(), []string{"grid", "frame", "rows", "booktabs", "none"}[t.style], t.stroked, t.pieces, t.size, t.rowH, len(t.widths), len(t.rows), len(t.header) > 0, t.perPage, t.repeatHd, t.top, t.pageW, t.pageH, t.align)
}

func TestColumnGapSetting(t *testing.T) {
	// A spreadsheet exported with no borders: cells 0.5 em apart, 1.8
	// spaces. By default each row reads as one line; with the column gap
	// set under it, as a table.
	tb := &genTable{style: noRules, size: 10, rowH: 1.5, margin: 2.5, pageW: 595, pageH: 842, top: 100, perPage: 100,
		align: []int{0, 1, 1}}
	for i := range 8 {
		tb.rows = append(tb.rows, []string{fmt.Sprintf("Flacon souple %d ml", 10*(i+1)), fmt.Sprintf("%d %03d %03d", i, (137*i+52)%1000, 911-83*i), fmt.Sprintf("%d,%02d", 10+i, i)})
	}
	for c := range 3 {
		w := 0.0
		for _, r := range tb.rows {
			w = max(w, tb.width(r[c], false)*tb.size)
		}
		tb.widths = append(tb.widths, w+2*tb.margin)
	}
	if g := tb.minGap(); math.Abs(g-0.5) > 0.01 {
		t.Fatalf("gap %.2f em, want 0.5", g)
	}
	if md := pdfMarkdown(t, tb.pdf(), 0); strings.Contains(md, "|") {
		t.Errorf("a table by default, its columns 0.5 em apart:\n%s", md)
	}
	md := pdfMarkdown(t, tb.pdf(), 1.5)
	if errs := checkTable(tb, md, true); len(errs) > 0 {
		t.Errorf("with a column gap of 1.5 spaces:\n%s\n%s", strings.Join(errs, "\n"), md)
	}
}

// space is the blank between two words, in ems: a space, with the
// tracking after it and after the letter before it.
func (t *genTable) space() float64 { return t.charWidth(' ', false) + 2*t.tracking }

// userGap is the column gap a user would set to read the table t, in
// spaces between words, on one draw of two (s2 even): when its columns are
// set closer than DefaultColumnGap, as far apart as two spaces at least
// (closer, nothing tells them from words), a quarter under them; 0
// otherwise.
func (t *genTable) userGap(s2 uint64) float64 {
	if g := t.minGap() / t.space(); g < DefaultColumnGap && 0.75*g >= 1.5 && s2%2 == 0 {
		return 0.75 * g
	}
	return 0
}

// apart reports columns set apart enough to be told from words by
// default: as far as a table with no rules needs its cells
// (cellScale×DefaultColumnGap spaces between words), and a little more.
func (t *genTable) apart() bool {
	return t.minGap() >= 1.05*cellScale*DefaultColumnGap*t.space()
}
