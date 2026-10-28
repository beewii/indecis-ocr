//go:build js

// The browser build: the same reading as the server, in a Web Worker
// (wasm/worker.js). The worker puts the model files in an in-memory file
// system (wasm/memfs.js) under /models, then runs this program, which loads
// them, frees those files and exposes lire to the worker: the image never
// leaves the browser tab. The language model, larger than the two others
// together, is only downloaded when the page asks for it (chargerLM).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime/debug"
	"syscall/js"
	"time"

	"github.com/bornholm/indecis"
	"github.com/bornholm/indecis-ocr/ocr"
)

const modelsDir = "/models"

func main() {
	self := js.Global()
	start := time.Now()
	e, err := load(modelsDir, ocr.WithInt8(), ocr.WithRetry(0.5))
	if err != nil {
		self.Call("onGoError", "chargement des modèles : "+err.Error())
		return
	}
	// The models are now in Go's memory: the copies in the file system
	// would only double the tab's memory.
	os.RemoveAll(modelsDir)
	debug.FreeOSMemory()

	self.Set("chargerLM", js.FuncOf(func(js.Value, []js.Value) any {
		return promise(func() (any, error) {
			path := modelsDir + "/lm.bin"
			err := e.loadLM(path)
			os.Remove(path)
			debug.FreeOSMemory()
			return nil, err
		})
	}))
	self.Set("lire", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) != 9 {
			return promise(func() (any, error) {
				return nil, fmt.Errorf("la page et le module ne sont pas de la même version : rechargez la page")
			})
		}
		w, h, data, useLM, orient, progress := args[0].Int(), args[1].Int(), args[2], args[3].Bool(), args[4].Bool(), args[5]
		pdfData, index := args[6], args[7].Int() // a PDF page: the file (else null) and the page's index
		useMath := args[8].Bool()                // its formulas written as LaTeX
		return promise(func() (any, error) {
			pix := make([]byte, data.Length())
			js.CopyBytesToGo(pix, data)
			var pdf []byte
			if pdfData.Truthy() {
				pdf = make([]byte, pdfData.Length())
				js.CopyBytesToGo(pdf, pdfData)
			}
			img, err := grayImage(pix, w, h)
			if err != nil {
				return nil, err
			}
			res := e.read(img, pdf, index, useLM, orient, useMath, func(done, total int) {
				if progress.Type() == js.TypeFunction {
					progress.Invoke(done, total)
				}
			})
			b, err := json.Marshal(res)
			return string(b), err
		})
	}))
	h := indecis.DetectHardware()
	self.Call("onGoReady", map[string]any{
		"seconds":      time.Since(start).Seconds(),
		"lm":           e.withLM != nil,
		"simd":         h.SIMD,
		"simdEmulated": h.SIMDEmulated,
		"vectorBits":   h.VectorBits,
	})
	select {}
}

// promise runs f outside the JavaScript callback, which must not block,
// and settles a Promise with its result.
func promise(f func() (any, error)) js.Value {
	return js.Global().Get("Promise").New(js.FuncOf(func(_ js.Value, args []js.Value) any {
		resolve, reject := args[0], args[1]
		go func() {
			v, err := f()
			if err != nil {
				reject.Invoke(js.Global().Get("Error").New(err.Error()))
				return
			}
			resolve.Invoke(v)
		}()
		return nil
	}))
}
