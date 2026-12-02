package ocr

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// A mdTable is a table found on a page from its rules: the page's lines
// it holds, cell by cell.
type mdTable struct {
	box   Box
	lines []int        // the page's lines in it
	cells [][][]int    // by row and column, the lines of each cell
	ruled bool         // its columns are drawn
	cols  []float64    // the left edges of its columns
	spans [][2]float64 // the text of its columns, from its leftmost to its rightmost
}

// Thresholds of the tables.
const (
	ruleAspect   = 4    // a rule is this many times longer than thick
	ruleTouch    = 0.25 // rules this close, in line heights, touch
	minRuleSpan  = 8    // the shortest rule of a table drawn with rules across only, in line heights
	ruleOverlap  = 0.8  // rules across that open and close a table cover each other this much
	maxRuleGap   = 40   // the most space between two rules across of one table, in line heights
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
// cell's next line joined to the row above. h is the height of a line;
// sp the page's spacing (the blanks that set columns apart).
func findTables(lines []mdLine, rules []Box, h float64, sp spacing) []*mdTable {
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
		if t := r.table(lines, h, sp); t != nil {
			out = append(out, t)
			for _, i := range t.lines {
				inTable[i] = true
			}
		}
	}
	out = append(out, looseTables(lines, inTable, h, sp)...)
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
func (r tableRegion) table(lines []mdLine, h float64, sp spacing) *mdTable {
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
		cols = cellColumns(lines, in, b, h, sp)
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
	// row of one line across most of it, at either end. Lines side by
	// side in two columns drawn apart are two cells.
	pieceGap := min(h, sp.blank(cellScale))
	// Row ri's cells, two or more, a column gap apart at least, each over
	// or under its column's text in another row: a row of the table, not a
	// caption cut in pieces (at a space between its words).
	aligned := func(ri int) bool {
		var bs []Box
		for _, c := range rows[ri] {
			for _, i := range c {
				bs = append(bs, lines[i].box)
			}
		}
		sort.Slice(bs, func(i, j int) bool { return bs[i].X0 < bs[j].X0 })
		for k := 1; k < len(bs); k++ {
			if bs[k].X0-bs[k-1].X1 < sp.blank(1) {
				return false
			}
		}
		n := 0
		for k, c := range rows[ri] {
			if len(c) == 0 {
				continue
			}
			n++
			found := false
			for rj, other := range rows {
				if rj == ri {
					continue
				}
				for _, i := range c {
					for _, j := range other[k] {
						a, e := lines[i].box, lines[j].box
						found = found || min(a.X1, e.X1) > max(a.X0, e.X0)
					}
				}
			}
			if !found {
				return false
			}
		}
		return n >= 2
	}
	spanning := func(ri int) bool {
		row := rows[ri]
		if aligned(ri) {
			return false
		}
		var bs []Box
		for _, c := range row {
			for _, i := range c {
				bs = append(bs, lines[i].box)
			}
		}
		if len(bs) == 0 || len(bs) > 3 {
			return false
		}
		if t.ruled {
			for k, c := range row {
				for _, d := range row[k+1:] {
					for _, i := range c {
						for _, j := range d {
							a, e := lines[i].box, lines[j].box
							if math.Abs((a.Y0+a.Y1)/2-(e.Y0+e.Y1)/2) < 0.5*h {
								return false
							}
						}
					}
				}
			}
		}
		// Pieces of a line (the detector cuts at wide gaps) taken together;
		// further apart than the column gap allows, cells.
		sort.Slice(bs, func(i, j int) bool { return bs[i].X0 < bs[j].X0 })
		x0, x1 := bs[0].X0, bs[0].X1
		for _, l := range bs[1:] {
			if l.X0-x1 > pieceGap {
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
	for len(rows) > 0 && (spanning(0) || single(rows[0])) {
		rows = rows[1:]
	}
	for len(rows) > 0 && spanning(len(rows)-1) {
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
	// Cells of ticks: a chart's axes, unless they are few among many (a
	// code's groups stepping evenly by chance).
	ticks := stackedTicks(lines, rows)
	if prose(lines, rows) || crowded(rows) && (!t.ruled || numeric(lines, t.lines)) || numeric(lines, t.lines) && ticks >= 2 && 10*ticks >= filled {
		return nil
	}
	t.cells = rows
	t.cols = cols
	t.spans = columnSpans(lines, rows, len(cols))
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
func cellColumns(lines []mdLine, in []int, b Box, h float64, sp spacing) []float64 {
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
	// A column starts where the blank before it, a few lines across it
	// allowed, is blankest last: the longest cells of a column set right
	// reach into that blank, and start the column.
	few := len(in) / 10
	cols := []float64{x0 + float64(left)}
	run, least, edge := 0, 0, 0
	blank := max(1, int(sp.blank(1)))
	for x := left; x < n; x++ {
		if cover[x] <= few {
			if run == 0 || cover[x] < least {
				least = cover[x]
			}
			if cover[x] == least {
				edge = x + 1
			}
			run++
			continue
		}
		if run >= blank && x-run > left {
			cols = append(cols, x0+float64(edge))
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
		if !ok {
			out = append(out, byHeight(lines, row, h)...)
			continue
		}
		if k < 2 {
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
			out = append(out, byHeight(lines, row, h)...)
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

// byHeight splits a row between two rules into rows of text, by the
// height of its lines, when most of its cells hold three lines or more:
// rows the table draws no rule between, read on an image (a line lost, or
// cut in two, leaves the cells unequal). A row of a few lines (a cell's
// text wrapped) stays whole.
func byHeight(lines []mdLine, row [][]int, h float64) [][][]int {
	counts := map[int]int{}
	cells := 0
	var in []int
	for _, c := range row {
		if len(c) > 0 {
			counts[len(c)]++
			cells++
			in = append(in, c...)
		}
	}
	many := 0
	for n, k := range counts {
		if n >= 3 {
			many += k
		}
	}
	if 2*many <= cells {
		return [][][]int{row}
	}
	col := make(map[int]int, len(in))
	for c, ls := range row {
		for _, i := range ls {
			col[i] = c
		}
	}
	mid := func(i int) float64 { return (lines[i].box.Y0 + lines[i].box.Y1) / 2 }
	sort.Slice(in, func(a, b int) bool { return mid(in[a]) < mid(in[b]) })
	var out [][][]int
	top := math.Inf(-1)
	for _, i := range in {
		if mid(i)-top > 0.6*h {
			out = append(out, make([][]int, len(row)))
			top = mid(i)
		}
		r := out[len(out)-1]
		r[col[i]] = append(r[col[i]], i)
	}
	// A cell's pieces (the detector cuts a line at wide gaps) left to
	// right.
	for _, r := range out {
		for _, c := range r {
			sort.Slice(c, func(a, b int) bool { return lines[c[a]].box.X0 < lines[c[b]].box.X0 })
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
	evenRowGap     = 3.5 // as much, rows set at even steps (a line's height, with the type, changes)
	maxLooseWords  = 5.0 // the most words a cell holds on average (more: columns of running text)
	minLooseFilled = 0.6 // the least share of its cells holding text
)

// looseTables finds the tables drawn with no rules, among the lines not
// taken: runs of rows of two cells or more, their cells cellScale column
// gaps apart,
// one under the other, whose cells hold a few words each (columns of
// running text side by side hold more). A row of one cell between two such
// rows (a cell's next line, a row's label) goes in the table too.
func looseTables(lines []mdLine, taken map[int]bool, h float64, sp spacing) []*mdTable {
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
	blank := sp.blank(cellScale)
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
			if b.X0-end >= blank {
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
	// Row k close enough to the row before: looseRowGap apart, or
	// evenRowGap at the same step as the row before or after.
	step := func(k int) float64 {
		if k <= 0 || k >= len(rows) {
			return math.Inf(1)
		}
		return mid(rows[k][0]) - mid(rows[k-1][0])
	}
	near := func(k int) bool {
		gap := top(rows[k]) - bottom(rows[k-1])
		if gap <= looseRowGap*h {
			return true
		}
		return gap <= evenRowGap*h && (math.Abs(step(k)-step(k-1)) < 0.25*h || math.Abs(step(k)-step(k+1)) < 0.25*h)
	}
	var out []*mdTable
	for r := 0; r < len(rows); {
		if cells(rows[r]) < 2 {
			r++
			continue
		}
		end, multi := r+1, 1
		for end < len(rows) && near(end) {
			if cells(rows[end]) >= 2 {
				multi++
			} else if end+1 >= len(rows) || cells(rows[end+1]) < 2 || !near(end+1) {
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
				if t := (tableRegion{box: union(bs)}).table(lines, h, sp); t != nil && looseLike(lines, t) {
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
// few cells of three numbers (a chart's ticks).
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
		float64(equations) < 0.25*float64(len(t.cells)) && float64(sentences) <= 0.2*float64(filled) && (stackedTicks(lines, t.cells) < 2 || 10*stackedTicks(lines, t.cells) < filled)
}

// stackedTicks counts the cells of three numbers or more: a chart's axis,
// its ticks stacked in one cell. A number in groups of three digits (a
// code, an amount: 4 800 010) is one, unless its groups step evenly (0
// 200 400: ticks); its groups read apart, side by side (a detector cuts a
// line at wide spaces), are put together first.
func stackedTicks(lines []mdLine, rows [][][]int) int {
	ticks := 0
	for _, row := range rows {
		for _, c := range row {
			nums := 0
			for _, text := range textRows(lines, c) {
				if groupedNumber.MatchString(text) && !evenSteps(strings.Fields(text)) {
					nums++
					continue
				}
				for _, w := range strings.Fields(text) {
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

// groupedNumber is a number written in groups of three digits.
var groupedNumber = regexp.MustCompile(`^[-+−]?\d{1,3}( \d{3})+([.,]\d+)?$`)

// evenSteps reports three numbers or more, each as far from the last.
func evenSteps(ws []string) bool {
	if len(ws) < 3 {
		return false
	}
	var ns []int
	for _, w := range ws {
		n, err := strconv.Atoi(strings.TrimLeft(w, "+-−"))
		if err != nil {
			return false
		}
		ns = append(ns, n)
	}
	for k := 2; k < len(ns); k++ {
		if ns[k]-ns[k-1] != ns[1]-ns[0] {
			return false
		}
	}
	return true
}

var equationNumber = regexp.MustCompile(`^[(\[]\d{1,3}[a-z]?[)\]]$`)

// carriedRows lays out the lines at the top of a page, not taken in its
// tables, in the columns of the table that ends the page before (c, in
// page widths; the page width wide): the last rows of the table, too few
// to make one on their own. Rows of two cells or more, each line within one
// column, from the top, one under the other; nil when none.
func carriedRows(lines []mdLine, taken map[int]bool, c *carry, width, h float64) *mdTable {
	if c == nil || len(c.cols) < 2 || len(c.spans) != len(c.cols) {
		return nil
	}
	xs := make([]float64, len(c.cols))
	spans := make([][2]float64, len(c.cols))
	for k := range c.cols {
		xs[k] = c.cols[k] * width
		spans[k] = [2]float64{c.spans[k][0] * width, c.spans[k][1] * width}
	}
	var idx []int
	for i := range lines {
		if !taken[i] {
			idx = append(idx, i)
		}
	}
	mid := func(i int) float64 { return (lines[i].box.Y0 + lines[i].box.Y1) / 2 }
	sort.SliceStable(idx, func(a, b int) bool { return mid(idx[a]) < mid(idx[b]) })
	// The lines above the first taken one only: the top of the page.
	top := math.Inf(1)
	for i := range taken {
		top = min(top, lines[i].box.Y0)
	}
	var rows [][]int
	for _, i := range idx {
		if lines[i].box.Y1 > top+0.25*h {
			break
		}
		if n := len(rows); n > 0 && math.Abs(mid(i)-mid(rows[n-1][0])) < 0.5*h {
			rows[n-1] = append(rows[n-1], i)
			continue
		}
		rows = append(rows, []int{i})
	}
	colOf := func(b Box) int { return spanCol(xs, spans, b, h) }
	t := &mdTable{cols: xs}
	bottom := math.Inf(-1)
	for _, row := range rows {
		cells := make([][]int, len(xs))
		filled := 0
		for _, i := range row {
			k := colOf(lines[i].box)
			if k < 0 || lines[i].box.X0 < xs[0]-2*h {
				filled = -1
				break
			}
			if len(cells[k]) == 0 {
				filled++
			}
			cells[k] = append(cells[k], i)
		}
		y0 := math.Inf(1)
		for _, i := range row {
			y0 = min(y0, lines[i].box.Y0)
		}
		// Rows a line apart, or as far apart as the table's on the
		// page before.
		if filled < 2 || !math.IsInf(bottom, -1) && y0-bottom > max(2*h, 1.25*c.blank*width) {
			break
		}
		for _, i := range row {
			bottom = max(bottom, lines[i].box.Y1)
			t.lines = append(t.lines, i)
		}
		t.cells = append(t.cells, cells)
	}
	if len(t.cells) == 0 {
		return nil
	}
	sort.Ints(t.lines)
	// Its columns' text, the page before's with its own: the table may
	// go on over the next page too.
	t.spans = columnSpans(lines, t.cells, len(xs))
	for k, s := range spans {
		if t.spans[k] == ([2]float64{}) {
			t.spans[k] = s
		} else if s != ([2]float64{}) {
			t.spans[k] = [2]float64{min(s[0], t.spans[k][0]), max(s[1], t.spans[k][1])}
		}
	}
	return t
}

// joinTables joins a table that ends a page to the one that starts the
// next, when their columns are the same: as many, each cell of the next
// in the column of the first's of its rank, by the text it overlaps
// (spanCol: the edges of columns found from their blanks move with the
// rows on each page) or by its middle (a ruled table's text may overlap
// the next column's, its cells set right and left).
// One table over pages. The next page's
// header, the same as the first's, goes. Notes and figures between them
// go after. On the next page, the rows laid out in the table's columns
// (carriedRows) and a table under them join too: one block more on that
// page at most, another table under them is a table of its own.
func joinTables(blocks []*block) []*block {
	same := func(a, b *block) bool {
		if len(a.cols) != len(b.cols) || len(a.cols) < 2 || len(a.spans) != len(a.cols) {
			return false
		}
		xs := make([]float64, len(a.cols))
		spans := make([][2]float64, len(a.cols))
		for k := range a.cols {
			xs[k] = a.cols[k] * b.width
			spans[k] = [2]float64{a.spans[k][0] * b.width, a.spans[k][1] * b.width}
		}
		for _, row := range b.cells {
			for k, c := range row {
				for _, l := range c {
					m := (l.box.X0 + l.box.X1) / 2
					if spanCol(xs, spans, l.box, l.box.Y1-l.box.Y0) != k && firstCol(xs, m, 0) != k {
						return false
					}
				}
			}
		}
		return true
	}
	rowText := func(row [][]mdLine) string {
		var parts []string
		for _, c := range row {
			var ws []string
			for _, l := range c {
				ws = append(ws, l.text)
			}
			parts = append(parts, strings.Join(ws, " "))
		}
		return strings.Join(parts, "|")
	}
	var out []*block
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		out = append(out, b)
		if b.kind != tableBlock {
			continue
		}
		under := false // a block of the page the table went on to may join it
		for {
			j := i + 1
			for j < len(blocks) && (blocks[j].kind == noteBlock || blocks[j].kind == figureBlock) {
				j++
			}
			if j >= len(blocks) || blocks[j].kind != tableBlock || blocks[j].page != b.page+1 && blocks[j].page != b.page || !same(b, blocks[j]) {
				break
			}
			n := blocks[j]
			if n.page == b.page && !under {
				break
			}
			under = n.page != b.page
			rows := n.cells
			if len(rows) > 0 && len(b.cells) > 0 && rowText(rows[0]) == rowText(b.cells[0]) {
				rows = rows[1:]
			}
			b.cells = append(b.cells, rows...)
			b.lines = append(b.lines, n.lines...)
			for k := range b.spans {
				switch {
				case k >= len(n.spans) || n.spans[k] == ([2]float64{}):
				case b.spans[k] == ([2]float64{}): // empty on the pages before
					b.spans[k] = n.spans[k]
				default:
					b.spans[k] = [2]float64{min(b.spans[k][0], n.spans[k][0]), max(b.spans[k][1], n.spans[k][1])}
				}
			}
			b.page = n.page
			out = append(out, blocks[i+1:j]...)
			i = j
		}
	}
	return out
}

// columnSpans are the text of a table's columns (rows of cells of lines,
// n columns), each from its leftmost line to its rightmost.
func columnSpans(lines []mdLine, rows [][][]int, n int) [][2]float64 {
	spans := make([][2]float64, n)
	for k := range spans {
		spans[k] = [2]float64{math.Inf(1), math.Inf(-1)}
	}
	for _, row := range rows {
		for k, c := range row {
			for _, i := range c {
				spans[k][0], spans[k][1] = min(spans[k][0], lines[i].box.X0), max(spans[k][1], lines[i].box.X1)
			}
		}
	}
	for k := range spans {
		if math.IsInf(spans[k][0], 1) {
			spans[k] = [2]float64{}
		}
	}
	return spans
}

// A carry is the table that ends a page, which may go on over the next:
// its columns' left edges and text, and the blank between its rows (the
// median, 0 for a table of one row), in page widths.
type carry struct {
	cols  []float64
	spans [][2]float64
	blank float64
}

// rowBlank is the median blank between the rows of a table's cells, in
// their lines' unit: 0 for a table of one row.
func rowBlank(cells [][][]mdLine) float64 {
	var gaps []float64
	last := math.NaN()
	for _, row := range cells {
		y0, y1 := math.Inf(1), math.Inf(-1)
		for _, c := range row {
			for _, l := range c {
				y0, y1 = min(y0, l.box.Y0), max(y1, l.box.Y1)
			}
		}
		if math.IsInf(y0, 1) {
			continue
		}
		if !math.IsNaN(last) && y0 > last {
			gaps = append(gaps, y0-last)
		}
		last = y1
	}
	if len(gaps) == 0 {
		return 0
	}
	sort.Float64s(gaps)
	return gaps[len(gaps)/2]
}

// spanCol is the column of a table (xs its columns' left edges, spans
// their text) a line (box b, h a line's height) goes in: the column whose
// text it overlaps most (a column set right reaches as far left as its
// longest cell, maybe longer on another page), or by its middle when it
// overlaps none; -1 when it overlaps two well, two cells read as one.
func spanCol(xs []float64, spans [][2]float64, b Box, h float64) int {
	best, second, k := 0.0, 0.0, -1
	for c, s := range spans {
		ov := min(b.X1, s[1]) - max(b.X0, s[0])
		switch {
		case ov > best:
			best, second, k = ov, best, c
		case ov > second:
			second = ov
		}
	}
	if second > max(0.5*h, 0.25*(b.X1-b.X0)) {
		return -1
	}
	if k < 0 {
		return firstCol(xs, (b.X0+b.X1)/2, 0)
	}
	return k
}

// textRows are the texts of the lines in (a cell's), those side by side
// (their middles half a line apart at most) joined left to right.
func textRows(lines []mdLine, in []int) []string {
	ls := append([]int(nil), in...)
	mid := func(i int) float64 { return (lines[i].box.Y0 + lines[i].box.Y1) / 2 }
	sort.Slice(ls, func(a, b int) bool { return mid(ls[a]) < mid(ls[b]) })
	var out []string
	var row []int
	flush := func() {
		if len(row) == 0 {
			return
		}
		sort.Slice(row, func(a, b int) bool { return lines[row[a]].box.X0 < lines[row[b]].box.X0 })
		var ws []string
		for _, i := range row {
			ws = append(ws, strings.TrimSpace(lines[i].text))
		}
		out = append(out, strings.Join(ws, " "))
		row = row[:0]
	}
	for _, i := range ls {
		if len(row) > 0 {
			h := lines[row[0]].box.Y1 - lines[row[0]].box.Y0
			if mid(i)-mid(row[0]) > 0.5*h {
				flush()
			}
		}
		row = append(row, i)
	}
	flush()
	return out
}
