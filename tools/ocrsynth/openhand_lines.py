"""Lines of OpenHand-Synth (huggingface.co/datasets/to-be/OpenHand-Synth,
CC BY 4.0): synthetic handwriting in 15 languages of the Latin script, one
to a few lines per image.

    python3 tools/ocrsynth/openhand_lines.py train/data-00000-of-00014.arrow out-dir

Writes out-dir/data-00000.jsonl (ocr.Sample) and the images under
out-dir/img. An image of several lines is cut at the emptiest rows between
them, and dropped when ink runs across a cut (lines whose letters touch);
so are the images that the set's own check read with more than 15% of
errors (the synthesis wrote another text). Needs pyarrow, numpy and Pillow.
"""
import io
import json
import os
import sys

import numpy as np
import pyarrow as pa
from PIL import Image


def cut_rows(rows, k):
    """The rows where an image of k lines is cut, from its ink per row: its
    first and last inked rows and, between two lines, the emptiest row near
    an even split. None when ink runs across a cut, or when the lines are
too thin to look for one."""
    ys = np.nonzero(rows)[0]
    if len(ys) == 0:
        return None
    y0, y1 = int(ys[0]), int(ys[-1]) + 1
    smooth = np.convolve(rows, np.ones(5) / 5, "same")
    pitch = (y1 - y0) / k
    cuts = [y0]
    for i in range(1, k):
        c = y0 + i * pitch
        lo, hi = int(c - 0.4 * pitch), int(c + 0.4 * pitch)
        if hi <= lo:
            return None
        y = lo + int(np.argmin(smooth[lo:hi]))
        if smooth[y] > 0.25 * smooth[y0:y1].max():
            return None
        cuts.append(y)
    return cuts + [y1]


def main():
    src, out = sys.argv[1], sys.argv[2]
    os.makedirs(os.path.join(out, "img"), exist_ok=True)
    name = os.path.basename(src).split("-of-")[0]
    n = dropped = 0
    with open(os.path.join(out, name + ".jsonl"), "w", encoding="utf-8") as f:
        for bi, batch in enumerate(pa.ipc.open_stream(src)):
            for ri, r in enumerate(batch.to_pylist()):
                # The texts write a line break as a backslash and an n.
                texts = [t.strip() for t in r["text"].replace("\\n", "\n").split("\n") if t.strip()]
                if not texts or (r["cer"] is not None and r["cer"] > 0.15):
                    dropped += 1
                    continue
                im = Image.open(io.BytesIO(r["image"]["bytes"])).convert("L")
                a = np.asarray(im).astype(np.int32)
                ink = a < np.median(a) - 60
                cuts = cut_rows(ink.sum(1).astype(float), len(texts))
                if cuts is None:
                    dropped += 1
                    continue
                path = os.path.abspath(os.path.join(out, "img", f"{name}-{bi:03d}-{ri:05d}.png"))
                im.save(path)
                for i, t in enumerate(texts):
                    band = ink[cuts[i]:cuts[i + 1]]
                    xs = np.nonzero(band.sum(0))[0]
                    ys = np.nonzero(band.sum(1))[0]
                    if len(xs) == 0 or len(ys) < 8:
                        continue
                    box = [int(xs[0]), cuts[i] + int(ys[0]), int(xs[-1]) + 1, cuts[i] + int(ys[-1]) + 1]
                    if box[2] - box[0] < box[3] - box[1]:
                        continue
                    f.write(json.dumps({"image": path, "box": box, "text": t,
                                        "meta": {"source": "openhand", "lang": r["language"]}},
                                       ensure_ascii=False) + "\n")
                    n += 1
    print(f"{name}: {n} lines, {dropped} images dropped")


if __name__ == "__main__":
    main()
