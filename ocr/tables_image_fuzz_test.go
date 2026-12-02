package ocr

import (
	"fmt"
	"image"
	"image/draw"
	_ "image/png"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

// The models FuzzTableImages reads pages with: INDECIS_OCR_MODELS, or the
// demo's.
var imageModels struct {
	once sync.Once
	det  *Detector
	rec  *Recognizer
	err  error
}

func loadImageModels(t *testing.T) (*Detector, *Recognizer) {
	t.Helper()
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("pdftoppm missing")
	}
	imageModels.once.Do(func() {
		dir := os.Getenv("INDECIS_OCR_MODELS")
		if dir == "" {
			dir = filepath.Join("..", "demo", "models")
		}
		if imageModels.det, imageModels.err = LoadDetector(filepath.Join(dir, "det")); imageModels.err != nil {
			return
		}
		imageModels.rec, imageModels.err = Load(filepath.Join(dir, "rec"))
	})
	if imageModels.err != nil {
		t.Skipf("models missing: %v", imageModels.err)
	}
	return imageModels.det, imageModels.rec
}

// renderPDF draws a PDF's pages at dpi with pdftoppm, in grey.
func renderPDF(t *testing.T, data []byte, dpi int) []*image.Gray {
	t.Helper()
	dir := t.TempDir()
	in := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("pdftoppm", "-r", fmt.Sprint(dpi), "-gray", "-png", in, filepath.Join(dir, "p")).CombinedOutput(); err != nil {
		t.Fatalf("pdftoppm: %v: %s", err, out)
	}
	names, _ := filepath.Glob(filepath.Join(dir, "p-*.png"))
	sort.Strings(names) // pdftoppm pads the numbers to the same width
	var pages []*image.Gray
	for _, n := range names {
		f, err := os.Open(n)
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		g := image.NewGray(img.Bounds())
		draw.Draw(g, g.Bounds(), img, img.Bounds().Min, draw.Src)
		pages = append(pages, g)
	}
	return pages
}

// spoil makes a page look scanned: its paper grey, its ink lighter, noise
// over it.
func spoil(r *rand.Rand, g *image.Gray) {
	paper := 255 - r.Float64()*40
	ink := r.Float64() * 70
	sigma := r.Float64() * 18
	for i, v := range g.Pix {
		x := ink + float64(v)/255*(paper-ink) + r.NormFloat64()*sigma
		g.Pix[i] = uint8(max(0, min(255, math.Round(x))))
	}
}

// imageMarkdown reads pages as images, as indecis-ocr page -format md does
// with a scan.
func imageMarkdown(det *Detector, rec *Recognizer, pages []*image.Gray, columnGap float64) string {
	var layouts []PageLayout
	for i, page := range pages {
		page, _ = Deskew(page)
		boxes, lines := ReadPage(det, rec, page)
		rules := FindRules(page)
		l := Layout(i+1, page.Rect.Dx(), page.Rect.Dy(), boxes, lines, FindFigures(page, boxes, lines, rules, nil), rules, LayoutOptions{ColumnGap: columnGap})
		MarkBold(&l, page)
		layouts = append(layouts, l)
	}
	md, _ := Markdown(layouts, MarkdownOptions{})
	return md
}

// near reports got read near enough to want: a character in four wrong,
// one at least.
func near(got, want string) bool {
	return float64(levenshtein([]rune(got), []rune(want))) <= max(1, 0.25*float64(len([]rune(want))))
}

