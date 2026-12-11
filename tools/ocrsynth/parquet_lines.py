"""Line images of a Hugging Face parquet split (columns image, text), as
Teklia publishes RIMES 2011 and IAM (Teklia/RIMES-2011-line,
Teklia/IAM-line).

    tools/oracle/.venv/bin/python tools/ocrsynth/parquet_lines.py [-detok] test.parquet out-dir source-name

-detok joins the tokens of IAM's transcriptions as they were written:
"it 's a start , " becomes "it's a start, ".

Writes each line image to out-dir/images/ and out-dir/lines.jsonl
(ocr.Sample without a box: the image is the line). Neither RIMES nor IAM
may train a model published under MIT (their terms are research only,
whatever the license of the repackaging): evaluation on this machine,
never versioned.
"""

import io
import json
import os
import re
import sys

import pyarrow.parquet as pq
from PIL import Image


def detok(text):
    """IAM's words and punctuation, separated by spaces, joined again."""
    t = re.sub(r" ([,.;:!?)\]])", r"\1", text)
    t = re.sub(r"([(\[]) ", r"\1", t)
    t = re.sub(r" (n't|'s|'re|'ve|'ll|'d|'m)\b", r"\1", t)
    # Straight double quotes: opening ones take the next word, closing
    # ones the previous.
    parts, out, open_ = t.split('"'), [], True
    for i, p in enumerate(parts):
        if i > 0:
            if open_:
                out[-1] = out[-1].rstrip(" ") + (" " if out[-1].strip() else "")
                out.append('"')
                p = p.lstrip(" ")
            else:
                out[-1] = out[-1].rstrip(" ")
                out.append('"')
            open_ = not open_
        out.append(p)
    return " ".join("".join(out).split())


def main():
    args = sys.argv[1:]
    tok = "-detok" in args
    if tok:
        args.remove("-detok")
    src, out, source = args
    os.makedirs(os.path.join(out, "images"), exist_ok=True)
    rows = pq.read_table(src, columns=["image", "text"]).to_pylist()
    n = 0
    with open(os.path.join(out, "lines.jsonl"), "w", encoding="utf-8") as f:
        for i, r in enumerate(rows):
            text = " ".join(r["text"].split())
            if tok:
                text = detok(text)
            if not text:
                continue
            name = os.path.join("images", f"{i:05d}.png")
            Image.open(io.BytesIO(r["image"]["bytes"])).convert("L").save(os.path.join(out, name))
            f.write(json.dumps({"image": name, "text": text, "meta": {"source": source}}, ensure_ascii=False) + "\n")
            n += 1
    print(f"{source}: {n} lines", file=sys.stderr)


if __name__ == "__main__":
    main()
