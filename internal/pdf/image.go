package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
)

// An Image is a picture a page draws: where, and the stream that holds it.
type Image struct {
	X0, Y0, X1, Y1 float64 // its box on the page as shown: points, origin top left
	Key            string  // the same for every drawing of one image of the file
	f              *File
	s              *Stream
	// How its rows and columns run on the page as shown: transposed (its
	// rows run down the page), then mirrored across and down.
	transpose, flipX, flipY bool
}

// ErrImageFormat is the error of an image coded in a format not read here:
// JPEG 2000, JBIG2, CCITT fax, or a colour space other than gray, RGB,
// CMYK, indexed and separation.
var ErrImageFormat = errors.New("pdf: image format not read")

const (
	maxImages      = 2000
	maxImagePixels = 50_000_000
)

// image keeps the image s, drawn in the unit square of the current
// transformation; entry is its entry in the resources (a reference: its key).
func (in *interp) image(s *Stream, entry any) {
	if len(in.images) >= maxImages {
		return
	}
	// The image's first row is at the top of the unit square.
	o, right, down := in.point(0, 1), in.point(1, 1), in.point(0, 0)
	far := in.point(1, 0)
	im := Image{
		X0: min(o[0], right[0], down[0], far[0]), Y0: min(o[1], right[1], down[1], far[1]),
		X1: max(o[0], right[0], down[0], far[0]), Y1: max(o[1], right[1], down[1], far[1]),
		f: in.p.f, s: s,
	}
	if r, ok := entry.(Ref); ok {
		im.Key = r.String()
	} else {
		im.Key = fmt.Sprintf("%p", s)
	}
	ux, uy := right[0]-o[0], right[1]-o[1] // along a row
	vx, vy := down[0]-o[0], down[1]-o[1]   // down the rows
	if math.Abs(ux) >= math.Abs(uy) {
		im.flipX, im.flipY = ux < 0, vy < 0
	} else {
		im.transpose, im.flipX, im.flipY = true, vx < 0, uy < 0
	}
	in.images = append(in.images, im)
}

// Encode returns the image as a file, and its extension: a JPEG as the PDF
// holds it when it shows as it is, else the pixels as PNG (JPEG for a
// photograph turned or mirrored). Its transparency is kept, from its soft
// mask or its mask.
func (im Image) Encode() ([]byte, string, error) {
	f, d := im.f, im.s.Dict
	data, filter, err := im.data()
	if err != nil {
		return nil, "", err
	}
	smask, _ := f.Resolve(d["SMask"]).(*Stream)
	mask, _ := f.Resolve(d["Mask"]).(*Stream)
	if filter == "DCT" && !im.transpose && !im.flipX && !im.flipY && smask == nil && mask == nil && im.components() != 4 {
		// Only a JPEG that decodes whole: a stream cut short goes on to
		// the raster, which fails, and the caller crops the page instead.
		if _, err := jpeg.Decode(bytes.NewReader(data)); err == nil {
			return data, "jpg", nil
		}
	}
	img, err := im.raster(data, filter)
	if err != nil {
		return nil, "", err
	}
	for _, m := range []*Stream{smask, mask} {
		if m == nil {
			continue
		}
		mi := Image{f: f, s: m}
		mdata, mfilter, err := mi.data()
		if err != nil {
			continue
		}
		a, err := mi.raster(mdata, mfilter)
		if err != nil {
			continue
		}
		applyAlpha(img, a, m == mask)
	}
	img = im.orient(img)
	var buf bytes.Buffer
	if filter == "DCT" && opaque(img) {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92})
		return buf.Bytes(), "jpg", err
	}
	var out image.Image = img
	if g, ok := asGray(img); ok {
		out = g
	}
	err = png.Encode(&buf, out)
	return buf.Bytes(), "png", err
}

// data returns the image's data with its filters undone but the last image
// filter (DCT, as "DCT"), which it names.
func (im Image) data() ([]byte, string, error) {
	f, d := im.f, im.s.Dict
	w, _ := f.num(d["Width"])
	h, _ := f.num(d["Height"])
	if w < 1 || h < 1 || w*h > maxImagePixels {
		return nil, "", fmt.Errorf("pdf: image of %v×%v pixels", w, h)
	}
	var last Name
	switch v := f.Resolve(d["Filter"]).(type) {
	case Name:
		last = v
	case Array:
		if len(v) > 0 {
			last = f.name(v[len(v)-1])
		}
	}
	filter := ""
	switch last {
	case "DCTDecode", "DCT":
		filter = "DCT"
	case "JPXDecode", "CCITTFaxDecode", "CCF", "JBIG2Decode":
		return nil, "", ErrImageFormat
	}
	data, err := f.decode(im.s)
	if err != nil && len(data) == 0 {
		return nil, "", err
	}
	return data, filter, nil
}

