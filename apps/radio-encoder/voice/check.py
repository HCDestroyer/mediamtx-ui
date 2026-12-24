"""Listens to a finished voice as the booth joins it, every hour and every minute: check.py <out> <voice>. Ends with an
error, telling what was heard, when some time is not heard whole."""
import json
import os
import sys

import numpy as np
from cut import RATE, plain
from faster_whisper import WhisperModel
from phrases import hour, minute, read

out, voice = sys.argv[1:3]
x, at = read(f"{out}/{voice}.opus", RATE), json.load(open(f"{out}/{voice}.json"))
model = WhisperModel("small", device="cpu", compute_type="int8", cpu_threads=6, download_root=os.environ.get("WHISPER"))
piece = lambda k: x[int(at[k][0] * RATE):int(sum(at[k]) * RATE)]
bad = 0
for h, m in [(h, (h * 7 + 3) % 60) for h in range(24)] + [(m % 24, m) for m in range(60)]:
    said = np.concatenate([np.zeros(4800, np.float32), piece(f"h{h:02d}"), piece(f"m{m:02d}"), np.zeros(8000, np.float32)])
    heard = " ".join(s.text for s in model.transcribe(said, language="es", beam_size=3, condition_on_previous_text=False)[0])
    if plain(heard) != plain(f"{hour(h)} {minute(m)}"):
        bad += 1
        print(f"{h:02d}:{m:02d} should be «{hour(h)} {minute(m)}», heard «{heard.strip()}»", flush=True)
print(f"{voice}: {84 - bad} of 84 heard whole")
sys.exit(bad > 0)
