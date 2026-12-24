"""Listens to every sentence of say.py and finds where its hour ends: cut.py <folder> -> <folder>/cuts.json.
A sentence is good when what is heard is what it should say. The cut is the longest silence before the minutes."""
import glob
import json
import os
import re
import sys
import unicodedata

import numpy as np
from faster_whisper import WhisperModel
from phrases import hour, minute, number, read

RATE = 16000
NUMBERS = {number(n): str(n) for n in range(1, 60)}


def plain(s):
    """What was heard and what was asked for, written the same way: digits, without accents or commas."""
    s = re.sub(r"\b(\d+):(\d+)\b", lambda m: m[1] + (f" con {int(m[2])} minutos" if int(m[2]) else ""), s.lower())
    s = " ".join(re.sub(r"[^\w\s]", " ", s).split())
    for w in sorted(NUMBERS, key=len, reverse=True):
        s = re.sub(rf"\b{w}\b", NUMBERS[w], s)
    s = re.sub(r"\buna?\b", "1", s)
    return unicodedata.normalize("NFD", s).encode("ascii", "ignore").decode()


def silence(x, a, b):
    """The longest quiet stretch of x between the seconds a and b: its ends and how quiet it gets."""
    step = 0.005
    e = np.array([np.sqrt(np.mean(x[int(t * RATE):int(t * RATE) + RATE // 50] ** 2)) for t in np.arange(a, b, step)])
    quiet = e < max(0.012, e.min() * 1.5)
    best, start = (0, int(e.argmin()), int(e.argmin())), None
    for k in range(len(quiet) + 1):
        if k < len(quiet) and quiet[k]:
            start = k if start is None else start
        elif start is not None:
            best, start = max(best, (k - start, start, k - 1)), None
    return round(a + best[1] * step + 0.01, 3), round(a + best[2] * step + 0.01, 3), round(float(e.min()), 4)


if __name__ == "__main__":
    folder = sys.argv[1]
    path = folder + "/cuts.json"
    done = json.load(open(path)) if os.path.exists(path) else {}
    model = WhisperModel("small", device="cpu", compute_type="int8", cpu_threads=6, download_root=os.environ.get("WHISPER"))
    lead = 0.3  # seconds of silence before what it listens to: it misses a first word that comes at once
    for f in sorted(glob.glob(folder + "/*.wav")):
        name = os.path.basename(f)[:-4]
        if name in done:
            continue
        h, m = map(int, name.split("-")[1:])
        x = read(f, RATE)
        padded = np.concatenate([np.zeros(int(lead * RATE), np.float32), x, np.zeros(RATE // 2, np.float32)])
        words = [w for s in model.transcribe(padded, language="es", beam_size=3, word_timestamps=True,
                                             condition_on_previous_text=False)[0] for w in s.words]
        heard = " ".join(w.word.strip() for w in words)
        one = {"ok": plain(heard) == plain(f"{hour(h)} {minute(m)}"), "heard": heard}
        first = max((i for i, w in enumerate(words) if plain(w.word) in ("con", "en")), default=0)
        if first and one["ok"]:
            one["from"], one["to"], one["quiet"] = silence(x, words[first - 1].start - lead + 0.12, words[first].end - lead)
            one["ok"] = one["quiet"] < 0.02
        else:
            one["ok"] = False
        done[name] = one
        json.dump(done, open(path, "w"), indent=1)
        print(name, "ok" if one["ok"] else "BAD", heard, flush=True)
