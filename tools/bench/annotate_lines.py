"""Line references for real documents, read first by indecis and then
corrected by hand: the beewii handwriting set (docs/ocr-data.md), which
stays on the machine that annotates it.

    tools/oracle/.venv/bin/python tools/bench/annotate_lines.py OUT-DIR doc.pdf scan.jpg ... \\
        [--det demo/models/det --model demo/models/rec --lm demo/models/lm.bin --dpi 200]

PDF pages are rendered (pdftoppm, in grey) and images copied to
OUT-DIR/pages/, a photograph stored turned (EXIF orientation) written
upright, as a browser shows it and as Go's decoders do not; `indecis-ocr
page` reads them, neither straightened nor turned, so its boxes are those
of the files. A page name stands for one content, over the runs
(OUT-DIR/pages/sources.json keeps which): another file of the same name,
the same file once changed, a PDF rendered at another --dpi or an image
named as a PDF's page get pages of other names ("scan~2"), so the lines
corrected on a page stay on the image they were read from; a file given
twice is read once. OUT-DIR/annotate.html then
shows each page with its lines: correct each reading, mark it handwritten
or printed (or leave it out), draw the lines the detector missed (drag on
the page), then save lines.jsonl (ocr.Sample: image, box, text,
meta.source "beewii", meta.kind "hw" or "print"): the browser downloads it,
move it into OUT-DIR, against which its image paths are written. Edits
are kept by the browser meanwhile, and over later runs on OUT-DIR: a run
adds the lines of the pages not seen before and leaves the others as they
were corrected, whatever it read of them (with another detector, say).
"Tout relire" starts the pages of this run over from the lines just read.
lines.jsonl holds the lines of all the runs' pages, shown or not. Measure
with

    indecis-ocr eval -model REC -lm LM -data OUT-DIR/lines.jsonl -by kind
"""

import argparse
import filecmp
import hashlib
import itertools
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

from PIL import Image, ImageOps

