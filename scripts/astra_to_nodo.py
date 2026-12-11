#!/usr/bin/env python3
"""Reduce an Astra JSON export to what Nodo imports, with UDP outputs only.

    python3 astra_to_nodo.py astra_unido.json -o para_nodo.json

Keeps make_stream (outputs limited to udp://), dvb_tune and softcam. Everything else is left out on purpose: users and
their password hashes, settings and the InfluxDB token never need to reach Nodo. Streams left without a udp output are
kept (Nodo still serves them over HTTP play) and listed. Nothing is changed in the input file.
"""
import argparse
import json
import sys


def url_of(o):
    return o.get("url", "") if isinstance(o, dict) else str(o)


def reduce_doc(doc):
    streams, notes = [], []
    for s in doc.get("make_stream", []):
        s = dict(s)
        outs = [o for o in (s.get("output") or []) if url_of(o).startswith("udp://")]
        dropped = len(s.get("output") or []) - len(outs)
        if dropped:
            notes.append("%s: %d salida(s) que no son udp quitadas" % (s.get("id"), dropped))
        if not outs:
            notes.append("%s: sin salida udp" % s.get("id"))
        s["output"] = outs
        streams.append(s)
    return {"make_stream": streams, "dvb_tune": doc.get("dvb_tune", []), "softcam": doc.get("softcam", [])}, notes


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("input")
    ap.add_argument("-o", "--out", default="para_nodo.json")
    ap.add_argument("--no-softcam-secrets", action="store_true", help="remove softcam passwords and keys (enter them in the panel)")
    a = ap.parse_args(argv)
    with open(a.input, encoding="utf-8") as f:
        doc = json.load(f)
    out, notes = reduce_doc(doc)
    if a.no_softcam_secrets:
        for c in out["softcam"]:
            c.pop("pass", None)
            c.pop("password", None)
            c.pop("key", None)
    with open(a.out, "w", encoding="utf-8") as f:
        json.dump(out, f, indent=2, ensure_ascii=False)
        f.write("\n")
    print("servicios: %d, receptores: %d, softcam: %d -> %s" % (len(out["make_stream"]), len(out["dvb_tune"]), len(out["softcam"]), a.out))
    for n in notes:
        print("- " + n)


if __name__ == "__main__":
    sys.exit(main())