// colorSpace is an image's colour space: n components per sample of
// kind gray, rgb, cmyk or sep (one ink: a tint, 1 the darkest), or an
// index into palette, whose colours are in base.
type colorSpace struct {
	kind    string
	n       int
	palette []byte
	base    *colorSpace
}

func (f *File) colorSpace(o any, depth int) (*colorSpace, error) {
	o = f.Resolve(o)
	var name Name
	var args Array
	switch v := o.(type) {
	case Name:
		name = v
	case Array:
		if len(v) == 0 {
			return nil, ErrImageFormat
		}
		name, args = f.name(v[0]), v[1:]
	}
	switch name {
	case "DeviceGray", "G", "CalGray":
		return &colorSpace{kind: "gray", n: 1}, nil
	case "DeviceRGB", "RGB", "CalRGB":
		return &colorSpace{kind: "rgb", n: 3}, nil
	case "DeviceCMYK", "CMYK":
		return &colorSpace{kind: "cmyk", n: 4}, nil
	case "ICCBased":
		if len(args) > 0 {
			if s, ok := f.Resolve(args[0]).(*Stream); ok {
				n, _ := f.num(s.Dict["N"])
				switch n {
				case 1:
					return &colorSpace{kind: "gray", n: 1}, nil
				case 3:
					return &colorSpace{kind: "rgb", n: 3}, nil
				case 4:
					return &colorSpace{kind: "cmyk", n: 4}, nil
				}
			}
		}
	case "Indexed", "I":
		if len(args) >= 3 && depth == 0 {
			base, err := f.colorSpace(args[0], depth+1)
			if err != nil {
				return nil, err
			}
			var pal []byte
			switch v := f.Resolve(args[2]).(type) {
			case String:
				pal = []byte(v)
			case *Stream:
				pal, _ = f.decode(v)
			}
			return &colorSpace{kind: "indexed", n: 1, palette: pal, base: base}, nil
		}
	case "Separation":
		return &colorSpace{kind: "sep", n: 1}, nil
	}
	return nil, ErrImageFormat
}

// components is the number of components of the image's samples (0 when
// its colour space is not read).
func (im Image) components() int {
	cs, err := im.f.colorSpace(im.s.Dict["ColorSpace"], 0)
	if err != nil {
		return 0
	}
	return cs.n
}

