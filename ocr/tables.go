package ocr

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// A mdTable is a table found on a page from its rules: the page's lines
// it holds, cell by cell.
type mdTable struct {
	box   Box
	lines []int     // the page's lines in it
	cells [][][]int // by row and column, the lines of each cell
	ruled bool      // its columns are drawn
}

// Thresholds of the tables.
const (
	ruleAspect   = 4    // a rule is this many times longer than thick
	ruleTouch    = 0.25 // rules this close, in line heights, touch
	minRuleSpan  = 8    // the shortest rule of a table drawn with rules across only, in line heights
	ruleOverlap  = 0.8  // rules across that open and close a table cover each other this much
	maxRuleGap   = 40   // the most space between two rules across of one table, in line heights
	columnGap    = 0.8  // the narrowest blank between two columns found from the text, in line heights
	minFilled    = 0.4  // the least share of a table's cells holding text
	minTableRows = 2
	chartDensity = 0.08 // below this share of its area under text, and
	chartGap     = 5    // with a blank this many line heights high, a region is a chart
)

// findTables finds the tables of a page: the rules that draw a grid (rules
// across and down touching each other), or rules across of the same width
// one above the other (a LaTeX booktabs table, a word processor's table
// with no rules down). The lines within one make its cells: columns between
// the rules down, or else between the blank bands that run down the whole
// table; rows between the rules across when the columns are drawn or there
// are more than two bands, else one per line of text, a row holding only a
// cell's next line joined to the row above. h is the height of a line.
func findTables(lines []mdLine, rules []Box, h float64) []*mdTable {
	var across, down []Box
	for _, r := range joinRules(rules, ruleTouch*h) {
		w, t := r.X1-r.X0, r.Y1-r.Y0
		switch {
		case w >= ruleAspect*t && w > 0:
			across = append(across, r)
		case t >= ruleAspect*w && t > 0:
			down = append(down, r)
		}
	}
	tol := ruleTouch * h
	var regions []tableRegion
	// Grids: rules across and down that touch, grouped.
	all := append(append([]Box(nil), across...), down...)
	parent := make([]int, len(all))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	for i := range all {
		for j := i + 1; j < len(all); j++ {
			a, b := all[i], all[j]
			if a.X0-tol <= b.X1 && b.X0-tol <= a.X1 && a.Y0-tol <= b.Y1 && b.Y0-tol <= a.Y1 {
				parent[find(i)] = find(j)
			}
		}
	}
	groups := map[int][]int{}
	for i := range all {
		groups[find(i)] = append(groups[find(i)], i)
	}
	used := make([]bool, len(all))
	for _, g := range groups {
		var hs, vs []Box
		for _, i := range g {
			if i < len(across) {
				hs = append(hs, all[i])
			} else {
				vs = append(vs, all[i])
			}
		}
		if len(hs) < 2 || len(vs) < 2 {
			continue
		}
		for _, i := range g {
			used[i] = true
		}
		regions = append(regions, tableRegion{box: union(append(hs, vs...)), across: hs, down: vs})
	}
	// Rules across only, of one width, one above the other.
	var free []Box
	for i, r := range across {
		if !used[i] && r.X1-r.X0 >= minRuleSpan*h {
			free = append(free, r)
		}
	}
	sort.Slice(free, func(i, j int) bool { return free[i].Y0 < free[j].Y0 })
	taken := make([]bool, len(free))
	for i := range free {
		if taken[i] {
			continue
		}
		first, last := free[i], free[i]
		members := []int{i}
		for j := i + 1; j < len(free); j++ {
			r := free[j]
			if taken[j] || r.Y0-last.Y1 > maxRuleGap*h {
				continue
			}
			ov := min(r.X1, first.X1) - max(r.X0, first.X0)
			if ov >= ruleOverlap*min(r.X1-r.X0, first.X1-first.X0) && math.Abs((r.X1-r.X0)-(first.X1-first.X0)) <= 0.25*(first.X1-first.X0) {
				members = append(members, j)
				last = r
			}
		}
		if len(members) < 2 {
			continue
		}
		// Shorter rules within, between the first and the last (a
		// cmidrule), are the table's too.
		for j := i + 1; j < len(free); j++ {
			r := free[j]
			if !taken[j] && r.Y0 > first.Y1 && r.Y1 < last.Y0 && r.X0 >= first.X0-tol && r.X1 <= first.X1+tol {
				taken[j] = true
			}
		}
		var outer []Box
		for _, k := range members {
			taken[k] = true
			outer = append(outer, free[k])
		}
		regions = append(regions, tableRegion{box: union(outer), across: outer})
	}
	var out []*mdTable
	inTable := map[int]bool{}
	for _, r := range regions {
		if t := r.table(lines, h); t != nil {
			out = append(out, t)
			for _, i := range t.lines {
				inTable[i] = true
			}
		}
	}
	out = append(out, looseTables(lines, inTable, h)...)
	return out
}

