#!/usr/bin/env python3
"""Add an HTTP output to every Astra stream (next to its udp:// one), for the IPTV server.

    python3 astra_add_http.py astra_unido.json --ip 192.168.250.2 --base-port 8800 -o astra_con_http.json

Each stream gets http://IP:BASEPORT+N/play.m3u8 where N is the channel number, the same one its multicast address
carries (239.255.1.12 gives 12, so port 8812); without that, its lcn, then the digits of its id. A stream with no
number, or one already used by another stream, gets the next free number after the highest; they are listed. Streams that
already have an http:// output on that IP are left alone, so the script can be run again. The input file is not changed.
"""
import argparse
import copy
import json
import re
import sys


def url_of(o):
    return o.get("url", "") if isinstance(o, dict) else str(o)


def channel_number(s):
    for o in s.get("output") or []:
        m = re.match(r"^udp://(?:[^@/]*@)?239\.255\.1\.(\d+):", url_of(o))
        if m:
            return int(m.group(1))
    lcn = str(s.get("lcn", "")).strip()
    if lcn.isdigit() and int(lcn) > 0:
        return int(lcn)
    m = re.search(r"(\d+)$", str(s.get("id", "")))
    return int(m.group(1)) if m and int(m.group(1)) > 0 else None


def add_http(doc, ip, base, path="play.m3u8"):
    doc = copy.deepcopy(doc)
    streams = doc.get("make_stream", [])
    notes, table, used = [], [], set()
    lcns = {}
    for s in streams:
        n = channel_number(s)
        if n is not None:
            lcns[s["id"]] = n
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
            why = "sin numero de canal" if n is None else "numero %d repetido" % n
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