HTML = r"""<!doctype html>
<html lang="fr"><head><meta charset="utf-8"><title>Annotation des lignes</title>
<style>
body { font: 14px system-ui, sans-serif; margin: 16px; background: #fafafa; color: #222; }
.page { margin: 0 0 32px; }
.view { position: relative; display: inline-block; cursor: crosshair; max-width: 100%; }
.view img { max-width: 100%; display: block; user-select: none; }
.box { position: absolute; border: 1px solid #c00; pointer-events: none; }
.box.hw { border-color: #06c; } .box.print { border-color: #090; } .box.skip { border-color: #aaa; border-style: dashed; }
.box.sel { outline: 2px solid #f90; }
table { border-collapse: collapse; margin-top: 8px; }
td { padding: 3px 6px; border-bottom: 1px solid #ddd; vertical-align: middle; }
canvas { display: block; max-width: 640px; }
input[type=text] { width: 560px; font: 16px system-ui; }
header { position: sticky; top: 0; background: #fafafa; padding: 8px 0; z-index: 2; border-bottom: 1px solid #ddd; }
</style></head><body>
<header><b>Annotation</b> — <span id="count"></span>
<button id="save">Enregistrer lines.jsonl</button>
<button id="reset">Tout relire</button>
<span>Tirer sur une page ajoute une ligne. Les lignes « ignorer » ou sans texte ne sont pas écrites.</span></header>
<div id="pages"></div>
<script>
const DATA = __DATA__;
const KEY = "annotate:" + DATA.out;
const fresh = lines => lines.map(l => ({...l, kind: ""}));
let rows;
try { rows = JSON.parse(localStorage.getItem(KEY)); } catch (e) {}
let seen = new Set();
if (rows) {
  // Lines kept from an earlier run: only the pages it did not hold are new.
  seen = new Set(JSON.parse(localStorage.getItem(KEY + ":pages") || "null") || rows.map(r => r.image));
  rows = rows.concat(fresh(DATA.lines.filter(l => !seen.has(l.image))));
} else {
  rows = fresh(DATA.lines);
}
for (const p of DATA.pages) seen.add(p);
// The lines and the pages they were read from are kept together: pages
// marked as seen without their lines would lose them at the next load.
function store() {
  try { localStorage.setItem(KEY, JSON.stringify(rows)); localStorage.setItem(KEY + ":pages", JSON.stringify([...seen])); } catch (e) {}
  count();
}
function count() {
  const hw = rows.filter(r => r.kind === "hw" && r.text.trim()).length;
  const pr = rows.filter(r => r.kind === "print" && r.text.trim()).length;
  const todo = rows.filter(r => !r.kind).length;
  document.getElementById("count").textContent = `${hw} manuscrites, ${pr} imprimées, ${todo} à trier`;
}
const pagesEl = document.getElementById("pages");
function render() {
  pagesEl.innerHTML = "";
  for (const page of DATA.pages) {
    const div = document.createElement("div"); div.className = "page";
    div.innerHTML = `<h3>${page}</h3>`;
    const view = document.createElement("div"); view.className = "view";
    const img = new Image(); img.src = page; view.appendChild(img);
    div.appendChild(view);
    const table = document.createElement("table"); div.appendChild(table);
    pagesEl.appendChild(div);
    img.onload = () => {
      const scale = () => img.clientWidth / img.naturalWidth;
      const mine = rows.map((r, i) => [r, i]).filter(([r]) => r.image === page).sort((a, b) => a[0].box[1] - b[0].box[1]);
      for (const [r, i] of mine) {
        const s = scale(), b = document.createElement("div");
        b.className = "box " + r.kind;
        Object.assign(b.style, { left: r.box[0] * s + "px", top: r.box[1] * s + "px", width: (r.box[2] - r.box[0]) * s + "px", height: (r.box[3] - r.box[1]) * s + "px" });
        view.appendChild(b);
        const tr = document.createElement("tr");
        const c = document.createElement("canvas");
        const w = r.box[2] - r.box[0], h = r.box[3] - r.box[1], k = Math.min(1, 640 / w, 64 / h);
        c.width = w * k; c.height = h * k;
        c.getContext("2d").drawImage(img, r.box[0], r.box[1], w, h, 0, 0, c.width, c.height);
        const td0 = document.createElement("td"); td0.appendChild(c);
        const td1 = document.createElement("td");
        const inp = document.createElement("input"); inp.type = "text"; inp.value = r.text;
        inp.oninput = () => { r.text = inp.value; store(); };
        inp.onfocus = () => { b.classList.add("sel"); }; inp.onblur = () => { b.classList.remove("sel"); };
        td1.appendChild(inp);
        const td2 = document.createElement("td");
        const sel = document.createElement("select");
        for (const [v, t] of [["", "?"], ["hw", "manuscrite"], ["print", "imprimée"], ["skip", "ignorer"]]) sel.add(new Option(t, v, false, r.kind === v));
        sel.onchange = () => { r.kind = sel.value; b.className = "box " + r.kind; store(); };
        td2.appendChild(sel);
        const td3 = document.createElement("td"); td3.textContent = r.conf == null ? "ajoutée" : r.conf.toFixed(2);
        tr.append(td0, td1, td2, td3); table.appendChild(tr);
      }
      let start = null, ghost = null;
      view.onmousedown = e => {
        const rc = view.getBoundingClientRect(); start = [e.clientX - rc.left, e.clientY - rc.top];
        ghost = document.createElement("div"); ghost.className = "box sel"; view.appendChild(ghost); e.preventDefault();
      };
      view.onmousemove = e => {
        if (!start) return;
        const rc = view.getBoundingClientRect(), x = e.clientX - rc.left, y = e.clientY - rc.top;
        Object.assign(ghost.style, { left: Math.min(x, start[0]) + "px", top: Math.min(y, start[1]) + "px", width: Math.abs(x - start[0]) + "px", height: Math.abs(y - start[1]) + "px" });
      };
      view.onmouseup = e => {
        if (!start) return;
        const rc = view.getBoundingClientRect(), x = e.clientX - rc.left, y = e.clientY - rc.top, s = scale();
        const box = [Math.min(x, start[0]) / s, Math.min(y, start[1]) / s, Math.max(x, start[0]) / s, Math.max(y, start[1]) / s].map(Math.round);
        start = null; ghost.remove();
        if (box[2] - box[0] < 8 || box[3] - box[1] < 6) return;
        rows.push({ image: page, box, text: "", conf: null, kind: "hw" }); store(); render();
      };
    };
  }
}
document.getElementById("save").onclick = () => {
  const out = rows.filter(r => (r.kind === "hw" || r.kind === "print") && r.text.trim())
    .map(r => JSON.stringify({ image: r.image, box: r.box, text: r.text.trim(), meta: { source: "beewii", kind: r.kind } }));
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([out.join("\n") + "\n"], { type: "application/jsonl" }));
  a.download = "lines.jsonl"; a.click();
};
document.getElementById("reset").onclick = () => {
  if (!confirm("Abandonner les corrections des pages affichées et repartir des lignes lues ?")) return;
  const shown = new Set(DATA.pages);
  rows = rows.filter(r => !shown.has(r.image)).concat(fresh(DATA.lines));
  store(); render();
};
store(); render();
</script></body></html>
"""