type tableRegion struct {
	box          Box
	across, down []Box
}

func union(bs []Box) Box {
	u := bs[0]
	for _, b := range bs[1:] {
		u = Box{min(u.X0, b.X0), min(u.Y0, b.Y0), max(u.X1, b.X1), max(u.Y1, b.Y1)}
	}
	return u
}

// positions are the distinct middles of boxes along an axis, within tol.
func positions(bs []Box, mid func(Box) float64, tol float64) []float64 {
	var xs []float64
	for _, b := range bs {
		xs = append(xs, mid(b))
	}
	sort.Float64s(xs)
	var out []float64
	for _, x := range xs {
		if len(out) == 0 || x-out[len(out)-1] > tol {
			out = append(out, x)
		}
	}
	return out
}

// table lays out the lines within the region as a table, nil when they
// make none.
func (r tableRegion) table(lines []mdLine, h float64) *mdTable {
	tol := ruleTouch * h
	b := r.box
	var in []int
	for i, l := range lines {
		cx, cy := (l.box.X0+l.box.X1)/2, (l.box.Y0+l.box.Y1)/2
		if cx > b.X0-tol && cx < b.X1+tol && cy > b.Y0 && cy < b.Y1 {
			in = append(in, i)
		}
	}
	if len(in) < 4 {
		return nil
	}
	t := &mdTable{box: b}
	// Columns: their left edges.
	var cols []float64
	if xs := positions(r.down, func(b Box) float64 { return (b.X0 + b.X1) / 2 }, tol); len(xs) >= 3 {
		cols = xs[:len(xs)-1] // the last is the table's right edge
		t.ruled = true
	} else {
		cols = cellColumns(lines, in, b, h)
	}
	if len(cols) < 2 {
		return nil
	}
	if !t.ruled {
		in = append(in, header(lines, in, cols, b, h)...)
	}
	// A line goes in the column of its middle; a line across columns in
	// the first, unless that cell already has a line (a header centred
	// over its column, wider than it).
	col := func(l mdLine, row [][]int) int {
		c := firstCol(cols, (l.box.X0+l.box.X1)/2, tol)
		if k := firstCol(cols, l.box.X0, tol); k < c && len(row[k]) == 0 {
			return k
		}
		return c
	}
	// Rows: bands between the rules across, or lines of text.
	ys := positions(r.across, func(b Box) float64 { return (b.Y0 + b.Y1) / 2 }, tol)
	// Rows between the rules when the columns are drawn, or when the bands
	// hold a row of text or two each (a rule under each row); else a row
	// per line of text.
	byBand := t.ruled || len(ys) > 3 && thinBands(lines, in, ys, h)
	band := func(y float64) int {
		k := -1 // above the first rule: a header
		for i, v := range ys {
			if y > v {
				k = i
			}
		}
		return k
	}
	// Lines by band (the band of a line's baseline, about: a tall box, a
	// mark set high, reaches over the rule above), then top to bottom,
	// then left to right.
	baseline := func(l mdLine) float64 { return l.box.Y0 + 0.7*(l.box.Y1-l.box.Y0) }
	sort.SliceStable(in, func(i, j int) bool {
		a, c := lines[in[i]], lines[in[j]]
		if ba, bc := band(baseline(a)), band(baseline(c)); ba != bc {
			return ba < bc
		}
		if math.Abs(a.box.Y0-c.box.Y0) > 0.5*h {
			return a.box.Y0 < c.box.Y0
		}
		return a.box.X0 < c.box.X0
	})
	var rows [][][]int
	var bands []int // each row's
	lastBand, lastY := -1, math.Inf(-1)
	for _, i := range in {
		l := lines[i]
		cy := (l.box.Y0 + l.box.Y1) / 2
		bd := band(baseline(l))
		if len(rows) == 0 || bd != lastBand || !byBand && cy-lastY > 0.6*h {
			rows = append(rows, make([][]int, len(cols)))
			bands = append(bands, bd)
			if !byBand {
				lastY = cy
			}
		}
		lastBand = bd
		row := rows[len(rows)-1]
		c := col(l, row)
		row[c] = append(row[c], i)
	}
	if byBand {
		rows = splitAligned(lines, rows, h)
	} else {
		rows = joinWrapped(rows, bands)
	}
	// A caption over the table or a note under it, within its rules: a
	// row of one line across most of it, at either end.
	spanning := func(row [][]int) bool {
		var bs []Box
		for _, c := range row {
			for _, i := range c {
				bs = append(bs, lines[i].box)
			}
		}
		if len(bs) == 0 || len(bs) > 3 {
			return false
		}
		// Pieces of a line (the detector cuts at wide gaps) taken together.
		sort.Slice(bs, func(i, j int) bool { return bs[i].X0 < bs[j].X0 })
		x0, x1 := bs[0].X0, bs[0].X1
		for _, l := range bs[1:] {
			if l.X0-x1 > h {
				return false
			}
			x1 = max(x1, l.X1)
		}
		return x1-x0 > 0.5*(b.X1-b.X0)
	}
	// A table's first row is a header of two cells or more: a row of one
	// cell over it is a caption or a running head.
	single := func(row [][]int) bool {
		n := 0
		for _, c := range row {
			if len(c) > 0 {
				n++
			}
		}
		return n <= 1
	}
	for len(rows) > 0 && (spanning(rows[0]) || single(rows[0])) {
		rows = rows[1:]
	}
	for len(rows) > 0 && spanning(rows[len(rows)-1]) {
		rows = rows[:len(rows)-1]
	}
	t.lines = t.lines[:0]
	for _, row := range rows {
		for _, c := range row {
			t.lines = append(t.lines, c...)
		}
	}
	sort.Ints(t.lines)
	if len(rows) < minTableRows {
		return nil
	}
	filled, multi := 0, 0
	for _, row := range rows {
		n := 0
		for _, c := range row {
			if len(c) > 0 {
				n++
			}
		}
		filled += n
		if n >= 2 {
			multi++
		}
	}
	if float64(filled) < minFilled*float64(len(rows)*len(cols)) || multi < 2 || chart(lines, t.lines, b, h) {
		return nil
	}
	if prose(lines, rows) || crowded(rows) && (!t.ruled || numeric(lines, t.lines)) || numeric(lines, t.lines) && stackedTicks(lines, rows) >= 2 {
		return nil
	}
	t.cells = rows
	return t
}