// raster decodes the image's pixels; a mask's (image mask or soft mask)
// are gray, white where it shows what it masks.
func (im Image) raster(data []byte, filter string) (*image.NRGBA, error) {
	f, d := im.f, im.s.Dict
	if filter == "DCT" {
		src, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		b := src.Bounds()
		out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				out.Set(x, y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return out, nil
	}
	wf, _ := f.num(d["Width"])
	hf, _ := f.num(d["Height"])
	w, h := int(wf), int(hf)
	bpc := 8
	if v, ok := f.num(d["BitsPerComponent"]); ok {
		bpc = int(v)
	}
	stencil := false
	if b, ok := f.Resolve(d["ImageMask"]).(bool); ok && b {
		stencil, bpc = true, 1
	}
	var cs *colorSpace
	if stencil {
		cs = &colorSpace{kind: "gray", n: 1}
	} else {
		var err error
		if cs, err = f.colorSpace(d["ColorSpace"], 0); err != nil {
			return nil, err
		}
	}
	switch bpc {
	case 1, 2, 4, 8, 16:
	default:
		return nil, ErrImageFormat
	}
	maxV := float64(int(1)<<bpc - 1)
	// Decode maps a sample to a value: by default [0, 1], or the index.
	dec := make([]float64, 2*cs.n)
	for i := 0; i < cs.n; i++ {
		dec[2*i], dec[2*i+1] = 0, 1
		if cs.kind == "indexed" {
			dec[2*i+1] = maxV
		}
	}
	if a := f.array(d["Decode"]); len(a) >= 2*cs.n {
		for i := range dec {
			dec[i], _ = f.num(a[i])
		}
	}
	stride := (w*cs.n*bpc + 7) / 8
	if len(data) < stride*h {
		// A truncated stream: the rows it lacks are white.
		data = append(data, bytes.Repeat([]byte{0xFF}, stride*h-len(data))...)
	}
	sample := func(row []byte, i int) float64 {
		switch bpc {
		case 8:
			return float64(row[i])
		case 16:
			return float64(row[2*i])*256 + float64(row[2*i+1])
		}
		bit := i * bpc
		return float64(row[bit/8] >> (8 - bpc - bit%8) & byte(maxV))
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	vals := make([]float64, cs.n)
	for y := 0; y < h; y++ {
		row := data[y*stride : (y+1)*stride]
		for x := 0; x < w; x++ {
			for c := 0; c < cs.n; c++ {
				vals[c] = dec[2*c] + sample(row, x*cs.n+c)*(dec[2*c+1]-dec[2*c])/maxV
			}
			p := out.Pix[y*out.Stride+4*x:]
			p[3] = 255
			if stencil {
				// 0 paints the page (black), 1 leaves it.
				if vals[0] < 0.5 {
					p[0], p[1], p[2] = 0, 0, 0
				} else {
					p[3] = 0
				}
				continue
			}
			cs.rgb(vals, p)
		}
	}
	return out, nil
}

// rgb sets the colour p of the values v (in [0, 1], or an index).
func (cs *colorSpace) rgb(v []float64, p []byte) {
	u := func(x float64) byte { return byte(math.Round(255 * max(0, min(1, x)))) }
	switch cs.kind {
	case "gray":
		p[0] = u(v[0])
		p[1], p[2] = p[0], p[0]
	case "sep":
		p[0] = u(1 - v[0])
		p[1], p[2] = p[0], p[0]
	case "rgb":
		p[0], p[1], p[2] = u(v[0]), u(v[1]), u(v[2])
	case "cmyk":
		k := 1 - v[3]
		p[0], p[1], p[2] = u((1-v[0])*k), u((1-v[1])*k), u((1-v[2])*k)
	case "indexed":
		n := cs.base.n
		i := int(math.Round(v[0])) * n
		if i < 0 || i+n > len(cs.palette) {
			p[0], p[1], p[2] = 0, 0, 0
			return
		}
		bv := make([]float64, n)
		for c := range n {
			bv[c] = float64(cs.palette[i+c]) / 255
		}
		cs.base.rgb(bv, p)
	}
}

// applyAlpha sets img's transparency from mask a, a gray image stretched
// over it: white shows, black hides. A stencil mask's are its own.
func applyAlpha(img, a *image.NRGBA, stencil bool) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	aw, ah := a.Rect.Dx(), a.Rect.Dy()
	for y := 0; y < h; y++ {
		ay := y * ah / h
		for x := 0; x < w; x++ {
			ax := x * aw / w
			q := a.Pix[ay*a.Stride+4*ax:]
			alpha := q[0]
			if stencil {
				alpha = q[3]
			}
			p := img.Pix[y*img.Stride+4*x:]
			p[3] = byte(int(p[3]) * int(alpha) / 255)
		}
	}
}

// orient turns and mirrors img as the page shows it.
func (im Image) orient(img *image.NRGBA) *image.NRGBA {
	if !im.transpose && !im.flipX && !im.flipY {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	ow, oh := w, h
	if im.transpose {
		ow, oh = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			X, Y := x, y
			if im.flipX {
				X = ow - 1 - x
			}
			if im.flipY {
				Y = oh - 1 - y
			}
			sx, sy := X, Y
			if im.transpose {
				sx, sy = Y, X
			}
			copy(out.Pix[y*out.Stride+4*x:y*out.Stride+4*x+4], img.Pix[sy*img.Stride+4*sx:])
		}
	}
	return out
}

func opaque(img *image.NRGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 255 {
			return false
		}
	}
	return true
}

// asGray is img in gray when it is opaque and has no colour.
func asGray(img *image.NRGBA) (*image.Gray, bool) {
	g := image.NewGray(img.Rect)
	for i, j := 0, 0; i < len(img.Pix); i, j = i+4, j+1 {
		p := img.Pix[i : i+4]
		if p[3] != 255 || p[0] != p[1] || p[1] != p[2] {
			return nil, false
		}
		g.Pix[j] = p[0]
	}
	return g, true
}
