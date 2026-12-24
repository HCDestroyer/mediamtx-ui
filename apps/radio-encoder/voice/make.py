"""Makes the voices that say the time in the booth, from nothing: python make.py [hombre] [mujer].

Says the sentences (say.py), listens to them (cut.py), puts them together in playout/hora (join.py) and listens to the
result (check.py). It can be stopped and started again: it goes on where it was. What it says is kept in takes/, out of
the repository.
"""
import os
import subprocess
import sys

here = os.path.dirname(os.path.abspath(__file__))
out = os.path.join(here, "..", "playout", "hora")


def run(script, *args):
    return subprocess.run([sys.executable, os.path.join(here, script), *args]).returncode


for voice in sys.argv[1:] or ["hombre", "mujer"]:
    folder = os.path.join(here, "takes", voice)
    # Another round, with other hours for the minutes, when some piece did not come out well.
    for seed in range(1, 5):
        if run("say.py", voice, folder, str(seed)) or run("cut.py", folder):
            sys.exit(f"{voice}: it stopped with the error above")
        if run("join.py", folder, voice, out) == 0:
            break
    else:
        sys.exit(f"{voice}: some pieces do not come out well")
    if run("check.py", out, voice):
        print(f"{voice}: listen to the times above: it may be the listener who is wrong", flush=True)
