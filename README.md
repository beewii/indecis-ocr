# indecis-ocr

Reads printed pages, PDFs and text lines in pure Go, on CPU, in a server as in a browser (WebAssembly). Two small models, trained in Go with [indecis](https://github.com/bornholm/indecis), do the reading: a line detector (91 k parameters) and a line recognizer (1 M parameters), with the architectures of [Indra OCR](https://github.com/datalab-to/indra). A born-digital PDF is read from its text layer, its formulas written as LaTeX.

```bash
make cli
bin/indecis-ocr page -det det -model rec page.png        # a page: its lines, in reading order
bin/indecis-ocr page -det det -model rec -math doc.pdf   # each page of a PDF, formulas as LaTeX
bin/indecis-ocr page -det det -model rec -format md -out out doc.pdf  # out/doc.md, its figures in out/doc/
```

```go
det, _ := ocr.LoadDetector("det")
rec, _ := ocr.Load("rec", ocr.WithInt8())
boxes, lines := ocr.ReadPage(det, rec, ocr.Gray(img))
text := strings.Join(ocr.Paragraphs(boxes, lines), "\n\n")
```

On [Omni Parse Bench](https://github.com/datalab-to/omni_parse_bench)'s text tests, indecis-ocr passes 64.1% (Indra OCR 59.1, PaddleOCR-VL 60.7, Tesseract 17.6, Surya 80.5); on the formulas of the PDF pages, 75.5% (Indra 56.5). The numbers, the models and their training are in [docs/ocr.md](docs/ocr.md), the data in [docs/ocr-data.md](docs/ocr-data.md).

## Layout

| Path | Role |
| --- | --- |
| `ocr` | pages and lines read: detection, recognition, orientation, reading order, paragraphs, PDF text layers and their formulas, Markdown, metrics, training |
| `internal/linerec` | line recognizer, forward, backward and CTC written by hand |
| `internal/linedet` | line detector |
| `internal/convnet` | convolutions shared by both |
| `internal/charlm` | character language model, for the uncertain lines |
| `internal/pdf` | PDF reader with no dependency: objects, filters, encryption, fonts, glyphs, rules and images of a page |
| `cmd/indecis-ocr` | command line |
| `demo` | web demo, server and WebAssembly ([demo/README.md](demo/README.md)) |
| `tools/ocrsynth` (separate module) | synthetic lines and pages, line sets from PDFs and public datasets |
| `tools/oracle` | PyTorch reference of the recognizer, parity fixtures |
| `tools/bench` | Omni Parse Bench runner and comparison |

The library depends on indecis (`linalg`, `optim`, `safetensors`) and on the Go standard library only. `tools/ocrsynth` is a module of its own because it needs `golang.org/x/image` to draw fonts.

```bash
make test        # all tests
make test-wasm   # the OCR under js/wasm (Node)
make fixtures    # parity fixtures, from the oracle (make oracle first)
```

## Weights

Indra OCR's weights are under a license that forbids competing with Datalab's API: they are only read locally, as a reference for the architecture and the measurements, and are never versioned, converted for distribution or published. indecis-ocr trains its own.

## License

The code is under the MIT license (`LICENSE`), except the demo, under AGPL-3.0 (`demo/LICENSE.md`).
