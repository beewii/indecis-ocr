//go:build !js

// Command indecis-ocr serves a page that reads the text of an image or of
// a PDF page (from its text layer when it holds the page's text): the
// lines found and boxed on it, their text, the paragraphs they make.
// Everything runs on this machine, on CPU, in pure Go: the page decodes the
// image and sends its pixels, which the server reads and forgets.
//
//	indecis-ocr -models models
//
// then open http://127.0.0.1:8074.
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/beewii/indecis-ocr/ocr"
)

//go:embed web
var web embed.FS

//go:embed samples
var samples embed.FS

func main() {
	models := flag.String("models", "models", "folder holding det/, rec/ and lm.bin")
	addr := flag.String("addr", "127.0.0.1:8074", "listen address")
	flag.Parse()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	start := time.Now()
	e, err := load(*models, ocr.WithInt8(), ocr.WithRetry(0.5))
	if err != nil {
		log.Error("loading the models", "error", err)
		os.Exit(1)
	}
	log.Info("models loaded", "dir", *models, "language model", e.withLM != nil, "duration", time.Since(start).Round(time.Millisecond))

	sem := make(chan struct{}, 2) // pages read at the same time
	mux := http.NewServeMux()
	page, _ := fs.Sub(web, "web")
	mux.Handle("GET /", http.FileServerFS(page))
	mux.Handle("GET /samples/", http.FileServerFS(samples))
	mux.HandleFunc("POST /api/read", func(w http.ResponseWriter, r *http.Request) {
		wd, _ := strconv.Atoi(r.URL.Query().Get("w"))
		ht, _ := strconv.Atoi(r.URL.Query().Get("h"))
		// A PDF page comes as the file then the pixels of the page rendered
		// (pdf: the file's size, page: the page's index from 0).
		pdfSize, _ := strconv.Atoi(r.URL.Query().Get("pdf"))
		index, _ := strconv.Atoi(r.URL.Query().Get("page"))
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 160_000_000))
		if err != nil {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		if pdfSize < 0 || pdfSize > len(body) {
			http.Error(w, "taille du PDF incorrecte", http.StatusBadRequest)
			return
		}
		var pdf []byte
		if pdfSize > 0 {
			pdf = body[:pdfSize]
		}
		pix := body[pdfSize:]
		img, err := grayImage(pix, wd, ht)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		sem <- struct{}{}
		gap, _ := strconv.ParseFloat(r.URL.Query().Get("gap"), 64) // the narrowest blank between columns, in spaces between words (0: the default)
		res := e.read(img, pdf, index, r.URL.Query().Get("lm") != "0", r.URL.Query().Get("orient") != "0", r.URL.Query().Get("math") == "1", min(max(gap, 0), 10), nil)
		<-sem
		clear(body)
		log.Info("page read", "pixels", wd*ht, "lines", len(res.Lines), "source", res.Source, "detect s", res.Detect, "read s", res.Read)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(res)
	})
	mux.HandleFunc("POST /api/markdown", func(w http.ResponseWriter, r *http.Request) {
		var req markdownRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 400_000_000)).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		doc := markdown(req.Pages, req.Math)
		log.Info("markdown written", "pages", len(req.Pages), "bytes", len(doc.Markdown), "figures", len(doc.Files))
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doc)
	})
	log.Info("listening", "url", "http://"+*addr)
	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Error("serving", "error", err)
		os.Exit(1)
	}
}