func firstCol(cols []float64, x, tol float64) int {
	c := 0
	for k, v := range cols {
		if x >= v-tol {
			c = k
		}
	}
	return c
}

// cellColumns are the left edges of the columns of a table with no rules
// down: the blank bands, columnGap line heights wide at least, that run down
// its lines but a tenth of them (a caption, a note, a heading over
// columns).
func cellColumns(lines []mdLine, in []int, b Box, h float64) []float64 {
	x0 := math.Floor(b.X0)
	n := int(math.Ceil(b.X1-x0)) + 1
	if n <= 0 || len(in) == 0 {
		return nil
	}
	// The lines that share their row with another: cells, not a caption
	// or a note alone on its line.
	var cells []int
	for _, i := range in {
		a := lines[i].box
		for _, j := range in {
			c := lines[j].box
			if i != j && math.Abs((a.Y0+a.Y1)/2-(c.Y0+c.Y1)/2) < 0.5*h && (c.X0 >= a.X1 || a.X0 >= c.X1) {
				cells = append(cells, i)
				break
			}
		}
	}
	if len(cells) >= 4 {
		in = cells
	}
	cover := make([]int, n)
	left := n
	for _, i := range in {
		l := lines[i].box
		a, z := max(0, int(l.X0-x0)), min(n, int(math.Ceil(l.X1-x0)))
		left = min(left, a)
		for x := a; x < z; x++ {
			cover[x]++
		}
	}
	few := len(in) / 10
	cols := []float64{x0 + float64(left)}
	run := 0
	for x := left; x < n; x++ {
		if cover[x] <= few {
			run++
			continue
		}
		if run >= int(columnGap*h) && x-run > left {
			cols = append(cols, x0+float64(x))
		}
		run = 0
	}
	return cols
}

