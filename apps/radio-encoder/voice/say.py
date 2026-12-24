"""Says the 60 sentences that hold every hour and every minute, all in one voice: say.py <voice> <folder> <seed>.
Leaves <folder>/<seed>-<hour>-<minute>.wav; what is already there is not said again.

<voice>.json is the voice: its description, one sentence it said and that sentence's sound as the model's codes. The
model goes on from there, so every sentence is the same person's.
"""
import json
import os
import sys
import time

import soundfile as sf
import torch
from phrases import hour, minute
from quick import quick
from qwen_tts import Qwen3TTSModel

BATCH = 10  # sentences at a time: they take little longer than one

here = os.path.dirname(os.path.abspath(__file__))
voice = json.load(open(f"{here}/{sys.argv[1]}.json", encoding="utf-8"))
out, seed = sys.argv[2], int(sys.argv[3])
os.makedirs(out, exist_ok=True)
# MODEL is a folder with the model already downloaded; without it, it is downloaded (4.5 GB) and kept by Hugging Face.
gpu = torch.cuda.is_available()
print("with the graphics card " + torch.cuda.get_device_name(0) if gpu else "with the processor: slow, some 25 minutes", flush=True)
tts = Qwen3TTSModel.from_pretrained(os.environ.get("MODEL") or "Qwen/Qwen3-TTS-12Hz-1.7B-VoiceDesign",
                                    device_map="cuda:0" if gpu else "cpu", dtype=torch.bfloat16)
if not gpu:
    torch.set_num_threads(6)
    quick(tts)
model = tts.model
model.generate_speaker_prompt = lambda p: [None] * len(p["ref_code"])  # there is no recording of a person to imitate
code = torch.tensor(voice["codes"]).to(model.talker.device)
ids = lambda build, text: tts._tokenize_texts([build(text)])[0]
said, described = ids(tts._build_ref_text, voice["said"]), ids(tts._build_instruct_text, voice["voice"])
# 7 has no common divisor with 24: every hour comes two or three times.
todo = [x for x in (((m * 7 + seed) % 24, m) for m in range(60)) if not os.path.exists(f"{out}/{seed}-{x[0]:02d}-{x[1]:02d}.wav")]
for i in range(0, len(todo), BATCH):
    part, start = todo[i:i + BATCH], time.time()
    n = len(part)
    torch.manual_seed(seed * 1000 + i)
    with torch.no_grad():
        codes, _ = model.generate(
            input_ids=[ids(tts._build_assistant_text, f"{hour(h)}, {minute(m)}.") for h, m in part],
            instruct_ids=[described] * n, ref_ids=[said] * n, languages=["Spanish"] * n, non_streaming_mode=True,
            voice_clone_prompt={"ref_code": [code] * n, "x_vector_only_mode": [False] * n, "icl_mode": [True] * n},
            **tts._merge_generate_kwargs(max_new_tokens=90, temperature=0.7, subtalker_temperature=0.7))
        for (h, m), c in zip(part, codes):  # one by one: decoding takes a lot of memory
            wav, rate = model.speech_tokenizer.decode([{"audio_codes": torch.cat([code, c.to(code.device)])}])
            wav = wav[0][int(len(code) / (len(code) + len(c)) * len(wav[0])):]
            sf.write(f"{out}/{seed}-{h:02d}-{m:02d}.wav", wav, rate)
    print(f"{i + n} of {len(todo)}, {time.time() - start:.0f} s", flush=True)
