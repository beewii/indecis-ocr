package ocr

import (
	"image"
	"sort"
)

// The rules of a page image.
const (
	ruleInk       = 140       // grey level below which a pixel is ink
	minRuleAcross = 1.0 / 30  // the shortest rule across, × the page's width
	minRuleDown   = 1.0 / 60  // the shortest rule down, × the page's height
	maxRuleThick  = 1.0 / 300 // the thickest rule, × the page's longer side (thicker: a bar, a picture)
)

// FindRules finds the rules drawn on a page image, a table's borders: runs
// of ink across or down, long and thin. Thick runs (bars, the dark parts
// of pictures) are left out.
func FindRules(page *image.Gray) []Box {
	r := page.Rect
	w, h := r.Dx(), r.Dy()
	thick := max(3, int(maxRuleThick*float64(max(w, h))))
	at := func(x, y int) bool { return page.Pix[y*page.Stride+x] < ruleInk }
	across := runs(w, h, int(minRuleAcross*float64(w)), thick, at)
	down := runs(h, w, int(minRuleDown*float64(h)), thick, func(y, x int) bool { return at(x, y) })
	out := make([]Box, 0, len(across)+len(down))
	ox, oy := float64(r.Min.X), float64(r.Min.Y)
	for _, b := range across {
		out = append(out, Box{b.X0 + ox, b.Y0 + oy, b.X1 + ox, b.Y1 + oy})
	}
	for _, b := range down {
		out = append(out, Box{b.Y0 + ox, b.X0 + oy, b.Y1 + ox, b.X1 + oy}) // back from the transposed page
	}
	return out
}

// runs finds the runs of ink along rows (of n pixels, m rows) at least
// minLen long, and joins those of adjacent rows that cover each other into
// rules at most thick rows thick.
func runs(n, m, minLen, thick int, ink func(i, row int) bool) []Box {
	type seg struct {
		x0, x1, y0, y1 int
	}
	var open, done []seg
	for y := 0; y < m; y++ {
		var cur [][2]int
		for x := 0; x < n; {
			if !ink(x, y) {
				x++
				continue
			}
			s := x
			// A gap of a pixel or two (a scan's broken line) goes on.
			for x < n && (ink(x, y) || x+2 < n && (ink(x+1, y) || ink(x+2, y))) {
				x++
			}
			if x-s >= minLen {
				cur = append(cur, [2]int{s, x})
			}
		}
		var next []seg
		used := make([]bool, len(cur))
		for _, o := range open {
			grown := false
			for k, c := range cur {
				ov := min(o.x1, c[1]) - max(o.x0, c[0])
				if !used[k] && ov >= (max(o.x1-o.x0, c[1]-c[0])*8)/10 {
					o.x0, o.x1, o.y1 = min(o.x0, c[0]), max(o.x1, c[1]), y+1
					used[k], grown = true, true
					break
				}
			}
			if grown {
				next = append(next, o)
			} else {
				done = append(done, o)
			}
		}
		for k, c := range cur {
			if !used[k] {
				next = append(next, seg{x0: c[0], x1: c[1], y0: y, y1: y + 1})
			}
		}
		open = next
	}
	done = append(done, open...)
	var out []Box
	// Along a rule, the rows just above and below are mostly paper: else
	// the run is a slice of something thicker (bold letters, a picture).
	inkShare := func(row, x0, x1 int) float64 {
		if row < 0 || row >= m {
			return 0
		}
		n := 0
		for x := x0; x < x1; x++ {
			if ink(x, row) {
				n++
			}
		}
		return float64(n) / float64(max(1, x1-x0))
	}
	for _, s := range done {
		if s.y1-s.y0 <= thick && inkShare(s.y0-2, s.x0, s.x1) < 0.5 && inkShare(s.y1+1, s.x0, s.x1) < 0.5 {
			out = append(out, Box{float64(s.x0), float64(s.y0), float64(s.x1), float64(s.y1)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Y0 < out[j].Y0 })
	return out
}
