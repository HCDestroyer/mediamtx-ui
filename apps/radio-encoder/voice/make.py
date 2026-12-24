"""Makes the voice that says the time in the booth: playout/hora/hora.opus, every phrase one after another, and
playout/hora/hora.json, where each one is. Run by voice/build.sh, once; the result is committed.

"Son las diez de la mañana" + "con treinta minutos": 24 hours and 60 minutes make every time of the day.
"""
import hashlib
import json
import multiprocessing
import os
import pickle
import subprocess
import sys

import numpy as np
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


def level(x, rate):
    """The same strength for every phrase: RMS of what is spoken, without passing full scale."""
    win = rate // 20
    p = np.array([np.mean(x[i:i + win] ** 2) for i in range(0, max(1, len(x) - win), win)])
    rms = np.sqrt(np.mean(p[p > p.max() / 100]))
    return x * (0.12 / rms)


# DEPTH lowers the voice, its pitch and its body together, by playing it slower: a bigger man.
DEPTH = float(os.environ.get("DEPTH", "0.75"))
# PACE makes him say it quicker before that, so that the deep voice flows instead of dragging.
PACE = float(os.environ.get("PACE", "0.84"))
# RADIO is what a station's microphone does: weight below, less nose, presence above, and an even strength.
RADIO = ("highpass=f=55,bass=g=6:f=125:w=0.8,equalizer=f=420:t=q:w=1:g=-2.5,equalizer=f=3200:t=q:w=0.9:g=3.5,"
         "acompressor=threshold=0.09:ratio=3:attack=8:release=160:makeup=1.6,alimiter=limit=0.89:level=false")
TAKES = 8
PAUSE = 0.12  # seconds between the hour and the minutes, as heard

voice = PiperVoice.load(sys.argv[1], include_alignments=True)
out = sys.argv[2]
rate = voice.config.sample_rate
# Little chance in the voice: a radio's clock always sounds the same.
conf = SynthesisConfig(length_scale=PACE, noise_scale=0.4, noise_w_scale=0.2)


def says(text):
    """The takes of a sentence and how long each of its sounds is. They are kept: another DEPTH needs no new ones."""
    kept = os.path.join(sys.argv[3], hashlib.sha1(f"{text}{TAKES}{PACE}".encode()).hexdigest()[:16] + ".pickle")
    if not os.path.exists(kept):
        got = []
        for _ in range(TAKES):
            chunk, = voice.synthesize(text, syn_config=conf, include_alignments=True)
            got.append((chunk.audio_float_array, [(a.phoneme, int(a.num_samples)) for a in chunk.phoneme_alignments]))
        with open(kept + ".new", "wb") as f:
            pickle.dump(got, f)
        os.replace(kept + ".new", kept)
    with open(kept, "rb") as f:
        return pickle.load(f)


def takes(job):
    """Says a whole sentence some times (a short piece said alone comes out dragged) and gives its hour or its minutes,
    cut in the middle of the comma's pause: the voice itself says where each sound is, so no sound is lost."""
    text, half = job
    got = []
    for x, marks in says(text):
        ends = np.cumsum([n for _, n in marks])
        if abs(int(ends[-1]) - len(x)) > rate // 50:
            raise SystemExit(f"{text}: the marks do not add up")
        comma = next(i for i, (p, _) in enumerate(marks) if p == ",")
        a, b = int(ends[comma - 1]), int(ends[comma + (marks[comma + 1][0] == " ")])
        # The quietest moment of the pause, of which only PAUSE is kept.
        win = rate // 100
        spots = range(a, max(a + 1, b - win), win // 4)
        at = min(spots, key=lambda i: float(np.mean(x[i:i + win] ** 2))) + win // 2
        rest = int(PAUSE / 2 * DEPTH * rate)
        if half == 0:
            y, said, end = x[:min(at, a + rest)].copy(), marks[:comma], slice(-win, None)
        else:
            y, said, end = x[max(at, b - rest):].copy(), marks[comma + 1:], slice(0, win)
        quiet = float(np.sqrt(np.mean(y[end] ** 2)))
        y[:win] *= np.linspace(0, 1, win)
        y[-win:] *= np.linspace(1, 0, win)
        short = np.zeros(max(0, rest - (at - a if half == 0 else b - at)), np.float32)
        y = np.concatenate([y, short] if half == 0 else [short, y])
        got.append((y, [(p, n / rate) for p, n in said if p.isalpha()], quiet))
    return got


if __name__ == "__main__":
    jobs = {f"h{h:02d}": (hour(h) + ", con treinta minutos.", 0) for h in range(24)}
    jobs |= {f"m{m:02d}": ("Son las diez de la mañana, " + minute(m) + ".", 1) for m in range(60)}
    with multiprocessing.get_context("fork").Pool(6) as pool:
        pieces = dict(zip(jobs, pool.map(takes, jobs.values(), 2)))
    # The take that says every sound best: none much shorter than that sound usually is.
    usual = {}
    for got in pieces.values():
        for _, said, _ in got:
            for p, secs in said:
                usual.setdefault(p, []).append(secs)
    usual = {p: float(np.median(v)) for p, v in usual.items()}
    bad = []
    for key, got in pieces.items():
        x, said, quiet = min(got, key=lambda t: sum(max(0.0, np.log(usual[p] / max(secs, 1e-3))) for p, secs in t[1]) + 100 * t[2])
        print(key, f"{len(x) / rate / DEPTH:.2f} s, {len(said)} sounds, {quiet:.4f} at the cut")
        if quiet > 0.02:
            bad.append(key)
        pieces[key] = level(x, rate)
    if bad:
        sys.exit("no pause to cut at: " + " ".join(bad))
    # One after another, played slower, through the microphone's chain.
    sound, places, at = [], {}, 0
    gap = np.zeros(rate // 4, np.float32)
    for key, x in pieces.items():
        places[key] = [round(at / rate / DEPTH, 4), round(len(x) / rate / DEPTH, 4)]
        sound += [x, gap]
        at += len(x) + len(gap)
    raw = np.concatenate(sound).astype("<f4").tobytes()
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-f", "f32le", "-ar", str(round(rate * DEPTH)), "-ac", "1", "-i", "-",
                    "-af", f"aresample=48000,{RADIO}", "-c:a", "libopus", "-b:a", "48k", "-application", "voip",
                    out + "/hora.opus"], input=raw, check=True)
    json.dump(places, open(out + "/hora.json", "w"), separators=(",", ":"))