// joinWrapped joins to the row above a row that only goes on its cells: its
// first cell empty, fewer cells filled than in the row above, no rule
// between them (bands: each row's band between rules).
func joinWrapped(rows [][][]int, bands []int) [][][]int {
	count := func(row [][]int) int {
		n := 0
		for _, c := range row {
			if len(c) > 0 {
				n++
			}
		}
		return n
	}
	var out [][][]int
	var outBand []int
	for r, row := range rows {
		if n := len(out); n > 0 && bands[r] == outBand[n-1] && len(row[0]) == 0 && count(row) < count(out[n-1]) {
			for c := range row {
				out[n-1][c] = append(out[n-1][c], row[c]...)
			}
			continue
		}
		out = append(out, row)
		outBand = append(outBand, bands[r])
	}
	return out
}

// header finds the header of a table drawn with rules across, set over its
// top rule: the rows of lines just above it, each line in one of the
// table's columns, two at least.
func header(lines []mdLine, in []int, cols []float64, b Box, h float64) []int {
	inside := map[int]bool{}
	for _, i := range in {
		inside[i] = true
	}
	var out []int
	top := b.Y0
	for {
		var row []int
		seen := map[int]bool{}
		for i, l := range lines {
			cx := (l.box.X0 + l.box.X1) / 2
			if inside[i] || l.box.Y1 > top+ruleTouch*h || l.box.Y1 < top-1.5*h || cx < b.X0 || cx > b.X1 {
				continue
			}
			row = append(row, i)
			seen[firstCol(cols, l.box.X0, ruleTouch*h)] = true
		}
		if len(seen) < 2 || len(row) != len(seen) {
			return out
		}
		for _, i := range row {
			inside[i] = true
			top = min(top, lines[i].box.Y0)
		}
		out = append(out, row...)
	}
}

// splitAligned splits a row between two rules into rows of text when each
// of its cells holds as many lines, side by side: rows the table draws no
// rule between.
func splitAligned(lines []mdLine, rows [][][]int, h float64) [][][]int {
	var out [][][]int
	for _, row := range rows {
		k, ok := 0, true
		for _, c := range row {
			if len(c) == 0 {
				continue
			}
			if k == 0 {
				k = len(c)
			}
			ok = ok && len(c) == k
		}
		if !ok || k < 2 {
			out = append(out, row)
			continue
		}
		// The lines of each cell, top to bottom, must face each other.
		for r := 0; r < k && ok; r++ {
			var y float64 = -1
			for _, c := range row {
				if len(c) == 0 {
					continue
				}
				cy := (lines[c[r]].box.Y0 + lines[c[r]].box.Y1) / 2
				if y >= 0 && math.Abs(cy-y) > 0.6*h {
					ok = false
				}
				y = cy
			}
		}
		if !ok {
			out = append(out, row)
			continue
		}
		for r := 0; r < k; r++ {
			nr := make([][]int, len(row))
			for c := range row {
				if len(row[c]) > 0 {
					nr[c] = []int{row[c][r]}
				}
			}
			out = append(out, nr)
		}
	}
	return out
}

