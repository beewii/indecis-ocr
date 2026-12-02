// The Web Worker that runs the Go program: the models take a moment to
// load and a page a few seconds to read, which would freeze the page in
// its main thread. The model files are kept in the browser's Cache
// Storage, downloaded once per version (models/manifest.json); the
// language model, the largest, only when the page asks for it.
// The page names the build in the worker's URL (worker.js?v=…, see make
// wasm): the files fetched here carry it too, so that the browser's HTTP
// cache never mixes a script of one build with the module of another.
const build = self.location.search;
importScripts("memfs.js" + build, "wasm_exec.js" + build);

// The smallest module with a 128-bit SIMD instruction: browsers accept it
// when their engine, and the processor under it, support WebAssembly SIMD.
const simd128 = WebAssembly.validate(new Uint8Array([
  0, 97, 115, 109, 1, 0, 0, 0, 1, 5, 1, 96, 0, 1, 123, 3, 2, 1, 0, 10, 10, 1, 8, 0, 65, 0, 253, 15, 253, 98, 11,
]));

let goReady, goFailed;
const ready = new Promise((resolve, reject) => { goReady = resolve; goFailed = reject; });
self.onGoReady = (info) => goReady(info);
self.onGoError = (message) => goFailed(new Error(message));

const post = (msg, transfer) => self.postMessage(msg, transfer || []);

let manifest, cache = null, stored = false;

// fetchFiles puts files of the manifest in the file system, from the cache
// when they are there, reporting the bytes read under the given phase.
async function fetchFiles(files, phase) {
  const total = files.reduce((s, f) => s + f.size, 0);
  let loaded = 0, fromCache = true;
  for (const f of files) {
    const url = "models/" + f.name;
    let r = cache && await cache.match(url), putting = null;
    if (!r) {
      fromCache = false;
      r = await fetch(url);
      if (!r.ok) throw new Error(url + " : " + r.status);
      // Stored while it downloads, awaited after: awaited first, it
      // would hide the progress. The browser may refuse it (storage
      // quota): the model then downloads at each visit.
      if (cache) putting = cache.put(url, r.clone()).catch(() => { stored = false; });
    }
    const reader = r.body.getReader();
    const data = new Uint8Array(f.size);
    let at = 0, shown = 0;
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      data.set(value, at);
      at += value.length;
      loaded += value.length;
      if (loaded - shown > total / 200 || loaded === total) {
        shown = loaded;
        post({ type: "progress", phase, loaded, total, fromCache });
      }
    }
    await putting;
    fs.addFile("/models/" + f.name, data);
  }
  return fromCache;
}

async function start() {
  const t0 = performance.now();
  manifest = await (await fetch("models/manifest.json", { cache: "no-cache" })).json();
  const name = "indecis-ocr-" + manifest.version;
  if (self.caches) {
    // Cache Storage needs a secure context (https, or localhost).
    cache = await caches.open(name);
    stored = true;
    for (const k of await caches.keys()) if (k.startsWith("indecis-ocr-") && k !== name) await caches.delete(k);
  }
  const fromCache = await fetchFiles(manifest.files.filter((f) => f.name !== "lm.bin"), "models");

  const go = new Go();
  go.argv = ["indecis-ocr"];
  go.env = { TMPDIR: "/tmp" };
  const wasm = simd128 ? "ocr.wasm" : "ocr-nosimd.wasm";
  const { instance } = await WebAssembly.instantiateStreaming(fetch(wasm + build), go.importObject);
  go.run(instance).then(() => goFailed(new Error("le programme Go s'est arrêté")));
  const info = await ready;
  const lm = manifest.files.find((f) => f.name === "lm.bin");
  post({
    type: "ready",
    seconds: (performance.now() - t0) / 1000,
    fromCache,
    stored,
    lmSize: lm ? lm.size : 0,
    hardware: { simd128, wasm, cores: navigator.hardwareConcurrency || 0, ...info },
  });
}

self.onmessage = async ({ data: m }) => {
  if (m.type === "lm") {
    try {
      const t0 = performance.now();
      const fromCache = await fetchFiles(manifest.files.filter((f) => f.name === "lm.bin"), "lm");
      await self.chargerLM();
      post({ type: "lm", seconds: (performance.now() - t0) / 1000, fromCache, stored });
    } catch (e) {
      post({ type: "lm", error: e.message });
    }
    return;
  }
  if (m.type === "markdown") {
    try {
      post({ type: "result", id: m.id, result: JSON.parse(await self.markdown(m.request)) });
    } catch (e) {
      post({ type: "result", id: m.id, error: e.message });
    }
    return;
  }
  const { id, width, height, gray, lm, orient, pdf, page, math, gap } = m;
  try {
    const json = await self.lire(width, height, new Uint8Array(gray), lm, orient,
      (done, total) => post({ type: "work", id, done, total }), pdf ? new Uint8Array(pdf) : null, page || 0, !!math, Number(gap) || 0);
    post({ type: "result", id, result: JSON.parse(json) });
  } catch (e) {
    post({ type: "result", id, error: e.message });
  }
};

start().catch((e) => post({ type: "error", message: e.message }));
