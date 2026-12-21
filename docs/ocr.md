# Reading text lines (OCR)

indecis-ocr reads printed text from images with two small models that it trains and runs in Go with [indecis](https://github.com/bornholm/indecis), on CPU: a line detector (91 k parameters) finds the lines of a page, a recognizer (1 M parameters) reads each line.

The architecture is that of [Indra OCR](https://github.com/datalab-to/indra)'s recognizer, read from its ONNX graph: the line resized to 32 pixels high in a window of three line heights, one step every 4 pixels, a context branch over the window's rows, ten depthwise blocks, a CTC head. indecis trains its own weights: Indra's are under a license that forbids competing with Datalab's API, and are only used locally, as a reference.

## Reading

```bash
indecis-ocr page -det det -model rec page.png               # a whole page: its lines, top to bottom
indecis-ocr page -det det -model rec doc.pdf                # each page of a PDF: its text layer when sound, else read
indecis-ocr read -model rec line.png                        # an image holding one line
indecis-ocr read -model rec -box 120,340,980,372 page.png   # a line of a page
```

```go
r, _ := ocr.Load(dir)
page := ocr.Gray(img)
line := r.ReadLine(page, ocr.Box{X0: 120, Y0: 340, X1: 980, Y1: 372})
line.Text       // the text
line.Chars      // each character with its x span on the page
line.Confidence // the lowest probability among the line's steps
```

`ReadLines` reads the lines of a page in parallel; `ocr.ReadPage(det, rec, page)` finds them first. The characters' positions on the page let a redaction hide a word read in an image.

## In numbers

Character error rate (CER) on lines cut the same way for both engines, against Indra's recognizer (v1.1.0) read by the same Go code. References and readings are normalized alike (`ocr.NormalizeText`: accents precomposed, "¬" read as a hyphen) and compared with dot leaders ("......") cut to "..." (`ocr.CompareForm`): no reader counts them right.

| Set | Lines | indecis v9 + language model | Indra |
| --- | --- | --- | --- |
| HAL born-digital PDFs, French (documents not trained on) | 3,270 | **0.57%** | 0.60% |
| HAL born-digital PDFs, English | 3,543 | 0.39% | **0.38%** |
| CORD receipts, photographed (validation split) | 1,413 | **1.59%** | 5.86% |
| Old French prints, scanned (HTR-United: Argus des brevets 1910, Exposition universelle 1878, NuBIS) | 6,260 | **2.44%** | 3.95% |
| HierText, photographed text (validation split) | 3,000 | **8.43%** | 11.95% |
| SROIE receipts, scanned (in capitals) | 2,000 | **2.66%** | 3.04% |

Both read the reference boxes once. `indecis-ocr page` reads again, from boxes a little shifted, grown and shrunk, the lines read less surely (`-retry 0.5`, `ocr.WithRetry`): on these sets, it brings French PDFs from 0.58% to 0.38% with recognizer v7 (Indra, read the same way, from 0.60% to 0.46%).

v9 is the recognizer of release v0.3.0; the page readings, detector runs and Omni Parse Bench scores further down were made with v8. v9, v8 and v7 learned from CORD's training receipts, FONDUE's old printed catalogs and HierText's training photographs (other documents than those measured, but of the same kinds): its CORD, old-print and HierText numbers favour it.

How the recognizer got there (CER, greedy decoding but from v4 on, which use the language model; v6 and v7 its version 3, in more languages):

| Set | v1 | v2 | v3 | v4 | v5 | v6 | v7 | v8 | v9 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| HAL PDFs, French | 1.01% | 0.91% | 0.75% | 0.62% | 0.58% | 0.56% | 0.58% | 0.55% | 0.57% |
| HAL PDFs, English | 0.55% | 0.51% | 0.36% | 0.32% | 0.32% | 0.33% | 0.34% | 0.33% | 0.39% |
| CORD receipts | | 14.79% | 4.43% | 2.63% | 2.21% | 2.36% | 1.77% | 1.65% | 1.59% |
| Old French prints | | | | | 2.37% | 2.34% | 2.58% | 2.42% | 2.44% |
| HierText photographs | | | | | 14.05% | 13.70% | 9.67% | 9.17% | 8.43% |
| SROIE receipts | 7.11% | 6.50% | 4.44% | 3.94% | 3.44% | 3.49% | 3.04% | 2.95% | 2.66% |

- v1: Indra's architecture with a layer norm (1.06 M parameters), 20,000 steps of 64 lines (1 M synthetic lines, 25,000 lines of HAL PDFs), 80 minutes on the 14 cores of a Core Ultra 7 265U.
- v2: 15,000 more steps with 600,000 new synthetic lines (receipts, typographic quotes, wide spaces, dot-matrix print).
- v3: 15,000 more steps, 30% of real lines (HAL PDFs, 200 CORD receipts).
- v4: 15,000 more steps, all 800 CORD training receipts and 494 more English HAL documents.
- v5: 20,000 more steps, the vocabulary extended from 189 to 305 characters (superscripts and subscripts, bullets and boxes, arrows, Greek, Central European and Turkish letters), synthetic lines with old prints' long s and more typographic quotes, real lines of DocLayNet (176,000) and FONDUE's catalogs (37,000).
- v6: 20,000 more steps, the vocabulary extended to 680 characters (the Latin letters of 33 more languages, Vietnamese included, the Cyrillic and Greek alphabets, circled numbers, logic signs), 300,000 synthetic lines of Wikipedia in 39 more languages, 150,000 in 27 script and handwriting-style typefaces.
- v7: 10,000 more steps with 188,000 photographed lines of HierText.
- v8: 20,000 more steps, with 200,000 synthetic lines damaged as photocopies are (ink faded and broken by blotches, stains of the paper, specks; `ocrsynth -copy`).
- v9: 50,000 more steps on 70% of v8's printed lines and 30% of handwritten lines, these alone distorted as hands vary (see Handwriting below).

int8 changes no rate by more than 0.02 point. It runs on any processor with AVX2: the AVX-VNNI kernel where the processor has it, an AVX2 kernel otherwise (AMD Zen 2 servers, for instance). With recognizer v8 and indecis v0.16.0, both kernels give the same rates, the AVX2 one forced with `INDECIS_INT8=avx2` on a processor that has AVX-VNNI:

| CER | float32 | int8, AVX-VNNI | int8, AVX2 |
|---|---|---|---|
| French PDFs (3,270 lines) | 0.53% | 0.54% | 0.54% |
| English PDFs (3,543 lines) | 0.31% | 0.31% | 0.31% |
| CORD receipts (1,413 lines) | 2.23% | 2.22% | 2.22% |

The speed of the AVX2 kernel on such a server is not measured here. Reading a line 800 pixels wide on one core (P-core), greedy decoding: 6.8 ms in float32, **4.6 ms in int8**; Indra's recognizer (1,698 symbols) takes 8.2 ms in float32 and 5.4 ms in int8 in Go, 5.4 ms in onnxruntime (float32, one thread).

### Handwriting

indecis reads handwriting poorly yet ([ocr-hw.md](ocr-hw.md)): v9, further down, is a first step. Where v8 stood on the reference boxes (sets in [ocr-data.md](ocr-data.md)):

| Set | Lines | v8, greedy | v8 + language model |
| --- | --- | --- | --- |
| HierText, handwritten lines (validation split) | 2,419 | 40.40% | 38.88% |
| GNHK, photographed English notes (test split) | 1,410 | 54.90% | 51.39% |
| CREMMA Wikipedia, contemporary French | 1,888 | 58.36% | 55.08% |
| CREMMA, 20th-century manuscripts | 154 | 72.19% | 69.15% |
| RIMES 2011, French letters (test; local) | 778 | 45.18% | 40.76% |
| IAM, English (RWTH test split; local) | 2,915 | 45.51% | 41.50% |

Against 0.3% to 9% on print. What v8 reads of cursive comes from the 27 script typefaces of v6: "Sone Hanasiku sorg a sle tblie comme Whene à bonertoire" for "Kono Hanasiku Koro a été utilisé comme thème d'ouverture". HierText's handwritten lines are mostly short (prices, numbers, capitals), which it reads best. The language model takes 1.5 to 4.5 points off.

A first trial went on from v8 ([ocr-hw.md](ocr-hw.md), phase 2, step 1), on the handwritten lines under free licenses: HierText's (15,133 lines within 5° of level), GNHK's training notes (3,167), OpenHand-Synth's synthetic hands, with a fifth of printed lines. CER with the language model:

| Set | Lines | v8 | 10,000 steps | with distorted lines | 30,000 more steps |
| --- | --- | --- | --- | --- | --- |
| HierText, handwritten lines (validation split; the checkpoints are chosen on it) | 2,419 | 38.9% | 28.4% | 25.7% | 22.8% |
| GNHK, photographed English notes (test split) | 1,410 | 51.4% | 31.4% | 26.6% | 23.3% |
| CREMMA Wikipedia, contemporary French | 1,888 | 55.1% | 45.9% | 41.9% | 39.3% |
| RIMES 2011, French letters (test; local) | 778 | 40.8% | 27.6% | 25.4% | 22.6% |
| Printed lines of HierText's photographs that hold handwriting | 3,396 | 17.9% | | 17.9% | 16.2% |

- Synthetic hands add little by their number: 21,530 lines of OpenHand-Synth or all 100,329, a point at most.
- The recognizer learns the few hands it sees by heart: without distortion, 13% of errors on GNHK's training lines against 31% on its test. `-augment` (`ocr.NewAugmentSource`) draws a share of the lines again as another hand would write them: slanted, wider or narrower, taller, up or down a slope, on a wavy baseline, at an uneven pace, with a broader or a finer stroke. It gave 2 to 5 points, and training went on improving where it had stopped. On GNHK the gain is mixed with a fix: the run without distortion trained on the photographs turned by their EXIF orientation as stored, their lines cut sideways.
- 30,000 more steps gave 3 points, and the last model knows GNHK's training lines by heart again (4.8%): more real hands is the lever, more than steps or synthetic lines.
- French follows with no real French line in training, on RIMES's neat letters; far less on CREMMA Wikipedia's 168 hands.
- The language model weighs more than on print (RIMES 26.8% to 22.6%); set for handwriting (`-lm-alpha 0.4 -lm-gate 1.01 -lm-beam 8`), a point and a half more on 400 of RIMES's validation lines.
- That trial forgot print: HAL French 0.55% to 1.03%, CORD 1.65% to 4.35%, SROIE 2.95% to 4.46%, where the plan allows 0.1 point.

A second trial went on from v8 again with the plan's shares: 70% of v8's printed lines (its synthetic sets, 22% to 25% of its real lines), 30% of handwritten lines, these alone distorted (`-mix 'patterns=share@0.7'`). The checkpoints are chosen on HierText's handwritten lines with 2,000 printed ones (CORD and English HAL, development splits). CER with the language model:

| Set | Lines | v8 | first trial | 30,000 steps | 20,000 more, CORD at 5% | 15,000 more, Copiste d'un jour at 7% |
| --- | --- | --- | --- | --- | --- | --- |
| HierText, handwritten lines | 2,419 | 38.9% | 22.8% | 25.2% | 23.9% | 23.6% |
| GNHK (test split) | 1,410 | 51.4% | 23.3% | 26.1% | 24.9% | 24.2% |
| CREMMA Wikipedia | 1,888 | 55.1% | 39.3% | 40.6% | 40.3% | 28.5% |
| RIMES 2011 (test; local) | 778 | 40.8% | 22.6% | 25.4% | 24.1% | 18.1% |
| HAL PDFs, French | 3,270 | 0.55% | 1.03% | 0.61% | 0.58% | 0.51% |
| HAL PDFs, English | 3,543 | 0.33% | 0.90% | 0.39% | 0.40% | 0.43% |
| CORD receipts | 1,413 | 1.65% | 4.35% | 2.56% | 1.59% | 1.64% |
| Old French prints | 6,260 | 2.42% | 3.84% | 2.45% | 2.60% | 2.40% |
| SROIE receipts | 2,000 | 2.95% | 4.46% | 3.03% | 2.73% | 2.76% |

- One model holds both: with 70% of print, handwriting keeps most of the first trial's gain and print stays within 0.1 point of v8 on the five sets (English HAL at the limit).
- CORD's receipts are one shard among the real lines, drawn by size: without a share of their own (5%) they were barely seen, and CORD went from 1.65% to 2.56%.
- Copiste d'un jour's 267 Québécois hands (6,163 lines) took CREMMA Wikipedia from 40.3% to 28.5% and RIMES from 24.1% to 18.1%, where 20,000 steps without them had given next to nothing on French: real hands are the lever. That run also halved the learning rate. CREMMA Wikipedia follows the same protocol as Copiste d'un jour (Wikipedia summaries copied by hand): RIMES is the safer number.
- The model still knows the hands it saw: 8.4% on GNHK's training lines against 24.2% on its test.
- These models were trained before two fixes to the distortion (a long line's slope, the pace at a line's ends).

Recognizer v9 (release v0.3.0) is that last mix again, in one run of 50,000 steps from v8 with the fixed distortion (learning rate 0.001, seed 3, the checkpoint of step 47,500). CER with the language model:

| Set | Lines | v8 | third run of the second trial | v9 |
| --- | --- | --- | --- | --- |
| HierText, handwritten lines | 2,419 | 38.9% | 23.6% | 24.2% |
| GNHK (test split) | 1,410 | 51.4% | 24.2% | 24.4% |
| CREMMA Wikipedia | 1,888 | 55.1% | 28.5% | 26.2% |
| RIMES 2011 (test; local) | 778 | 40.8% | 18.1% | 17.9% |
| HAL PDFs, French | 3,270 | 0.55% | 0.51% | 0.57% |
| HAL PDFs, English | 3,543 | 0.33% | 0.43% | 0.39% |
| CORD receipts | 1,413 | 1.65% | 1.64% | 1.59% |
| Old French prints | 6,260 | 2.42% | 2.40% | 2.44% |
| SROIE receipts | 2,000 | 2.95% | 2.76% | 2.66% |

Print stays within 0.1 point of v8 on the five sets (English HAL the furthest, 0.06 point), and HierText's printed lines go from 9.17% to 8.43%. On handwriting it stands where the three chained runs did, a little better on French. It knows the hands it saw: 10.3% on GNHK's training lines against 24.4% on its test, 7.2% on Copiste d'un jour's. One character in four to six is still wrong, and the detector (v11) has not learned handwriting.

Detector v11, F1 at IoU 0.5 and end-to-end CER of the reference lines:

| Pages | Pages | Lines | P | R | F1 | End to end |
| --- | --- | --- | --- | --- | --- | --- |
| GNHK test, lines within 5° of level | 81 | 831 | 0.311 | 0.661 | 0.422 | 69.95% |
| HierText validation, holding handwriting | 12 | 385 | 0.197 | 0.532 | 0.288 | 67.46% |
| HierText validation, all level pages (for reference) | 226 | 8,123 | 0.441 | 0.684 | 0.537 | 26.63% |

It finds twice as many boxes as there are lines, and most of those that match no line lie inside one (693 of 762 on GNHK's pages, read by `indecis-ocr page`): handwritten lines come out cut at their irregular gaps. A third of GNHK's photographs carry an EXIF orientation, which indecis does not apply (GNHK's outlines are drawn on the turned image, `gnhk_lines.py` writes it upright): a phone photograph reaches indecis as stored, sideways if the phone was held so, and `ocr.Orient` must find its way up by reading it.

### Pages

The detector follows Indra's `det.onnx` (same 90,568 parameters): a stride-2 stem, four stages of MobileNet blocks, an FPN merged at stride 4, and three maps at stride 2, the line cores and, from each core pixel, the distances to the line's top and bottom. Pages are read with their longer side at 1,024 pixels, again larger when the lines come out small. `indecis-ocr page` first straightens a slanted page (`ocr.Deskew`, up to 8°: the angle at which the ink is most concentrated on rows, unless each half of the page is level on its own, as two columns set at different heights are); a line tilted by its height over its length would otherwise be cut by its box. On Omni Parse Bench's pages turned by 2°, it took the share of text tests passed from 33% to 56%. Lines come in reading order, by recursive XY-cut (columns before rows when a gutter is wider than the gaps between blocks, or, narrower, between two columns of text; short cells facing each other row by row, as a receipt's labels and amounts, read row by row), and `Paragraphs` groups them.

Lines found at IoU 0.5 (F1), and end-to-end CER of the reference lines (a missed line counts as read empty), against Indra's detector and recognizer (its decoding re-implemented over its ONNX file):

| Pages | indecis F1 | Indra F1 | indecis end to end | Indra end to end |
| --- | --- | --- | --- | --- |
| HAL PDFs, French (80 pages) | 0.853 | **0.908** | **1.14%** | 1.24% |
| HAL PDFs, English (73 pages) | 0.873 | **0.906** | **1.00%** | 1.20% |
| CORD receipts (100 photos) | **0.842** | 0.804 | **5.88%** | 10.11% |
| Old French prints (129 scans) | **0.900** | 0.900 | **7.56%** | 8.71% |

The detector merges the lines of two columns set close (a gutter of about a line height, no wider than a justified line's widest spaces). `Detect` cuts its boxes where the page shows a column gutter (`splitBoxGutters`): a blank band at least 0.8 line height wide inside a box, where at least six other lines within eight line heights end, start, or run across blank too; a space between words lines up with others for a few lines at most. French PDFs went from 1.81% to 1.14%, the others did not move. Read lines are then cut where two characters are more than 3 line heights apart (`ocr.SplitLines`, as Indra; `eval-det -split`). Indra's further rule, a gap of 1.6 line heights with other lines' edges lined up, cut old prints' wide word gaps (7.56% to 8.74%).

Detector v11 with recognizer v8 and the language model version 4. Detector v6 was trained in one run (15,000 steps of 12 crops, 3 hours): 2,505 pages of HAL PDFs, 2,077 of DocLayNet, 3,000 synthetic pages (columns, lists, tables), CORD's 800 training receipts. v10 went on from it for 8,000 steps on the same pages, with two changes. Crops are damaged as photocopies and old typewritten forms are, four in ten: strokes thinned by blotches, a blur, stains of the paper, specks, contrast down to a third. And the regions of a page whose ink no labeled line covers (pictures, charts, maps: a PDF's text layer holds none of their text) count for nothing in the loss (`PageSample.Ignore`, `tools/ocrsynth/ignore_unlabeled.py`): shown as paper, their text taught the detector to skip text in figures. Its F1 on these sets went down (it finds the figures' text, which their references leave out) and its end-to-end error on French PDFs too (2.07% to 1.78%); on Omni Parse Bench, it took the image pages from 56.8 to 58.6. v11 went on from v10 for 6,000 steps with 2,000 more synthetic pages damaged as photocopies (`ocrsynth -pages -copy`): 58.6 to 60.8 with recognizer v8 (60.1 with v10).

Training it on HierText's photographs (v7, v8) helped photographs (F1 0.564 to 0.669 on HierText's validation pages, Indra 0.726) but cost documents, and FONDUE's pages, whose lines are not all labeled, cost old prints: neither is in v10.

### PDF text layer

A born-digital PDF holds its text: `indecis-ocr page` reads it from the file rather than from the page's image, with no recognition errors and in about half a second a page. `internal/pdf` reads the files in Go with no dependency (so in WebAssembly too): cross-reference tables and streams, rebuilt from the objects when broken, object streams, the usual filters, files encrypted with an empty user password (RC4, AES-128 and AES-256), and fonts of every kind for what their codes stand for (ToUnicode maps, encodings and their differences, the Adobe Glyph List and the names of TeX's math fonts, the cmap of embedded TrueType fonts) and how wide they are (the 14 standard fonts' metrics from Adobe's AFM files). `ocr.PDF.TextLayer` groups the characters into lines: on a baseline, in the order the page draws them, joined where a page draws a line in pieces, cut at gaps of 1.5 em and at narrower gutters that the lines around also leave blank (in ems of the glyphs either side: a drop cap's size would hide the gutter of the line it starts, and its height is left out of its line's); spaces where a gap passes 0.15 em (TeX draws none), accents drawn over their letter combined with it, ligatures spelled out, a page set sideways turned upright.

The layer is used when it is the page's text, as Indra checks it: not when more than 5% of the characters are drawn invisibly (an OCR layer over a scan), more than 0.5% have no text or 5% are glyphs of no character (a broken font map), or more than 3% of the lines have no ink under them in the page rendered (hidden text). Pages without a sound layer are rendered by poppler's `pdftoppm` and read; on pages with one, lines that the detector finds where the layer has no text (text in a picture) are read too. On Omni Parse Bench, reading the layers took Latin printed pages from 61.9 to 67.7 (Indra 67.9), and all text tests from 28.5 to 39.0; reading a table's cells whole (below) took them to 68.1. Poppler's own layer (`pdftotext`), used on every PDF page that has one, reaches 69.3, from blocks that keep table cells and captions together, and from the OCR layers of some scans, which indecis reads rather than trusts. `-ocr-layer` (`TextLayer.TrustOCR`) uses them: on the 117 pages that carry one, the OCR layer passes 38 tests that indecis's reading fails and fails 46 it passes, so it stays off.

A table is read row by row, each cell whole: when the XY-cut finds a region of short cells facing each other row by row, a row of lines joins the row above when it continues it (Indra's rule: a gap under half the table's median gap between rows and under 0.6 line height, fewer lines than the row above), and lines stacked in a row make one cell, read top to bottom before the next.

Columns with no rules down are told apart by the blank between them, measured in spaces between the words of the page's own text: 2.5 at least by default (`ocr.DefaultColumnGap`), in the cuts of a text layer's lines as in the blanks that run down a table. A ratio holds whatever the type: a space of Courier is 0.6 em, of Helvetica 0.28, of Times 0.25, and tracking widens them all. A text layer measures its space across the spaces it draws, tracking included (or, drawing none, from its gaps as wide as a space; `Line.WordGap`); a page read on an image, from the characters the recognizer places, the blank across a space less the blank between two letters (its characters' boxes are narrower than the letters), which tracks the true space within a tenth of an em at any resolution. `Layout` keeps the page's in `PageLayout.WordGap`. `-column-gap` (`PDF.ColumnGap`, `LayoutOptions.ColumnGap`, kept in each `PageLayout`) sets it document by document: lower (1.5, 1.8) for a spreadsheet exported with no borders, whose cells nearly touch; higher (4) when running text with wide spaces is cut into columns.

### Formulas

With `-math` (`ocr.PDF.Math`), the formulas of a text layer come out as LaTeX between dollars, as Omni Parse Bench and Indra's `--math` write them: `$\frac{\sigma_{\max}(A)}{\sigma_{\min}(A)}$`. A born-digital page draws each symbol of a formula where it goes, with math fonts, and its fraction bars and the bars of its roots as rules; `internal/pdf` gives each glyph its font, glyph name and origin, and the rules a page draws (filled rectangles, straight strokes, and the one-pixel images some files stretch into rules). `ocr/math.go` then reads the layout back, with no model:

- a formula is a run of glyphs, in the order the page draws them, that holds glyphs of math fonts (TeX's cmmi, cmsy and cmex, the AMS's msam and msbm, Euler, rsfs, mathabx, esint, txfonts, pxfonts, Latin Modern Math, Cambria Math, STIX) and goes on with glyphs that can be math: digits, operators, letters set small, function names, a letter set close (`\mathrm{d}x`), a short word after an operator; a glyph of full size off the formula's baseline joins it only across a rule (a numerator, a denominator) or within a tall delimiter (a matrix);
- its parts are put together from the inside out: fractions and roots around their rules, the shortest rule first; accents over their base; limits under and over big operators, function names and relations (`\xrightarrow`, `\overset`); then from left to right, scripts raised or lowered from the baseline, scripts of scripts, primes, long arrows and symbols drawn over each other (`\not\in`, `\cong`), rows within a tall delimiter as a matrix;
- a line that is formulas with a few words between them becomes one formula (`\text{ for all }`), and lines that are each a formula, one under the other, one `aligned` block.

Fonts whose names and ToUnicode maps follow another encoding are read by slot: mathabx's (from its `mathabx.dcl`), esint's integrals. On Omni Parse Bench's 2,830 math tests of arXiv pages, the formulas pass 84.9% (Indra with `--math` 62.0%, indecis without formulas 14.4%); the 438 of old scanned books are images, out of reach. Failures left: matrices and cases whose rows hold text, `\left( … \right)` around tall fractions drawn in pieces, notation the tests write otherwise (`...` for `\ldots`, `\bar` for `\overline`), letters set in a text font (mathptmx's Times italic).

### Language model

Uncertain lines (one step below 0.9) can be decoded with a character language model: a CTC prefix beam search whose score adds 0.2·log P of each new character and 1 per character. The model is a 6-gram with Witten-Bell smoothing (`indecis-ocr lm`), over Wikipedia and the email corpora, plus the texts of CORD's training receipts, repeated: domain text counts more than volume. It sees quotes, dashes, bullets and boxes, and digits (superscripts and subscripts included) as one class each, so that it has no say where only the glyph's shape decides: without that, it turned "•" into "*" and curly quotes into straight ones.

Version 4 adds 800 kB of Wikipedia in each of 39 more languages, for the 680 characters of recognizer v7. Contexts seen fewer than five times are left out with their n-grams (`-min 5`): 69 MB rather than 172, for the same error rates within 0.1 point.

```bash
indecis-ocr lm -text 'wiki_fr.txt,wiki_en.txt,receipts.txt,wiki-multi/*.txt' -order 6 -min 5 -out lm.bin
indecis-ocr page -det det -model rec -lm lm.bin page.png
```

Its weights were set on held-out sets (3,000 lines of other HAL PDFs, CORD's test split). With recognizer v3, it took CORD from 4.43% to 3.66% and SROIE from 4.44% to 3.66%, French PDFs from 0.75% to 0.65%, English ones barely (0.36% to 0.35%). It costs about 3 ms per uncertain line of 400 pixels on one core.

### Omni Parse Bench

[Omni Parse Bench](https://github.com/datalab-to/omni_parse_bench), the benchmark of Indra's README, scores a page's HTML with pass/fail tests: text present (a sentence, at most one or two characters off), in order, repeated; table cells; layout blocks. indecis writes paragraphs, no tables nor layout blocks, so only the text family applies (`tools/bench/opb_indecis.py`, graded by the benchmark's own `opb grade`; `tools/bench/opb_compare.py` sets it against the published engines, test by test).

Share of the text tests passed, on the 2,777 pages read (160 pages could not be rendered or fetched), test by test against the published runs. PDF pages are read from their text layer when it is sound, as Indra's published row (its auto mode) does (see below); image pages are always read.

| Tests | Tests | indecis | Indra | Tesseract | Surya OCR 2 |
| --- | --- | --- | --- | --- | --- |
| Latin script, printed, no math, image pages | 1,322 | 60.8 | 63.5 | 19.4 | 79.0 |
| — of which the text is in the Latin, Greek or Cyrillic script | 1,304 | **66.9** | 64.8 | 22.8 | 79.5 |
| Latin script, printed, no math, all pages | 2,745 | 67.8 | 67.9 | 33.0 | 78.6 |
| — of which the text is in the Latin, Greek or Cyrillic script | 3,183 | **74.2** | 71.0 | 37.4 | 77.5 |
| Pages turned by a quarter, a half or three quarters | 183 | 76.5 | 79.2 | | |
| Math, PDF pages (`-math`) | 3,269 | **75.5** | 56.5 | 1.6 | |
| All text tests | 8,004 | **64.1** | 59.1 | 17.6 | 80.5 |

With recognizer v8, detector v11 and the language model version 4 (the turned pages measured with recognizer v7 and detector v6), formulas written as LaTeX (`-math`, see below). Reading the text layers' formulas took all text tests from 39.3 to 64.1, ahead of Indra (59.1) and PaddleOCR-VL (60.7); it changed no other test. The Latin printed slice holds 13 more tests than before, on pages whose text layer is now trusted. The benchmark tags a page by its main script: 73 of the "Latin" image pages' tests are Chinese, Kannada, Malayalam, Gurmukhi, Korean or Georgian text, which Indra reads with recognizers of those scripts and indecis cannot. On the tests in the scripts it reads, indecis passes more than Indra (PaddleOCR-VL 66.4), on image pages as on all pages. indecis passes far more than Tesseract and stays behind Indra. The whole benchmark is out of its reach in places: math on scanned pages, handwriting, scripts other than Latin, Greek and Cyrillic. On Latin printed pages, most failures are text partly found, lines cut short or broken into pieces by the detector on faint photocopies and typewritten forms; a quarter are a sentence one or two characters off.

`indecis-ocr page` turns a page scanned sideways or upside down upright first (`ocr.Orient`): it reads the page's twelve widest lines as it is and, unless they read surely, turned by each quarter, and keeps the way whose characters the recognizer is surest of. An upright page costs the reading of those lines; a turned one, three more detections.

### Markdown

`ocr.Markdown` writes a document as Markdown (`indecis-ocr page -format md`), from the layouts of its pages (`ocr.Layout`: the lines in reading order, their boxes and, from a text layer, their style; the figures). `internal/pdf` gives each glyph the weight, slant and pitch of its font, from its name (Arial-BoldMT, MinionPro-It, NimbusRomNo9L-Medi, TeX's cmbx, cmti and cmtt) and its descriptor (weight, flags, italic angle), bold too when drawn filled and stroked; each line keeps its size (that of most of its characters) and its spans of bold, italic and monospaced text. Then:

- blocks are cut where Paragraphs cuts, and where the size, the weight or the pitch of the lines changes, at a list mark (a bullet, Symbol's and Wingdings' included; a number, letter or roman number with "." or ")"), after the short last line of a justified paragraph;
- a block is a heading when it is short and set larger than the body text (its commonest size, 1.15 times at least), or bold or in capitals alone; three levels by size, the largest first, then bold, then capitals; four headings in a row or more are a drawing's labels, not headings;
- a block of monospaced lines is a code block, indented as set; with `-math`, a line that is only a formula a displayed formula, its equation number a `\tag`;
- lines at the top or bottom tenth of the page that come back on a third of the pages (numbers aside) are running heads and feet, left out with page numbers; the paragraphs in small type that end a page are footnotes, and a paragraph cut by a page, a column or a footnote is joined again when it ends without a sentence's end and goes on in lower case;
- the images a page draws are its figures (`TextLayer.Figures`): a JPEG as the file holds it, other images as PNG (gray, RGB, CMYK, indexed and separation colour spaces, 1 to 16 bits, soft masks and masks, turned and mirrored as drawn), JPEG 2000 and JBIG2 cropped from the rendered page; icons and rules (under 12 points), backgrounds (over 80% of the page, or under text) and pictures repeated on many pages (a logo) are left out. They go where they come in the reading order of lines and figures together, the text the detector reads in them left out.

Tables come out as GitHub tables (`ocr/tables.go`), found from their rules: on a PDF page those it draws (`TextLayer.Rules`: thin rectangles, straight strokes, rules drawn cell by cell joined end to end), on an image the runs of ink across or down, long and thin, with paper on either side (`ocr.FindRules`). Rules across and down that touch make a grid; rules across of one width one above the other (a LaTeX booktabs table, a word processor's table with no rules down) make a table too, its header the rows just over its top rule. Columns are between the rules down, or else between the blanks that run down the cells (lines that share their row with another; a caption or a note left out); rows are between the rules across when the columns are drawn or the rules come under each row of one or two lines, rows of lines facing each other within them split apart, else one per line of text, a line going on a cell joined to its row. A row of one cell over the table is its caption, one across it under the table its note: they stay paragraphs. Frames of charts (sparse text round a wide blank, or crowded cells of numbers) and of running text (rows of long lines) are no tables. A line of a text layer is cut where a rule down crosses it, and where the rules over and under a table end (a table in one column drawn close to the other column's lines); a line read on an image, where a rule down crosses it, between its characters.

Tables with no rules are found from the cells' alignment: runs of three rows or more of two cells or more (lines side by side, a line height apart at least), a row of one cell allowed between two, columns between the blanks that run down them. A line read on an image is cut first at its wide blanks (a line height) that two lines near it leave blank too. Such a run is no table when its cells hold more than five words on average or seven words in a fifth of them (columns of running text), when its cells are mostly empty, a tenth of its lines end with a cut word or a sixth start with a bullet (a slide's lists; a bullet set apart from its text is no cell), a quarter of its rows are equations (an "=" or an equation's number), or two of its cells stack three numbers (a chart's ticks, which also rule out ruled tables of numbers).

A page read from its image has no fonts. Its headings come from the height of its lines and from their weight: `ocr.MarkBold` measures how thick each line's strokes are (twice the ink's area over its outline, against the line's height, ink being darker than halfway between its paper and its darkest) and sets in bold the lines 1.35 times as thick as the page's median line, or whose words mostly are; in the other lines, a word of three letters or more 1.3 times as thick as the line's median word (and 1.35 times the page's); a paragraph whose words are four tenths in bold is in bold. Its figures are found on the image (`ocr.FindFigures`), and so are a PDF page's figures drawn with vectors (charts, diagrams), on the page rendered: the page is cut in blocks (400 across its longer side), a block is ink when darker than the paper by 50 grey levels (the light greys of a chart or a photograph count, a yellowed paper does not); lines of running text (four words of three letters or more) and the figures already extracted are blanked, the ink left is bridged over two blocks into regions, each a figure when it is large enough (1% of the page, 5% of its width), not a band along the page (a binding's shadow), holds ink of its own beyond its labels and rules (a fifth at least: else a table or a list) and three lines of running text at most (else a photographed page or receipt). A figure takes in the short lines next to it (its ticks, labels, title), whose text then goes with the picture rather than the text; overlapping figures are joined. They are cropped in grey.

## Measuring

```bash
indecis-ocr eval -model dir -data lines.jsonl -by source -errors errors.jsonl
```

A line set is a JSONL file (`image`, `box`, `text`, `meta`; without a box the image is the line) or a shard. `-fold-case` compares in capitals, for references transcribed in capitals.

## Training

```bash
indecis-ocr train -train 'synth/*.lines,real/*.lines' -val val.lines -out model -steps 20000 -batch 64
```

Training reads shards: lines already cut, as the recognizer reads them. `tools/ocrsynth` renders synthetic lines (free fonts, French and English text, generated amounts, dates and references, damage of scans and faxes), `tools/ocrsynth/ocrpdf` cuts the lines of born-digital PDFs with their text layer as ground truth, and `indecis-ocr shard` turns a JSONL line set into a shard. The sources and their licenses are in [ocr-data.md](ocr-data.md).

`-augment 0.7` distorts that share of the lines as hands vary, for handwriting (see above); `-mix 'hw/*.lines=0.3@0.7'` distorts one set's lines and leaves print as it is.

The gradients of a batch are summed over 16 fixed slices, in order: a run gives the same model whatever the number of cores.
