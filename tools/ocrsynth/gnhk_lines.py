"""Lines and pages of GNHK (GoodNotes Handwriting Kollection,
github.com/GoodNotes/GNHK-dataset, CC BY 4.0): photographs of English
handwritten notes, each word outlined by four points, numbered by line.

    python3 tools/ocrsynth/gnhk_lines.py gnhk/test out-dir [max-degrees]

A line is its words (`line_idx`), left to right, joined by spaces; its box
holds their outlines, its slant runs from the first word's centre to the
last's (one word: along the word's top). Writes out-dir/lines.jsonl
(ocr.Sample): the handwritten lines (no printed word, "P") within
max-degrees of level (3 by default), all their words legible (none
"%NA%", "%SC%", "%math%"), 8 pixels high at least; and out-dir/pages.jsonl
(ocr.PageSample): the images whose lines all lie within 5° of level, with
the boxes of all their lines, the illegible ones with no text. Image paths
point into the source directory, but for the photographs whose EXIF
orientation turns them (a third of the test split): the outlines are drawn
on the turned image, which indecis does not turn, so they are written
upright into out-dir/images/.
"""

import glob
import json
import math
import os
import sys
from collections import defaultdict

from PIL import Image, ImageOps

SPECIAL = ("%NA%", "%SC%", "%math%")


def points(w):
    p = w["polygon"]
    return [(p[f"x{i}"], p[f"y{i}"]) for i in range(4)]


def slant(words):
    """Degrees, folded to (-90, 90]."""
    if len(words) == 1:
        (x0, y0), (x1, y1) = points(words[0])[:2]
    else:
        c = [(sum(x for x, _ in points(w)) / 4, sum(y for _, y in points(w)) / 4) for w in (words[0], words[-1])]
        (x0, y0), (x1, y1) = c
    deg = math.degrees(math.atan2(y1 - y0, x1 - x0))
    while deg > 90:
        deg -= 180
    while deg <= -90:
        deg += 180
    return deg


def main():
    src, out = sys.argv[1], sys.argv[2]
    max_deg = float(sys.argv[3]) if len(sys.argv) > 3 else 3.0
    os.makedirs(out, exist_ok=True)
    n_lines = n_pages = n_hw = n_slanted = 0
    with open(os.path.join(out, "lines.jsonl"), "w", encoding="utf-8") as lf, \
            open(os.path.join(out, "pages.jsonl"), "w", encoding="utf-8") as pf:
        for ann in sorted(glob.glob(os.path.join(src, "*.json"))):
            image = os.path.abspath(ann[:-5] + ".jpg")
            if not os.path.exists(image):
                continue
            im = Image.open(image)
            if im.getexif().get(0x0112, 1) not in (0, 1):
                os.makedirs(os.path.join(out, "images"), exist_ok=True)
                upright = os.path.abspath(os.path.join(out, "images", os.path.basename(image)[:-4] + ".png"))
                ImageOps.exif_transpose(im).convert("L").save(upright)
                image = upright
            lines = defaultdict(list)
            for w in json.load(open(ann, encoding="utf-8")):
                lines[w["line_idx"]].append(w)
            boxes, texts, level = [], [], True
            for _, words in sorted(lines.items()):
                words.sort(key=lambda w: min(x for x, _ in points(w)))
                pts = [p for w in words for p in points(w)]
                b = [min(x for x, _ in pts), min(y for _, y in pts), max(x for x, _ in pts), max(y for _, y in pts)]
                h = b[3] - b[1]
                deg = slant(words)
                legible = all(w["text"] not in SPECIAL and w["text"].strip() for w in words)
                text = " ".join(" ".join(w["text"] for w in words).split()) if legible else ""
                hw = all(w["type"] == "H" for w in words)
                if abs(deg) > 5:
                    level = False
                boxes.append(b)
                texts.append(text)
                if not (hw and legible):
                    continue
                n_hw += 1
                if abs(deg) > max_deg:
                    n_slanted += 1
                    continue
                if h >= 8 and b[2] - b[0] >= h and text:
                    lf.write(json.dumps({"image": image, "box": b, "text": text,
                                         "meta": {"source": "gnhk"}}, ensure_ascii=False) + "\n")
                    n_lines += 1
            if level and boxes:
                pf.write(json.dumps({"image": image, "boxes": boxes, "texts": texts,
                                     "meta": {"source": "gnhk"}}, ensure_ascii=False) + "\n")
                n_pages += 1
    print(f"gnhk: {n_lines} lines of {n_hw} legible handwritten ({n_slanted} slanted over {max_deg:g}°), "
          f"{n_pages} pages", file=sys.stderr)


if __name__ == "__main__":
    main()
