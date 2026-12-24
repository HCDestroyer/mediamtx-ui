"""Makes the voice that says the time in the booth: playout/hora/hora.opus, every phrase one after another, and
playout/hora/hora.json, where each one is. Run by voice/build.sh, once; the result is committed.

"Son las diez de la mañana" + "con treinta minutos": 24 hours and 60 minutes make every time of the day.
"""
import hashlib
import json
import multiprocessing
import os
import subprocess
import sys

import numpy as np
import onnxruntime
from piper_tts import PiperVoice, SynthesisConfig

UNITS = ["", "un", "dos", "tres", "cuatro", "cinco", "seis", "siete", "ocho", "nueve", "diez", "once", "doce", "trece",
         "catorce", "quince", "dieciséis", "diecisiete", "dieciocho", "diecinueve", "veinte", "veintiún", "veintidós",
         "veintitrés", "veinticuatro", "veinticinco", "veintiséis", "veintisiete", "veintiocho", "veintinueve"]
TENS = {3: "treinta", 4: "cuarenta", 5: "cincuenta"}


def number(n):
    if n < 30:
        return UNITS[n]
    return TENS[n // 10] + (" y " + UNITS[n % 10] if n % 10 else "")


def hour(h):
    part = "de la madrugada" if 1 <= h <= 5 else "de la mañana" if 6 <= h <= 11 else "del mediodía" if h == 12 else \
        "de la tarde" if 13 <= h <= 18 else "de la noche"
    n = h % 12 or 12
    return ("Es la una " if n == 1 else "Son las " + number(n) + " ") + part


def minute(m):
    return "en punto" if m == 0 else "con un minuto" if m == 1 else "con " + number(m) + " minutos"


def trim(x, rate):
    """Takes the silence off both ends, leaving a breath."""
    loud = np.flatnonzero(np.abs(x) > 0.012)
    a, b = max(0, loud[0] - rate // 50), min(len(x), loud[-1] + rate // 12)
    y = x[a:b].copy()
    n = rate // 100
    y[:n] *= np.linspace(0, 1, n)
    y[-n:] *= np.linspace(1, 0, n)
    return y


def level(x, rate):
    """The same strength for every phrase: RMS of what is spoken, without passing full scale."""
    win = rate // 20
    p = np.array([np.mean(x[i:i + win] ** 2) for i in range(0, max(1, len(x) - win), win)])
    rms = np.sqrt(np.mean(p[p > p.max() / 100]))
    g = 0.12 / rms
    y = x * g
    return np.tanh(y / 0.89) * 0.89 if np.abs(y).max() > 0.89 else y


voice = PiperVoice.load(sys.argv[1])
options = onnxruntime.SessionOptions()
options.intra_op_num_threads = 1  # each process of the pool uses one
voice.session = onnxruntime.InferenceSession(sys.argv[1], options, providers=["CPUExecutionProvider"])
out = sys.argv[2]
rate = voice.config.sample_rate
# Little chance in the voice: a radio's clock always sounds the same.
conf = SynthesisConfig(length_scale=1.0, noise_scale=0.4, noise_w_scale=0.2)


def split(x, share):
    """Where the pause of the comma is: the longest silence near where the sounds before it should end."""
    win = rate // 200
    e = np.array([np.sqrt(np.mean(x[i:i + win] ** 2)) for i in range(0, len(x) - win, win)])
    loud = np.flatnonzero(e > 0.012)
    a, b = loud[0], loud[-1]
    want, best, start = a + (b - a) * share, (0, 0.0), None
    for i in range(a, b + 1):
        if e[i] <= 0.012:
            start = i if start is None else start
        elif start is not None:
            middle, secs = (start + i) // 2, (i - start) * win / rate
            if abs(middle - want) * win / rate < 0.45 and secs > best[1]:
                best = (middle, secs)
            start = None
    return best[0] * win, best[1]


def takes(job):
    """Says a whole sentence some times and cuts it at its comma. A short piece said alone comes out dragged."""
    text, half, said = job
    kept = os.path.join(sys.argv[3], hashlib.sha1(text.encode()).hexdigest()[:16] + ".npz")
    if not os.path.exists(kept):
        np.savez(kept, *[np.concatenate([c.audio_float_array for c in voice.synthesize(text, syn_config=conf)]) for _ in range(4)])
    n, whole = sounds(said), sounds(text)
    got = []
    for x in np.load(kept).values():
        at, pause = split(x, n / whole if half == 0 else 1 - n / whole)
        if pause >= 0.03:
            got.append(trim(x[:at] if half == 0 else x[at:], rate))
    return got, n


def sounds(text):
    return sum(len([p for p in s if p.isalpha()]) for s in voice.phonemize(text))


jobs = {f"h{h:02d}": (hour(h) + ", con treinta minutos.", 0, hour(h)) for h in range(24)}
jobs |= {f"m{m:02d}": ("Son las diez de la mañana, " + minute(m) + ".", 1, minute(m)) for m in range(60)}
with multiprocessing.Pool(6) as pool:
    pieces = dict(zip(jobs, pool.map(takes, jobs.values(), 2)))
bad = []
# The take whose length is what its sounds ask for, by the pace of all of them.
for kind in "hm":
    keys = [k for k in pieces if k[0] == kind]
    n = np.array([pieces[k][1] for k in keys for _ in pieces[k][0]], float)
    d = np.array([len(x) / rate for k in keys for x in pieces[k][0]])
    b, a = np.polyfit(n, d, 1)
    for k in keys:
        want = a + b * pieces[k][1]
        if not pieces[k][0]:
            print(k, "has no pause")
            bad.append(k)
            continue
        x = min(pieces[k][0], key=lambda y: abs(len(y) / rate - want))
        print(k, round(len(x) / rate, 2), "of", round(want, 2), f"({len(pieces[k][0])} takes)")
        if abs(len(x) / rate - want) > 0.35:
            bad.append(k)
        pieces[k] = level(x, rate)
if bad:
    sys.exit("came out badly: " + " ".join(bad))
sound, places, at = [], {}, 0
gap = np.zeros(rate // 5, np.float32)
for key, x in pieces.items():
    places[key] = [round(at / rate, 4), round(len(x) / rate, 4)]
    sound += [x, gap]
    at += len(x) + len(gap)
raw = np.concatenate(sound).astype("<f4").tobytes()
subprocess.run(["ffmpeg", "-v", "error", "-y", "-f", "f32le", "-ar", str(rate), "-ac", "1", "-i", "-", "-c:a", "libopus",
                "-b:a", "48k", "-application", "voip", out + "/hora.opus"], input=raw, check=True)
json.dump(places, open(out + "/hora.json", "w"), separators=(",", ":"))
