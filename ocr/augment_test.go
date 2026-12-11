package ocr

import (
	"math"
	"math/rand"
	"testing"
)

// testLine is a map of rows x w with a bar of ink in its middle band.
func testLine(w, rows int) []float32 {
	ink := make([]float32, w*rows)
	for y := rows/3 + 4; y < 2*rows/3-4; y++ {
		for x := 10; x < w-10; x++ {
			if x/6%2 == 0 {
				ink[y*w+x] = 1
			}
		}
	}
	return ink
}

func TestDistortIdentity(t *testing.T) {
	w, rows := 120, 96
	ink := testLine(w, rows)
	var tmp []float32
	out, nw := distort(ink, w, rows, distortion{stretch: 1, tall: 1, period: 8, sqPer: 8}, &tmp)
	if nw != w {
		t.Fatalf("width %d, want %d", nw, w)
	}
	for i := range ink {
		if math.Abs(float64(out[i]-ink[i])) > 1e-5 {
			t.Fatalf("pixel %d: %v, want %v", i, out[i], ink[i])
		}
	}
}

func TestDistortKeepsInk(t *testing.T) {
	w, rows := 200, 96
	ink := testLine(w, rows)
	sum := func(a []float32) (s float64) {
		for _, v := range a {
			s += float64(v)
		}
		return
	}
	var tmp []float32
	r := rand.New(rand.NewSource(3))
	for range 50 {
		d := drawDistortion(r)
		d.weight = 0
		out, nw := distort(ink, w, rows, d, &tmp)
		if want := int(float64(w)*d.stretch + 0.5); nw != want || len(out) != nw*rows {
			t.Fatalf("width %d (%d values), want %d", nw, len(out), want)
		}
		// The ink follows the letters' width and height; a little leaves
		// the map at its ends.
		if got, want := sum(out), sum(ink)*d.stretch*d.tall; got < 0.8*want || got > 1.2*want {
			t.Fatalf("ink %v, want about %v (%+v)", got, want, d)
		}
		for _, v := range out {
			if v < 0 || v > 1.0001 {
				t.Fatalf("ink value %v", v)
			}
		}
	}
}

// A long line keeps its ends whatever its slope.
func TestDistortLongLine(t *testing.T) {
	w, rows := 4000, 96
	ink := make([]float32, w*rows)
	for y := 32; y < 64; y++ {
		for x := range w {
			ink[y*w+x] = 1
		}
	}
	for _, s := range []float64{-0.03, 0.03} {
		d := distortion{stretch: 1, tall: 1, slope: s, period: 1, sqPer: 1}
		out, nw := distort(ink, w, rows, d, new([]float32))
		for _, x := range []int{0, nw - 1} {
			var col float64
			for y := range rows {
				col += float64(out[y*nw+x])
			}
			if col < 31 {
				t.Fatalf("slope %v: column %d holds %v of 32 rows of ink", s, x, col)
			}
		}
	}
}

// An uneven pace keeps the line's first and last columns, and the order
// of all of them.
func TestDistortPaceKeepsEnds(t *testing.T) {
	rows := 96
	for _, w := range []int{40, 300, 1500} {
		// Each column holds its own number of rows of ink, growing: the
		// columns read back tell which source column they came from.
		ink := make([]float32, w*rows)
		for x := range w {
			for y := range 1 + x*(rows-1)/(w-1) {
				ink[y*w+x] = 1
			}
		}
		for _, phase := range []float64{0, math.Pi / 2, math.Pi, 3 * math.Pi / 2} {
			for _, per := range []float64{5, 16} {
				d := distortion{stretch: 1, tall: 1, period: 1, squeeze: 0.25, sqPer: per, sqPhase: phase}
				out, nw := distort(ink, w, rows, d, new([]float32))
				col := func(x int) (s float64) {
					for y := range rows {
						s += float64(out[y*nw+x])
					}
					return
				}
				// The pace does change between the ends: some column
				// comes from another than its own.
				var moved float64
				for x := range nw {
					moved = max(moved, math.Abs(col(x)-float64(1+x*(rows-1)/(w-1))))
				}
				if w >= 300 && moved < 0.5 {
					t.Fatalf("width %d, period %v, phase %v: no column moved", w, per, phase)
				}
				if first, last := col(0), col(nw-1); math.Abs(first-1) > 0.01 || math.Abs(last-float64(rows)) > 0.01 {
					t.Fatalf("width %d, period %v, phase %v: ends hold %v and %v rows of ink, want 1 and %d", w, per, phase, first, last, rows)
				}
				for x := 1; x < nw; x++ {
					if col(x) < col(x-1)-1e-3 {
						t.Fatalf("width %d, period %v, phase %v: column %d comes before column %d", w, per, phase, x, x-1)
					}
				}
			}
		}
	}
}

func TestStroke(t *testing.T) {
	w, rows := 60, 96
	ink := testLine(w, rows)
	sum := func(a []float32) (s float64) {
		for _, v := range a {
			s += float64(v)
		}
		return
	}
	var tmp []float32
	broad := append([]float32(nil), ink...)
	stroke(broad, w, rows, 1, &tmp)
	fine := append([]float32(nil), ink...)
	stroke(fine, w, rows, -0.5, &tmp)
	if !(sum(fine) < sum(ink) && sum(ink) < sum(broad)) {
		t.Fatalf("ink fine %v, as is %v, broad %v", sum(fine), sum(ink), sum(broad))
	}
}

func TestAugmentSource(t *testing.T) {
	lines := []ShardLine{{Text: "a", W: 120, Rows: 96, Ink: testLine(120, 96)}}
	read := func(share float64, seed int64) []ShardLine {
		a := NewAugmentSource(NewMemorySource(lines, 1), share, seed)
		var out []ShardLine
		for range 20 {
			l, err := a.Next()
			if err != nil {
				t.Fatal(err)
			}
			if len(l.Ink) != l.W*l.Rows || l.Text != "a" {
				t.Fatalf("line of %d values for %d x %d, text %q", len(l.Ink), l.W, l.Rows, l.Text)
			}
			out = append(out, l)
		}
		return out
	}
	for _, l := range read(0, 1) {
		if l.W != 120 {
			t.Fatalf("share 0: width %d", l.W)
		}
	}
	a, b := read(1, 7), read(1, 7)
	changed := false
	for i := range a {
		if a[i].W != b[i].W {
			t.Fatalf("line %d: widths %d and %d from one seed", i, a[i].W, b[i].W)
		}
		changed = changed || a[i].W != 120
	}
	if !changed {
		t.Fatal("share 1: no line changed")
	}
	// The source's own line is left as it was.
	for i, v := range testLine(120, 96) {
		if lines[0].Ink[i] != v {
			t.Fatal("the source's line was written over")
		}
	}
}
