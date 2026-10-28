# Lecture de pages (OCR) avec indecis : lignes trouvées, lues, regroupées en paragraphes.
#
#   make run     compile et démarre sur http://127.0.0.1:8074
#   make wasm    produit dans dist/ la version tout navigateur, en fichiers statiques
#   make serve   produit dist/ et le sert sur http://127.0.0.1:8076

GOEXPERIMENT ?= simd
export GOEXPERIMENT

# Les modèles : détecteur de lignes, reconnaisseur, modèle de langue.
DET ?= $(HOME)/.cache/indecis/runs/det-v11/model
REC ?= $(HOME)/.cache/indecis/runs/ocr-v8/model
LM ?= $(HOME)/.cache/indecis/models/ocr-lm/lm-v4.bin
MODEL_FILES = det/config.json det/model.safetensors rec/config.json rec/model.safetensors rec/vocab.json lm.bin
DIST ?= dist

.PHONY: build run models wasm serve clean

build:
	CGO_ENABLED=0 go build -o bin/indecis-ocr .

models:
	mkdir -p models/det models/rec
	cp $(DET)/config.json $(DET)/model.safetensors models/det/
	cp $(REC)/config.json $(REC)/model.safetensors $(REC)/vocab.json models/rec/
	cp $(LM) models/lm.bin

run: build
	@test -d models || $(MAKE) models
	bin/indecis-ocr -models models

# Deux modules : avec WebAssembly SIMD, et sans pour les navigateurs qui ne
# le prennent pas en charge (le worker choisit). Le manifeste donne la
# taille des fichiers des modèles, pour la progression, et une version, pour
# le cache du navigateur. La page ouvre le worker avec une empreinte des
# scripts et des modules (worker.js?v=…), reprise par le worker pour ce
# qu'il charge : le cache HTTP ne mêle jamais deux versions.
wasm:
	@test -d models || $(MAKE) models
	rm -rf $(DIST) && mkdir -p $(DIST)/models $(DIST)/samples
	GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -o $(DIST)/ocr.wasm .
	GOEXPERIMENT= GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -o $(DIST)/ocr-nosimd.wasm .
	cp "$$(go env GOROOT)/lib/wasm/wasm_exec.js" wasm/worker.js wasm/memfs.js $(DIST)/
	cp samples/*.jpg samples/*.pdf $(DIST)/samples/
	sed -e 's/<meta name="mode" content="server">/<meta name="mode" content="local">/' \
	  -e "s/new Worker(\"worker.js\")/new Worker(\"worker.js?v=$$(cd $(DIST) && cat *.wasm *.js | sha256sum | cut -c1-16)\")/" \
	  web/index.html > $(DIST)/index.html
	cd models && cp --parents $(MODEL_FILES) $(CURDIR)/$(DIST)/models/
	cd $(DIST)/models && python3 -c 'import hashlib, json, os, sys; f = sys.argv[1:]; h = hashlib.sha256(); [h.update(open(n, "rb").read()) for n in f]; print(json.dumps({"version": h.hexdigest()[:16], "files": [{"name": n, "size": os.path.getsize(n)} for n in f]}))' $(MODEL_FILES) > manifest.json

serve: wasm
	cd $(DIST) && python3 -m http.server 8076 --bind 127.0.0.1

clean:
	rm -rf bin $(DIST)
