// Package main is a demonstrator of indecis's OCR: a page image goes in,
// its lines come out, boxed on the image and read, then grouped into
// paragraphs. The same reading runs in a Go server (main.go) and, compiled
// to WebAssembly, in the browser (main_js.go).
package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bornholm/indecis/ocr"
)

// engine holds the models: the line detector, and the recognizer twice,
// with and without the language model (the page lets one choose).
type engine struct {
	det    *ocr.Detector
	rec    *ocr.Recognizer // greedy decoding
	withLM *ocr.Recognizer // uncertain lines decoded with the language model, nil without one
	opts   []ocr.Option
}

// load reads the models from dir: det/, rec/ and, if present, lm.bin.
func load(dir string, opts ...ocr.Option) (*engine, error) {
	det, err := ocr.LoadDetector(filepath.Join(dir, "det"))
	if err != nil {
		return nil, fmt.Errorf("détecteur : %w", err)
	}
	rec, err := ocr.Load(filepath.Join(dir, "rec"), opts...)
	if err != nil {
		return nil, fmt.Errorf("reconnaisseur : %w", err)
	}
	e := &engine{det: det, rec: rec, opts: opts}
	if lm := filepath.Join(dir, "lm.bin"); exists(lm) {
		if err := e.loadLM(lm); err != nil {
			return nil, err
		}
	}
	return e, nil
}

// loadLM reads the language model. A second recognizer over the same
// weights would load them twice: it is built from the first one's model.
func (e *engine) loadLM(path string) error {
	lm, err := ocr.LoadLanguageModel(path)
	if err != nil {
		return fmt.Errorf("modèle de langue : %w", err)
	}
	e.withLM, err = ocr.New(e.rec.Model(), e.rec.Vocab(), append(e.opts, ocr.WithLanguageModel(lm, ocr.DefaultLM()))...)
	return err
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// line is a read line, as the page shows it.
type line struct {
	Box        [4]float64 `json:"box"` // x0, y0, x1, y1 in image pixels
	Text       string     `json:"text"`
	Confidence float32    `json:"confidence"`
}

// result is what the page receives.
type result struct {
	Width      int      `json:"width"`
	Height     int      `json:"height"`
	Lines      []line   `json:"lines"`
	Paragraphs []string `json:"paragraphs"`
	Text       string   `json:"text"`
	Detect     float64  `json:"detect_seconds"`
	Read       float64  `json:"read_seconds"`
	LM         bool     `json:"lm"`
}

// read finds and reads the lines of a page, progress receiving the lines
// read so far and their total. Without progress, the lines are read in
// parallel.
func (e *engine) read(page *image.Gray, useLM bool, progress func(done, total int)) result {
	t0 := time.Now()
	boxes := e.det.Detect(page)
	detect := time.Since(t0).Seconds()
	rec := e.rec
	if useLM && e.withLM != nil {
		rec = e.withLM
	}
	t1 := time.Now()
	var lines []ocr.Line
	if progress == nil {
		lines = rec.ReadLines(page, boxes)
	} else {
		lines = make([]ocr.Line, len(boxes))
		for i, b := range boxes {
			lines[i] = rec.ReadLine(page, b)
			progress(i+1, len(boxes))
		}
	}
	res := result{
		Width: page.Rect.Dx(), Height: page.Rect.Dy(),
		Detect: detect, Read: time.Since(t1).Seconds(), LM: rec == e.withLM && e.withLM != nil,
	}
	for i, l := range lines {
		b := boxes[i]
		res.Lines = append(res.Lines, line{Box: [4]float64{b.X0, b.Y0, b.X1, b.Y1}, Text: l.Text, Confidence: l.Confidence})
	}
	res.Paragraphs = ocr.Paragraphs(boxes, lines)
	res.Text = strings.Join(res.Paragraphs, "\n\n")
	return res
}

// grayImage wraps 8-bit gray pixels, width × height, row after row: the
// page decodes the image itself (any format the browser reads) and sends
// its pixels.
func grayImage(pix []byte, w, h int) (*image.Gray, error) {
	if w <= 0 || h <= 0 || len(pix) != w*h {
		return nil, fmt.Errorf("image de %d×%d pixels, %d octets reçus", w, h, len(pix))
	}
	if w*h > 60_000_000 {
		return nil, fmt.Errorf("image trop grande (%d×%d) : 60 mégapixels au plus", w, h)
	}
	return &image.Gray{Pix: pix, Stride: w, Rect: image.Rect(0, 0, w, h)}, nil
}
