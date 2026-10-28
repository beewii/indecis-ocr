# indecis relies on Go 1.27's experimental SIMD. Without it, everything
# still works, in scalar and several times slower.
GOEXPERIMENT ?= simd
export GOEXPERIMENT

ORACLE := tools/oracle/.venv/bin/python

.PHONY: test test-scalar test-wasm cli oracle fixtures clean

test:
	go test ./...
	cd tools/ocrsynth && go test ./...

test-scalar:
	GOEXPERIMENT= go test ./...

# The OCR must keep running in WebAssembly (browser demo): same tests,
# js/wasm under Node.
test-wasm:
	PATH="$$PATH:$$(go env GOROOT)/lib/wasm" GOOS=js GOARCH=wasm GOEXPERIMENT= go test -short ./ocr ./internal/...

# indecis-ocr command (page, read, eval, train, shard, train-det, eval-det, lm).
cli:
	go build -o bin/indecis-ocr ./cmd/indecis-ocr

# Python environment for the parity oracle and the data tools.
oracle:
	uv venv --python 3.12 tools/oracle/.venv
	uv pip install --python $(ORACLE) -r tools/oracle/requirements.txt --index-strategy unsafe-best-match

# Regenerates the parity fixtures from the PyTorch reference.
fixtures:
	cd tools/oracle && ../../$(ORACLE) ocr_fixtures.py --out ../../testdata/ocr-tiny
	$(ORACLE) tools/oracle/ocr_page_fixtures.py --out testdata/ocr-page

clean:
	rm -rf bin
