package ocr

import (
	"bytes"
	"image"
	"image/png"
	"math"

	"github.com/beewii/indecis-ocr/internal/pdf"
)

// A Picture is an image a PDF page draws, in points on the page turned
// upright.
type Picture struct {
	Box Box
	Key string // the same for every drawing of one image of the file
	img pdf.Image
}

// A Figure is a picture of a page, as a file.
type Figure struct {
	Box  Box    `json:"box"`  // in the pixels of the page's image, as its lines'
	Key  string `json:"key"`  // the same for every drawing of one picture of a file
	Ext  string `json:"ext"`  // its format: jpg or png
	Data []byte `json:"data"` // the file
}

// The pictures a page's figures leave out: an icon or a rule (less than
// minFigure points across or minFigureArea of the page), a background
// (more than maxFigureArea of the page, or under text over half of it).
const (
	minFigure     = 12
	minFigureArea = 0.003
	maxFigureArea = 0.8
)

// Figures returns the page's pictures as files, their boxes in the pixels
// of a w×h image of the page turned upright. A picture coded in a format
// not read here (JPEG 2000, JBIG2) is cropped from page, that image (in
// gray), or left out without it.
func (t *TextLayer) Figures(w, h int, page *image.Gray) []Figure {
	sx, sy := float64(w)/t.Width, float64(h)/t.Height
	area := t.Width * t.Height
	var out []Figure
	seen := map[Picture]bool{}
	for _, p := range t.Pictures {
		b := Box{max(0, p.Box.X0), max(0, p.Box.Y0), min(t.Width, p.Box.X1), min(t.Height, p.Box.Y1)}
		bw, bh := b.X1-b.X0, b.Y1-b.Y0
		key := Picture{Box: b, Key: p.Key}
		if min(bw, bh) < minFigure || bw*bh < minFigureArea*area || bw*bh > maxFigureArea*area || seen[key] || covered(b, t.Boxes) > 0.5 {
			continue
		}
		seen[key] = true
		px := Box{b.X0 * sx, b.Y0 * sy, b.X1 * sx, b.Y1 * sy}
		data, ext, err := p.img.Encode()
		if err != nil {
			if page == nil {
				continue
			}
			if data, err = cropPNG(page, px); err != nil {
				continue
			}
			ext = "png"
		}
		out = append(out, Figure{Box: px, Key: p.Key, Ext: ext, Data: data})
	}
	return out
}

// cropPNG is box of page, as PNG.
func cropPNG(page *image.Gray, b Box) ([]byte, error) {
	r := image.Rect(int(b.X0), int(b.Y0), int(math.Ceil(b.X1)), int(math.Ceil(b.Y1))).Intersect(page.Rect)
	if r.Empty() {
		return nil, image.ErrFormat
	}
	var buf bytes.Buffer
	err := png.Encode(&buf, page.SubImage(r))
	return buf.Bytes(), err
}
