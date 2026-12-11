package ocr

import (
	"math"
	"math/rand"
)

// AugmentSource distorts the lines of a source as hands vary: the same
// words slanted, stretched, written up or down a slope, on a wavy baseline,
// with a finer or a broader stroke. A few thousand real handwritten lines
// are a few hundred hands, which a recognizer learns by heart; distorted,
// each line comes back as another hand's.
type AugmentSource struct {
	src   LineSource
	share float64
	rng   *rand.Rand
	tmp   []float32
}

// NewAugmentSource distorts a share of src's lines (0 to 1), the others
// pass as they are: none below 0 or for a share that is not a number, all
// above 1.
func NewAugmentSource(src LineSource, share float64, seed int64) *AugmentSource {
	return &AugmentSource{src: src, share: share, rng: rand.New(rand.NewSource(seed))}
}

// Next returns the next line of the source, distorted or not.
func (a *AugmentSource) Next() (ShardLine, error) {
	l, err := a.src.Next()
	if err != nil || l.W <= 0 || l.Rows <= 0 || len(l.Ink) != l.W*l.Rows || !(a.rng.Float64() < a.share) {
		return l, err
	}
	l.Ink, l.W = distort(l.Ink, l.W, l.Rows, drawDistortion(a.rng), &a.tmp)
	return l, nil
}

// distortion is one way of writing a line otherwise. Lengths are in line
// heights (a third of the window read).
type distortion struct {
	slant   float64 // letters leaning: x shift per row, to the right going up
	stretch float64 // letters wider (above 1) or narrower
	tall    float64 // letters taller (above 1) or shorter, about the line's middle
	slope   float64 // the line going down (positive) or up, in rows per column
	wave    float64 // amplitude of the baseline's wave
	period  float64 // its length
	phase   float64
	squeeze float64 // the pace changing along the line: depth of the change, 0 to 1
	sqPer   float64 // its length
	sqPhase float64
	weight  float64 // stroke broader (positive, up to 1) or finer (negative)
}

func drawDistortion(r *rand.Rand) distortion {
	u := func(lo, hi float64) float64 { return lo + (hi-lo)*r.Float64() }
	d := distortion{
		slant:   u(-0.35, 0.35),
		stretch: u(0.8, 1.25),
		tall:    u(0.85, 1.15),
		slope:   u(-0.03, 0.03),
		period:  u(4, 14),
		phase:   u(0, 2*math.Pi),
		sqPer:   u(5, 16),
		sqPhase: u(0, 2*math.Pi),
	}
	// A level line and an even pace half of the time: both stay the
	// commonest.
	if r.Intn(2) == 0 {
		d.wave = u(0, 0.1)
	}
	if r.Intn(2) == 0 {
		d.squeeze = u(0, 0.25)
	}
	if r.Intn(2) == 0 {
		d.weight = u(-0.6, 1) // a fine stroke thinned whole would break
	}
	return d
}

// distort draws the ink map [rows, w] again under d, at its new width.
// Paper comes in from outside the map.
func distort(ink []float32, w, rows int, d distortion, tmp *[]float32) ([]float32, int) {
	h := float64(rows) / 3 // the line's height
	cy := float64(rows-1) / 2
	nw := max(1, int(float64(w)*d.stretch+0.5))
	out := make([]float32, rows*nw)
	sq := d.sqPer * h
	// A long line's ends stay within half a line height of its middle:
	// further, they would leave the map and their letters with them.
	slope := max(-h/float64(nw), min(h/float64(nw), d.slope))
	for x := range nw {
		fx := float64(x)
		// The source column: the stretch undone, the pace changed by a
		// wave gentler than the stretch, so that columns keep their order.
		// The wave dies out over a sixth of its period at each end, where
		// it would push the line's first or last letters out of the map:
		// short enough to leave short lines their pace, long enough for
		// the columns to keep their order.
		ends := min(1, 6*fx/sq, 6*(float64(nw-1)-fx)/sq)
		sx := fx/d.stretch + ends*d.squeeze*sq/(2*math.Pi)*math.Sin(2*math.Pi*fx/sq+d.sqPhase)
		dy := slope*(fx-float64(nw)/2) + d.wave*h*math.Sin(2*math.Pi*fx/(d.period*h)+d.phase)
		for y := range rows {
			ry := float64(y) - cy - dy
			out[y*nw+x] = bilinear(ink, w, rows, sx+d.slant*ry, cy+ry/d.tall)
		}
	}
	if d.weight != 0 {
		stroke(out, nw, rows, float32(d.weight), tmp)
	}
	return out, nw
}

// bilinear reads the map at (x, y), paper outside.
func bilinear(ink []float32, w, rows int, x, y float64) float32 {
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	if x0 < -1 || y0 < -1 || x0 >= w || y0 >= rows {
		return 0
	}
	fx, fy := float32(x-float64(x0)), float32(y-float64(y0))
	at := func(xi, yi int) float32 {
		if xi < 0 || yi < 0 || xi >= w || yi >= rows {
			return 0
		}
		return ink[yi*w+xi]
	}
	top := at(x0, y0)*(1-fx) + at(x0+1, y0)*fx
	bot := at(x0, y0+1)*(1-fx) + at(x0+1, y0+1)*fx
	return top*(1-fy) + bot*fy
}

// stroke broadens the ink (k > 0: towards the darkest of each pixel's
// neighbours) or thins it (k < 0: towards the lightest), by |k|.
func stroke(ink []float32, w, rows int, k float32, tmp *[]float32) {
	*tmp = grow(*tmp, len(ink))
	src := *tmp
	copy(src, ink)
	broad := k > 0
	if !broad {
		k = -k
	}
	for y := range rows {
		for x := range w {
			v := src[y*w+x]
			e := v
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					xi, yi := x+dx, y+dy
					var n float32 // paper outside
					if xi >= 0 && yi >= 0 && xi < w && yi < rows {
						n = src[yi*w+xi]
					}
					if broad == (n > e) {
						e = n
					}
				}
			}
			ink[y*w+x] = v + k*(e-v)
		}
	}
}