// checkTableImage reports what the Markdown read from the images of the
// table t lost, as the recognizer misreads letters: the words read at
// least nine in ten, near enough each; when strict, one table, and nine
// rows in ten read as a row of it, as many cells, near enough.
func checkTableImage(t *genTable, md string, strict bool) []string {
	var errs []string
	var want []string
	for _, row := range t.rows {
		for _, c := range row {
			want = append(want, strings.Fields(c)...)
		}
	}
	got := strings.Fields(strings.NewReplacer("**", " ", "`", "", "\\", "", "|", " ").Replace(md))
	// A word cut in two, or set apart from its sign (37 %, as French
	// sets it), is read still: found in the text with no spaces.
	seen := map[string]int{}
	for _, w := range got {
		seen[w]++
	}
	joined := strings.Join(got, "")
	lost := 0
	for _, w := range want {
		switch {
		case seen[w] > 0:
			seen[w]--
		case strings.Contains(joined, w):
		default:
			lost++
		}
	}
	if float64(lost) > 0.1*float64(len(want)) {
		errs = append(errs, fmt.Sprintf("%d words of %d lost", lost, len(want)))
	}
	if !strict {
		return errs
	}
	tables := 0
	for _, l := range strings.Split(md, "\n") {
		if strings.HasPrefix(l, "| --- |") {
			tables++
		}
	}
	if tables != 1 {
		errs = append(errs, fmt.Sprintf("%d tables, not one", tables))
	}
	rows := mdRows(md)
	k, missed := 0, 0
	var first []string
	for _, row := range t.rows {
		found := false
		for j := k; j < len(rows); j++ {
			cells := nonEmpty(rows[j])
			if len(cells) != len(row) {
				continue
			}
			ok := true
			for c := range row {
				if !near(cells[c], row[c]) {
					ok = false
					break
				}
			}
			if ok {
				found, k = true, j+1
				break
			}
		}
		if !found {
			missed++
			if len(first) < 4 {
				first = append(first, strings.Join(row, " ¦ "))
			}
		}
	}
	if float64(missed) > 0.1*float64(len(t.rows)) {
		errs = append(errs, fmt.Sprintf("%d rows of %d not read as rows, as: %s", missed, len(t.rows), strings.Join(first, "; ")))
	}
	return errs
}

// FuzzTableImages draws tables as FuzzTables does, renders their pages at
// any resolution, spoils them as a scanner would, and reads them with the
// detector and the recognizer (INDECIS_OCR_MODELS, or demo/models): the
// Markdown must keep nine words in ten and, when the columns can be told
// apart, nine rows in ten as rows of one table. Slow: its seeds run only
// with INDECIS_OCR_IMAGE_FUZZ set, or when fuzzing.
//
//	go test ./ocr -run '^$' -fuzz FuzzTableImages -fuzztime 10m
func FuzzTableImages(f *testing.F) {
	for seed := range uint64(12) {
		f.Add(seed, uint64(0))
	}
	f.Fuzz(func(t *testing.T, s1, s2 uint64) {
		if os.Getenv("INDECIS_OCR_IMAGE_FUZZ") == "" && !fuzzing() {
			t.Skip("set INDECIS_OCR_IMAGE_FUZZ to read tables from images")
		}
		r := rand.New(rand.NewPCG(s1, s2))
		tb := genRandTable(r)
		if tb.tableWidth() > tb.pageW-40 {
			t.Skip("too wide for the page")
		}
		if !tb.established() {
			t.Skip("no page shows it as a table")
		}
		// Small type at a low resolution is past reading: 8 pixels high at
		// least.
		dpi := 100 + r.IntN(201)
		if tb.size*float64(dpi)/72 < 12 {
			dpi = int(math.Ceil(12 * 72 / tb.size))
		}
		det, rec := loadImageModels(t)
		pages := renderPDF(t, tb.pdf(), dpi)
		noisy := r.IntN(2) == 0
		if noisy {
			for _, p := range pages {
				spoil(r, p)
			}
		}
		gap := tb.userGap(s2)
		md := imageMarkdown(det, rec, pages, gap)
		// Rules down tell the columns apart when the image shows them: 0.5
		// points, 1.2 pixels wide at least.
		ruled := (tb.style == gridRules || tb.style == frameRules) && 0.5*float64(dpi)/72 >= 1.2
		strict := ruled || tb.apart() || gap > 0
		if errs := checkTableImage(tb, md, strict); len(errs) > 0 {
			t.Errorf("%d dpi, noisy %v, column gap set %.2f spaces, %s\n%s\nMarkdown:\n%s", dpi, noisy, gap, tb.describe(), strings.Join(errs, "\n"), md)
		}
	})
}

// fuzzing reports a run of go test -fuzz.
func fuzzing() bool {
	for _, a := range os.Args {
		if strings.HasPrefix(a, "-test.fuzz=") && a != "-test.fuzz=" {
			return true
		}
	}
	return false
}
