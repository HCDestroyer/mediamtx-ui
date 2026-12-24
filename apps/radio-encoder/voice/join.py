"""Puts the pieces of a voice one after another: join.py <folder> <voice> <out> -> <out>/<voice>.opus and, where each
piece is, <out>/<voice>.json. Ends with an error, naming them, when some hour or minute has no good sentence."""
import json
import re
import subprocess
import sys

import numpy as np
from phrases import read

RATE = 24000
LUFS = -16
PAUSE = 0.14  # seconds between the hour and the minutes
# A light touch of a station's microphone.
RADIO = ("highpass=f=60,bass=g=2:f=130:w=0.8,equalizer=f=350:t=q:w=1:g=-1.5,equalizer=f=4200:t=q:w=0.8:g=2,"
         "acompressor=threshold=0.09:ratio=2.5:attack=6:release=130:makeup=1.5,alimiter=limit=0.89:level=false")

folder, voice, out = sys.argv[1:4]
cuts = json.load(open(folder + "/cuts.json"))


def level(x):
    """The same strength for every piece: the RMS of what is spoken."""
    win = RATE // 20
    p = np.array([np.mean(x[i:i + win] ** 2) for i in range(0, max(1, len(x) - win), win)])
    return x * (0.12 / np.sqrt(np.mean(p[p > p.max() / 100])))


def tidy(x, after):
    """Without the silence at the end that is outside, with half the pause at the other, and soft edges."""
    loud = np.flatnonzero(np.abs(x) > 0.01)
    room = int(PAUSE / 2 * RATE)
    head, tail = (room, RATE // 12) if after else (RATE // 50, room)
    x = np.concatenate([np.zeros(room, np.float32), x, np.zeros(max(room, RATE // 12), np.float32)])
    y = x[loud[0] + room - head:loud[-1] + room + tail].copy()
    n = RATE // 200
    y[:n] *= np.linspace(0, 1, n)
    y[-n:] *= np.linspace(1, 0, n)
    return level(y)


pieces = {f"h{h:02d}": [] for h in range(24)} | {f"m{m:02d}": [] for m in range(60)}
for name, c in cuts.items():
    if c["ok"]:
        _, h, m = name.split("-")
        x, at = read(f"{folder}/{name}.wav", RATE), int((c["from"] + c["to"]) / 2 * RATE)
        pieces["h" + h].append(tidy(x[:at], False))
        pieces["m" + m].append(tidy(x[at:], True))
missing = [k for k, v in pieces.items() if not v]
if missing:
    sys.exit("no good sentence for " + " ".join(missing) + ": say them again with another seed")
sound, places, at = [], {}, 0
for key, takes in pieces.items():
    x = sorted(takes, key=len)[len(takes) // 2]  # neither the hurried one nor the dragged one
    places[key] = [round(at / RATE, 4), round(len(x) / RATE, 4)]
    x = np.concatenate([x, np.zeros(RATE // 4, np.float32)])
    sound.append(x)
    at += len(x)
raw = np.concatenate(sound).astype("<f4").tobytes()
source = ["ffmpeg", "-hide_banner", "-nostats", "-y", "-f", "f32le", "-ar", str(RATE), "-ac", "1", "-i", "-", "-af"]
# To the station's loudness, which is what the booth expects of it (TestTimeVoiceIsLevel).
heard = subprocess.run([*source, f"aresample=48000,{RADIO},ebur128", "-f", "null", "-"], input=raw, capture_output=True, check=True)
lufs = float(re.findall(rb"I:\s+(-?[\d.]+) LUFS", heard.stderr)[-1])
subprocess.run([*source, f"aresample=48000,{RADIO},volume={LUFS - lufs:.2f}dB,alimiter=limit=0.89:level=false", "-c:a", "libopus",
                "-b:a", "48k", "-application", "voip", f"{out}/{voice}.opus"], input=raw, capture_output=True, check=True)
json.dump(places, open(f"{out}/{voice}.json", "w"), separators=(",", ":"))
print(f"{out}/{voice}.opus: {at / RATE:.0f} s, {len(cuts)} sentences, {sum(not c['ok'] for c in cuts.values())} not used")