// chart reports a region whose text is sparse with a wide blank between
// its lines: the frame of a chart, its axes' labels around its plot.
func chart(lines []mdLine, in []int, b Box, h float64) bool {
	area := 0.0
	var ys [][2]float64
	for _, i := range in {
		l := lines[i].box
		area += (l.X1 - l.X0) * (l.Y1 - l.Y0)
		ys = append(ys, [2]float64{l.Y0, l.Y1})
	}
	sort.Slice(ys, func(i, j int) bool { return ys[i][0] < ys[j][0] })
	gap, end := 0.0, ys[0][1]
	for _, y := range ys[1:] {
		gap = max(gap, y[0]-end)
		end = max(end, y[1])
	}
	return area < chartDensity*(b.X1-b.X0)*(b.Y1-b.Y0) && gap > chartGap*h
}

// joinRules joins the rules drawn in pieces end to end (a table's border,
// cell by cell) into one: rules across on one line, rules down on one
// column, less than tol apart.
func joinRules(rules []Box, tol float64) []Box {
	var across, down, out []Box
	for _, r := range rules {
		switch w, t := r.X1-r.X0, r.Y1-r.Y0; {
		case w >= t:
			across = append(across, r)
		default:
			down = append(down, r)
		}
	}
	join := func(rs []Box, along func(Box) (float64, float64), across func(Box) (float64, float64), make func(a0, a1, c0, c1 float64) Box) {
		sort.Slice(rs, func(i, j int) bool {
			ci, _ := across(rs[i])
			cj, _ := across(rs[j])
			if math.Abs(ci-cj) > tol {
				return ci < cj
			}
			ai, _ := along(rs[i])
			aj, _ := along(rs[j])
			return ai < aj
		})
		for i := 0; i < len(rs); {
			a0, a1 := along(rs[i])
			c0, c1 := across(rs[i])
			j := i + 1
			for ; j < len(rs); j++ {
				b0, b1 := along(rs[j])
				d0, d1 := across(rs[j])
				if math.Abs(d0-c0) > tol || b0 > a1+tol {
					break
				}
				a1, c0, c1 = max(a1, b1), min(c0, d0), max(c1, d1)
			}
			out = append(out, make(a0, a1, c0, c1))
			i = j
		}
	}
	join(across, func(b Box) (float64, float64) { return b.X0, b.X1 }, func(b Box) (float64, float64) { return b.Y0, b.Y1 },
		func(a0, a1, c0, c1 float64) Box { return Box{a0, c0, a1, c1} })
	join(down, func(b Box) (float64, float64) { return b.Y0, b.Y1 }, func(b Box) (float64, float64) { return b.X0, b.X1 },
		func(a0, a1, c0, c1 float64) Box { return Box{c0, a0, c1, a1} })
	return out
}

// thinBands reports bands between rules across (at ys) that hold rows of
// text by one or two, mostly, and never many: a rule under each row of a
// table, some rows of several lines. A band of many rows is the body of a
// table drawn with rules over and under its header only.
func thinBands(lines []mdLine, in []int, ys []float64, h float64) bool {
	var counts []int
	for k := 0; k+1 < len(ys); k++ {
		var rows []float64
		for _, i := range in {
			cy := (lines[i].box.Y0 + lines[i].box.Y1) / 2
			if cy < ys[k] || cy > ys[k+1] {
				continue
			}
			new := true
			for _, y := range rows {
				if math.Abs(cy-y) < 0.6*h {
					new = false
				}
			}
			if new {
				rows = append(rows, cy)
			}
		}
		counts = append(counts, len(rows))
	}
	sort.Ints(counts)
	return len(counts) >= 3 && counts[len(counts)/2] <= 2 && counts[len(counts)-1] <= 8
}

