// Package main is a demonstrator of indecis's OCR: a page image goes in,
// its lines come out, boxed on the image and read, then grouped into
// paragraphs. The same reading runs in a Go server (main.go) and, compiled
// to WebAssembly, in the browser (main_js.go).
package main

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/beewii/indecis-ocr/ocr"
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
	Box        [4]float64 `json:"box"`  // x0, y0, x1, y1 in image pixels, around quad
	Quad       [8]float64 `json:"quad"` // its corners on the image, clockwise from the top left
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
	Angle      float64  `json:"angle"` // the page's slant, in degrees, straightened before reading
	Turns      int      `json:"turns"` // clockwise quarter turns that set the page upright
	Detect     float64  `json:"detect_seconds"`
	Read       float64  `json:"read_seconds"`
	LM         bool     `json:"lm"`
	Source     string   `json:"source"`         // "text": the PDF's text layer; "ocr": read from the image
	Note       string   `json:"note,omitempty"` // why a PDF page was read from its image
	Math       bool     `json:"math"`           // the text layer's formulas written as LaTeX, between $
	// The page laid out for Markdown (see markdown): its lines in reading
	// order with their styles, its figures, in the pixels of the page
	// straightened.
	Layout ocr.PageLayout `json:"layout"`
}

// read finds and reads the lines of a page, progress receiving the lines
// read so far and their total. Without progress, the lines are read in
// parallel. A page of a PDF comes with the file (pdf, its page index from
// 0): its text layer, when sound, is read rather than the image, its
// formulas written as LaTeX with useMath. columnGap is the narrowest blank
// between two columns of a table with no rules, in spaces between words
// (0: the default).
func (e *engine) read(page *image.Gray, pdf []byte, index int, useLM, orient, useMath bool, columnGap float64, progress func(done, total int)) result {
	t0 := time.Now()
	orig := page
	rec := e.rec
	if useLM && e.withLM != nil {
		rec = e.withLM
	}
	note := ""
	if pdf != nil {
		res, why, ok := e.readLayer(page, pdf, index, rec, useMath, columnGap, t0)
		if ok {
			return res
		}
		note = why
	}
	// Upright first (a page scanned sideways or upside down), then level.
	var boxes []ocr.Box
	var lines []ocr.Line
	turns := 0
	if orient {
		page, turns, boxes, lines = ocr.Orient(e.det, rec, page)
	}
	upright := page
	page, angle := ocr.Deskew(page)
	if boxes == nil || angle != 0 {
		boxes, lines = e.det.Detect(page), nil
	}
	detect := time.Since(t0).Seconds()
	t1 := time.Now()
	if lines != nil {
		if progress != nil {
			progress(len(lines), len(lines))
		}
	} else if progress == nil {
		lines = rec.ReadLines(page, boxes)
	} else {
		lines = make([]ocr.Line, len(boxes))
		for i, b := range boxes {
			lines[i] = rec.ReadLine(page, b)
			progress(i+1, len(boxes))
		}
	}
	boxes, lines = ocr.Clean(boxes, lines)
	res := result{
		Width: orig.Rect.Dx(), Height: orig.Rect.Dy(), Angle: angle, Turns: turns,
		Detect: detect, Read: time.Since(t1).Seconds(), LM: rec == e.withLM && e.withLM != nil,
		Source: "ocr", Note: note,
	}
	res.place(page, upright, boxes, lines)
	rules := ocr.FindRules(page)
	res.Layout = ocr.Layout(pageNumber(pdf, index), page.Rect.Dx(), page.Rect.Dy(), boxes, lines, ocr.FindFigures(page, boxes, lines, rules, nil), rules, ocr.LayoutOptions{ColumnGap: columnGap})
	ocr.MarkBold(&res.Layout, page)
	return res
}

// pageNumber is the number of a PDF's page from 1, 0 for an image.
func pageNumber(pdf []byte, index int) int {
	if pdf == nil {
		return 0
	}
	return index + 1
}

