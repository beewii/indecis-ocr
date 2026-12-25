package linedet

import (
	"math"
	"math/rand"
	"slices"
	"testing"
)

func tiny() Config {
	return Config{Stem: 4, StemLat: 2, FPN: 6, DistScale: 4,
		Stages: []Stage{{5, 3, 1, 8}, {6, 3, 1, 8}, {7, 5, 1, 9}, {8, 5, 1, 10}}}
}

// TestBackwardFiniteDifferences checks every parameter's gradient on a
// few weights, for L = <maps, g>.
func TestBackwardFiniteDifferences(t *testing.T) {
	m := New(tiny(), 1)
	r := rand.New(rand.NewSource(2))
	H, W := 64, 96
	ink := make([]float32, H*W)
	for i := range ink {
		ink[i] = r.Float32()
	}
	var tp Tape
	out := m.Forward(&tp, ink, H, W, true)
	if out.S.H != H/2 || out.S.W != W/2 || out.S.C != 3 {
		t.Fatalf("output shape %+v", out.S)
	}
	gOut := make([]float32, len(out.V))
	for i := range gOut {
		gOut[i] = float32(r.NormFloat64())
	}
	g := m.NewGrads()
	m.Backward(&tp, out, gOut, g)
	loss := func() float64 {
		var t2 Tape
		o := m.Forward(&t2, ink, H, W, false)
		var s float64
		for i, v := range o.V {
			s += float64(v) * float64(gOut[i])
		}
		return s
	}
	const h = 1e-2
	for i, p := range m.Params() {
		for _, j := range []int{0, len(p.W) / 2, len(p.W) - 1} {
			v := p.W[j]
			p.W[j] = v + h
			lp := loss()
			p.W[j] = v - h
			lm := loss()
			p.W[j] = v
			fd := (lp - lm) / (2 * h)
			if got := float64(g.G[i][j]); math.Abs(fd-got) > 2e-2*max(1, math.Abs(fd)) {
				t.Errorf("%s[%d]: gradient %.5f, finite difference %.5f", p.Name, j, got, fd)
			}
		}
	}
}

func TestBaseSize(t *testing.T) {
	n := 0
	for _, p := range New(Base(), 1).Params() {
		n += len(p.W)
	}
	// Indra's det.onnx: 90,568 (its batch norms folded into the kernels).
	if n < 85000 || n > 95000 {
		t.Fatalf("%d parameters", n)
	}
	t.Logf("%d parameters", n)
}

// TestForwardReusesBuffers checks that a pass without training gives the maps
// of one that keeps every step, whatever the tape did before, in less memory.
func TestForwardReusesBuffers(t *testing.T) {
	m := New(Base(), 1)
	r := rand.New(rand.NewSource(2))
	size := func(tp *Tape) (n int) {
		for _, x := range tp.pool {
			n += cap(x.V)
		}
		for _, b := range tp.spare {
			n += cap(b)
		}
		return n
	}
	var reused Tape
	for _, s := range [][2]int{{96, 64}, {256, 192}, {64, 128}, {256, 192}} {
		H, W := s[0], s[1]
		ink := make([]float32, H*W)
		for i := range ink {
			ink[i] = r.Float32()
		}
		var kept, fresh Tape
		want := m.Forward(&kept, ink, H, W, true)
		if got := m.Forward(&fresh, ink, H, W, false); got.S != want.S || !slices.Equal(got.V, want.V) {
			t.Errorf("%dx%d: other maps on a new tape", H, W)
		}
		if got := m.Forward(&reused, ink, H, W, false); got.S != want.S || !slices.Equal(got.V, want.V) {
			t.Errorf("%dx%d: other maps on a used tape", H, W)
		}
		if got, all := size(&fresh), size(&kept); got*4 > all {
			t.Errorf("%dx%d: %d values held, %d with training", H, W, got, all)
		}
		// A used tape holds no more than its largest page needs.
		if got := size(&reused); H == 256 && got*4 > size(&kept) {
			t.Errorf("%dx%d: %d values held on a used tape", H, W, got)
		}
	}
	// A tape goes from reading to training and back.
	ink := make([]float32, 64*64)
	for i := range ink {
		ink[i] = r.Float32()
	}
	train := func(tp *Tape) ([]float32, *Grads) {
		out := m.Forward(tp, ink, 64, 64, true)
		dOut := make([]float32, len(out.V))
		for i := range dOut {
			dOut[i] = float32(i%5) - 2
		}
		g := m.NewGrads()
		m.Backward(tp, out, dOut, g)
		return slices.Clone(out.V), g
	}
	want, wantG := train(new(Tape))
	got, gotG := train(&reused)
	if !slices.Equal(got, want) {
		t.Error("other maps when training after a page")
	}
	for i, p := range m.Params() {
		if !slices.Equal(gotG.of(p), wantG.of(p)) {
			t.Errorf("parameter %d: other gradient when training after a page", i)
		}
	}
	if got := m.Forward(&reused, ink, 64, 64, false); !slices.Equal(got.V, want) {
		t.Error("other maps after a training pass")
	}
}