// prose reports columns of running text in a frame, not a table: rows of
// six or more, most of whose cells all hold five words or more.
func prose(lines []mdLine, rows [][][]int) bool {
	if len(rows) < 6 {
		return false
	}
	long := 0
	for _, row := range rows {
		all := true
		for _, c := range row {
			for _, i := range c {
				if len(strings.Fields(lines[i].text)) < 5 {
					all = false
				}
			}
		}
		if all {
			long++
		}
	}
	return float64(long) >= 0.7*float64(len(rows))
}

// crowded reports cells of more than four lines on average: the text of a
// figure in a frame (or, with rules down, a chart's axes, when its text is
// mostly numbers), not a table's.
func crowded(rows [][][]int) bool {
	cells, n := 0, 0
	for _, row := range rows {
		for _, c := range row {
			if len(c) > 0 {
				cells++
				n += len(c)
			}
		}
	}
	return n > 4*cells
}

// numeric reports text of numbers mostly: a chart's ticks.
func numeric(lines []mdLine, in []int) bool {
	words, nums := 0, 0
	for _, i := range in {
		for _, w := range strings.Fields(lines[i].text) {
			words++
			if strings.IndexFunc(w, unicode.IsDigit) >= 0 {
				nums++
			}
		}
	}
	return 2*nums >= words
}

// Tables with no rules.
const (
	minLooseRows   = 3   // rows of two cells or more, at least
	looseRowGap    = 2.0 // the most blank between two rows, in line heights
	maxLooseWords  = 5.0 // the most words a cell holds on average (more: columns of running text)
	minLooseFilled = 0.6 // the least share of its cells holding text
)

// looseTables finds the tables drawn with no rules, among the lines not
// taken: runs of rows of two cells or more, cellGap line heights apart,
// one under the other, whose cells hold a few words each (columns of
// running text side by side hold more). A row of one cell between two such
// rows (a cell's next line, a row's label) goes in the table too.
func looseTables(lines []mdLine, taken map[int]bool, h float64) []*mdTable {
	var idx []int
	for i := range lines {
		if !taken[i] {
			idx = append(idx, i)
		}
	}
	mid := func(i int) float64 { return (lines[i].box.Y0 + lines[i].box.Y1) / 2 }
	sort.SliceStable(idx, func(a, b int) bool { return mid(idx[a]) < mid(idx[b]) })
	// Rows: lines side by side, their middles within half a line height.
	var rows [][]int
	for _, i := range idx {
		if n := len(rows); n > 0 && math.Abs(mid(i)-mid(rows[n-1][0])) < 0.5*h {
			rows[n-1] = append(rows[n-1], i)
			continue
		}
		rows = append(rows, []int{i})
	}
	cells := func(row []int) int {
		var bs []Box
		for _, i := range row {
			if !isMark(lines[i].text) { // a bullet set apart from its text is no cell
				bs = append(bs, lines[i].box)
			}
		}
		if len(bs) == 0 {
			return 0
		}
		sort.Slice(bs, func(a, b int) bool { return bs[a].X0 < bs[b].X0 })
		n, end := 1, bs[0].X1
		for _, b := range bs[1:] {
			if b.X0-end >= cellGap*h {
				n++
			}
			end = max(end, b.X1)
		}
		return n
	}
	top := func(row []int) float64 {
		y := math.Inf(1)
		for _, i := range row {
			y = min(y, lines[i].box.Y0)
		}
		return y
	}
	bottom := func(row []int) float64 {
		y := math.Inf(-1)
		for _, i := range row {
			y = max(y, lines[i].box.Y1)
		}
		return y
	}
	var out []*mdTable
	for r := 0; r < len(rows); {
		if cells(rows[r]) < 2 {
			r++
			continue
		}
		end, multi := r+1, 1
		for end < len(rows) && top(rows[end])-bottom(rows[end-1]) <= looseRowGap*h {
			if cells(rows[end]) >= 2 {
				multi++
			} else if end+1 >= len(rows) || cells(rows[end+1]) < 2 || top(rows[end+1])-bottom(rows[end]) > looseRowGap*h {
				break // a row of one cell ends the table unless a row of cells follows
			}
			end++
		}
		if multi >= minLooseRows {
			var in []int
			for _, row := range rows[r:end] {
				in = append(in, row...)
			}
			if wordCount(lines, in) <= maxLooseWords*float64(len(in)) {
				var bs []Box
				for _, i := range in {
					bs = append(bs, lines[i].box)
				}
				if t := (tableRegion{box: union(bs)}).table(lines, h); t != nil && looseLike(lines, t) {
					out = append(out, t)
				}
			}
		}
		r = end
	}
	return out
}