def digest(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            h.update(block)
    return h.hexdigest()


def render(f, ext, pdf, dpi, tmp):
    """Writes the pages of f in tmp, named "p" and what follows the stem in
    their final names, and returns these names in order."""
    if pdf:
        subprocess.run(["pdftoppm", "-r", str(dpi), "-gray", "-png", f, os.path.join(tmp, "p")], check=True)
        return sorted(os.listdir(tmp))
    with Image.open(f) as im:
        turned = im.getexif().get(0x0112, 1) != 1
        if turned:
            ImageOps.exif_transpose(im).save(os.path.join(tmp, "p.png"))
    if not turned:
        shutil.copyfile(f, os.path.join(tmp, "p" + ext))
    return os.listdir(tmp)


def free(pages_dir, names, stem, tmp, made):
    """Whether the pages made can take the stem: no other file of pages_dir
    holds one of their names, unless it is the same page already, and no
    entry of names does, were its file gone. A legacy entry does not list
    its pages: it holds the names its stem can give ("doc.png", "doc-1.png").
    """
    held = {p.lower(): p for p in os.listdir(pages_dir)}
    taken = {p.lower() for e in names.values() if isinstance(e, dict) for p in e.get("pages") or []}
    legacy = [k for k, e in names.items() if not isinstance(e, dict)]
    for p in made:
        name = (stem + p[1:]).lower()
        if name not in held:
            if name in taken or any(re.fullmatch(re.escape(k) + r"(-\d+\.png|\.[^.]*|)", name) for k in legacy):
                return False
        elif not filecmp.cmp(os.path.join(pages_dir, held[name]), os.path.join(tmp, p), shallow=False):
            return False
    return True


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("out")
    ap.add_argument("files", nargs="+")
    ap.add_argument("--bin", default="bin/indecis-ocr")
    ap.add_argument("--det", default="demo/models/det")
    ap.add_argument("--model", default="demo/models/rec")
    ap.add_argument("--lm", default="demo/models/lm.bin")
    ap.add_argument("--dpi", type=int, default=200)
    a = ap.parse_args()

    pages_dir = os.path.join(a.out, "pages")
    os.makedirs(pages_dir, exist_ok=True)
    # Which content each page name stands for, over the runs: a legacy
    # entry is the path alone, kept if its pages are still those on disk
    # (were they gone, nothing says what they showed: another name).
    names_path = os.path.join(pages_dir, "sources.json")
    names = json.load(open(names_path, encoding="utf-8")) if os.path.exists(names_path) else {}
    pages, done = [], set()
    for f in a.files:
        base, ext = os.path.splitext(os.path.basename(f))
        pdf = ext.lower() == ".pdf"
        want = {"path": os.path.abspath(f), "sha256": digest(f)}
        if pdf:
            want["dpi"] = a.dpi
        # Rendered apart, and named once written: pdftoppm would write over
        # the pages of an earlier run, and a page's name depends on those
        # the other files already hold.
        with tempfile.TemporaryDirectory(dir=a.out) as tmp:
            made = kept = None
            for n in itertools.count(1):
                stem = base if n == 1 else f"{base}~{n}"
                key = stem.lower()
                had = names.get(key)
                if had is None or had == want["path"]:
                    made = made or render(f, ext, pdf, a.dpi, tmp)
                    if free(pages_dir, names, stem, tmp, made):
                        break
                elif isinstance(had, dict) and had.get("sha256") == want["sha256"] and had.get("dpi") == want.get("dpi"):
                    if had.get("pages") and all(os.path.exists(os.path.join(pages_dir, p)) for p in had["pages"]):
                        kept = had["pages"]
                    break
            if key in done:
                continue
            done.add(key)
            if kept is None:
                kept = []
                for p in made or render(f, ext, pdf, a.dpi, tmp):
                    shutil.move(os.path.join(tmp, p), os.path.join(pages_dir, stem + p[1:]))
                    kept.append(stem + p[1:])
        names[key] = {**want, "pages": kept}
        with open(names_path, "w", encoding="utf-8") as nf:
            json.dump(names, nf, ensure_ascii=False, indent=1)
        pages += [os.path.join(pages_dir, p) for p in kept]
    if not pages:
        sys.exit("no pages")

    cmd = [a.bin, "page", "-format", "json", "-deskew=false", "-orient=false", "-det", a.det, "-model", a.model]
    if a.lm:
        cmd += ["-lm", a.lm]
    res = subprocess.run(cmd + pages, capture_output=True, text=True, check=True)
    lines = []
    for l in res.stdout.splitlines():
        d = json.loads(l)
        image = os.path.relpath(d["image"], a.out)
        for x in d.get("lines") or []:
            lines.append({"image": image, "box": [round(v) for v in x["box"]], "text": x["text"],
                          "conf": round(x["confidence"], 3)})
    data = {"out": os.path.abspath(a.out), "pages": [os.path.relpath(p, a.out) for p in pages], "lines": lines}
    html = os.path.join(a.out, "annotate.html")
    with open(html, "w", encoding="utf-8") as f:
        f.write(HTML.replace("__DATA__", json.dumps(data, ensure_ascii=False).replace("</", "<\\/")))
    print(f"{len(pages)} pages, {len(lines)} lines read: open {html}", file=sys.stderr)


if __name__ == "__main__":
    main()