// readLayer reads a PDF page from its text layer, page being its image.
// It returns false, and why, when the page has no sound layer.
func (e *engine) readLayer(page *image.Gray, pdf []byte, index int, rec *ocr.Recognizer, useMath bool, columnGap float64, t0 time.Time) (result, string, bool) {
	doc, err := ocr.OpenPDF(pdf)
	if err != nil {
		return result{}, "PDF illisible (" + err.Error() + ")", false
	}
	doc.Math = useMath
	doc.ColumnGap = columnGap
	layer, err := doc.TextLayer(index)
	if err != nil {
		return result{}, err.Error(), false
	}
	upright := page
	if layer.Trusted {
		upright = ocr.RotateQuarter(page, layer.Turns)
		layer.CheckInk(upright)
	}
	if !layer.Trusted {
		return result{}, layerNote(layer.Reason), false
	}
	// Lines found where the layer has no text (in a picture) are read.
	boxes, lines := ocr.ReadLayerPage(layer, upright, e.det, rec)
	res := result{
		Width: page.Rect.Dx(), Height: page.Rect.Dy(), Turns: layer.Turns,
		Read: time.Since(t0).Seconds(), LM: rec == e.withLM && e.withLM != nil, Source: "text", Math: useMath,
	}
	res.place(upright, upright, boxes, lines)
	w, h := upright.Rect.Dx(), upright.Rect.Dy()
	rules := layer.ScaledRules(w, h)
	figures := layer.Figures(w, h, upright)
	figures = append(figures, ocr.FindFigures(upright, boxes, lines, rules, figures)...)
	res.Layout = ocr.Layout(index+1, w, h, boxes, lines, figures, rules, ocr.LayoutOptions{ColumnGap: columnGap})
	return res, "", true
}

// layerNote says in French why a page's text layer was not used.
func layerNote(reason string) string {
	switch {
	case strings.HasPrefix(reason, "no text layer"):
		return "pas de couche texte"
	case strings.HasPrefix(reason, "invisible"):
		return "couche texte invisible, celle d'un OCR posé sur un scan"
	case strings.HasPrefix(reason, "broken font map"):
		return "polices sans correspondance avec les caractères"
	case strings.Contains(reason, "no ink"):
		return "texte sans encre sous lui"
	}
	return reason
}

// place sets the lines of the result, their boxes given on page: the
// image turned by r.Turns (upright) and straightened by r.Angle.
func (r *result) place(page, upright *image.Gray, boxes []ocr.Box, lines []ocr.Line) {
	res, angle, turns := r, r.Angle, r.Turns
	// From the straightened page back to the image: turned back by the
	// slant, about the centers of both (ocr.Rotate), then by the quarter
	// turns (ocr.RotateQuarter).
	sin, cos := math.Sincos(angle * math.Pi / 180)
	ncx, ncy := float64(page.Rect.Dx())/2, float64(page.Rect.Dy())/2
	cx, cy := float64(upright.Rect.Dx())/2, float64(upright.Rect.Dy())/2
	W, H := float64(res.Width), float64(res.Height)
	back := func(x, y float64) (float64, float64) {
		dx, dy := x-ncx, y-ncy
		x, y = cos*dx+sin*dy+cx, -sin*dx+cos*dy+cy
		switch turns {
		case 1:
			return y, H - x
		case 2:
			return W - x, H - y
		case 3:
			return W - y, x
		}
		return x, y
	}
	for i, l := range lines {
		b := boxes[i]
		var q [8]float64
		for k, c := range [4][2]float64{{b.X0, b.Y0}, {b.X1, b.Y0}, {b.X1, b.Y1}, {b.X0, b.Y1}} {
			q[2*k], q[2*k+1] = back(c[0], c[1])
		}
		box := [4]float64{min(q[0], q[2], q[4], q[6]), min(q[1], q[3], q[5], q[7]), max(q[0], q[2], q[4], q[6]), max(q[1], q[3], q[5], q[7])}
		res.Lines = append(res.Lines, line{Box: box, Quad: q, Text: l.Text, Confidence: l.Confidence})
	}
	res.Paragraphs = ocr.Paragraphs(boxes, lines)
	res.Text = strings.Join(res.Paragraphs, "\n\n")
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

// document is a document in Markdown and the files of its figures.
type document struct {
	Markdown string     `json:"markdown"`
	Files    []ocr.File `json:"files"`
}

// markdown writes pages read (their layouts, in order) as one Markdown
// document, its figures in images/.
func markdown(pages []ocr.PageLayout, withMath bool) document {
	md, files := ocr.Markdown(pages, ocr.MarkdownOptions{Math: withMath, Images: "images"})
	return document{Markdown: md, Files: files}
}

// markdownRequest is what the page sends for markdown.
type markdownRequest struct {
	Pages []ocr.PageLayout `json:"pages"`
	Math  bool             `json:"math"`
}