// wordCount counts the words of lines in.
func wordCount(lines []mdLine, in []int) float64 {
	n := 0
	for _, i := range in {
		n += len(strings.Fields(lines[i].text))
	}
	return float64(n)
}

// looseLike reports a table with no rules that is one: most of its cells
// filled (a chart's ticks leave most empty), few of its lines cut by a
// hyphen at their end or starting with a bullet (running text in narrow
// columns, a slide's lists), few rows that are equations, few sentences,
// no cells of three numbers (a chart's ticks).
func looseLike(lines []mdLine, t *mdTable) bool {
	cells, filled := 0, 0
	for _, row := range t.cells {
		for _, c := range row {
			cells++
			if len(c) > 0 {
				filled++
			}
		}
	}
	hyphens, bullets := 0, 0
	for _, i := range t.lines {
		text := lines[i].text
		if strings.HasSuffix(text, "-") && len(text) > 2 {
			if r := []rune(text); unicode.IsLetter(r[len(r)-2]) {
				hyphens++
			}
		}
		if bulletMark.MatchString(text) {
			bullets++
		}
	}
	n := float64(len(t.lines))
	// Displayed equations cut into pieces: rows with "=" or ending with an
	// equation's number. Sentences: cells of seven words or more.
	equations, sentences := 0, 0
	for _, row := range t.cells {
		last, eq := "", false
		for _, c := range row {
			for _, i := range c {
				eq = eq || strings.Contains(lines[i].text, "=")
				last = lines[i].text
				if len(strings.Fields(lines[i].text)) >= 7 {
					sentences++
				}
			}
		}
		if eq || equationNumber.MatchString(strings.TrimSpace(last)) {
			equations++
		}
	}
	return float64(filled) >= minLooseFilled*float64(cells) && float64(hyphens) < 0.1*n && float64(bullets) < 0.15*n &&
		float64(equations) < 0.25*float64(len(t.cells)) && float64(sentences) <= 0.2*float64(filled) && stackedTicks(lines, t.cells) < 2
}

// stackedTicks counts the cells of three numbers or more: a chart's axis,
// its ticks stacked in one cell.
func stackedTicks(lines []mdLine, rows [][][]int) int {
	ticks := 0
	for _, row := range rows {
		for _, c := range row {
			nums := 0
			for _, i := range c {
				for _, w := range strings.Fields(lines[i].text) {
					if number.MatchString(w) {
						nums++
					}
				}
			}
			if nums >= 3 {
				ticks++
			}
		}
	}
	return ticks
}

var number = regexp.MustCompile(`^[-+−]?\d+([.,]\d+)?%?$`)

var equationNumber = regexp.MustCompile(`^[(\[]\d{1,3}[a-z]?[)\]]$`)
