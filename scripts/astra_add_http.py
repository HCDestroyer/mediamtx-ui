#!/usr/bin/env python3
"""Add an HTTP output to every Astra stream (next to its udp:// one), for the IPTV server.

    python3 astra_add_http.py astra_unido.json --ip 192.168.250.2 --base-port 8800 -o astra_con_http.json

Each stream gets http://IP:BASEPORT+lcn/play.m3u8, so channel 12 is on port 8812. A stream without an lcn, or with an
lcn already used by another stream, gets the next free number after the highest lcn; they are listed. Streams that
already have an http:// output on that IP are left alone, so the script can be run again. The input file is not changed.
"""
import argparse
import copy
import json
import sys


def url_of(o):
    return o.get("url", "") if isinstance(o, dict) else str(o)


def add_http(doc, ip, base, path="play.m3u8"):
    doc = copy.deepcopy(doc)
    streams = doc.get("make_stream", [])
    notes, table, used = [], [], set()
    lcns = {}
    for s in streams:
        try:
            lcns[s["id"]] = int(str(s.get("lcn", "")).strip())
        except ValueError:
            pass
    nxt = max(lcns.values(), default=0) + 1
    for s in streams:
        outs = list(s.get("output") or [])
        if not any(url_of(o).startswith("udp://") for o in outs):
            notes.append("%s: no tiene salida udp; se omite" % s["id"])
            continue
        mine = [o for o in outs if url_of(o).startswith("http://%s:" % ip)]
        if mine:
            port = url_of(mine[0]).split(":")[2].split("/")[0]
            if port.isdigit():
                used.add(int(port) - base)
            notes.append("%s: ya tiene una salida http en %s; no se toca" % (s["id"], ip))
            continue
        n = lcns.get(s["id"])
        if n is None or n in used:
            why = "sin lcn" if n is None else "lcn %d repetido" % n
            n = nxt
            nxt += 1
            notes.append("%s: %s; usa el numero %d" % (s["id"], why, n))
        used.add(n)
        port = base + n
        if not 1 <= port <= 65535:
            notes.append("%s: el puerto %d no es valido; se omite" % (s["id"], port))
            continue
        outs.append("http://%s:%d/%s" % (ip, port, path))
        s["output"] = outs
        table.append((port, s["id"], s.get("name", "")))
    return doc, notes, table


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("input")
    ap.add_argument("--ip", required=True, help="address Astra listens on for the IPTV server")
    ap.add_argument("--base-port", type=int, required=True)
    ap.add_argument("-o", "--out", default="astra_con_http.json")
    a = ap.parse_args(argv)
    with open(a.input, encoding="utf-8") as f:
        doc = json.load(f)
    out, notes, table = add_http(doc, a.ip, a.base_port)
    with open(a.out, "w", encoding="utf-8") as f:
        json.dump(out, f, indent=4, ensure_ascii=False)
        f.write("\n")
    lst = a.out.rsplit(".", 1)[0] + "_puertos.txt"
    with open(lst, "w", encoding="utf-8") as f:
        f.write("puerto  id  nombre\n" + "\n".join("%d  %s  %s" % r for r in sorted(table)) + "\n")
    print("salidas http agregadas: %d -> %s (puertos en %s)" % (len(table), a.out, lst))
    for n in notes:
        print("- " + n)


if __name__ == "__main__":
    sys.exit(main())
