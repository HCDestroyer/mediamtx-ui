#!/usr/bin/env python3
"""Merge two Astra JSON exports into one and tidy the result.

    python3 astra_merge.py primero.json segundo.json -o astra_unido.json -r informe.md

What it does:
  * Puts the satellite (dvb://) input first in every service of the FIRST file whose first input is an HLS/HTTP
    stream and that has a dvb:// input as a backup (listed in "input" or parked in "_input"). Use --swap all to do
    the same for the second file too, --swap none to skip it.
  * Gives every service its own set_pnr and its own PMT / video / audio PIDs (nobody shares an id).
  * With --udp-only keeps only the udp:// outputs of every service (HTTP play and SRT are served by Nodo from the
    multicast). A service that would be left without any gets a new address udp://eno2@239.255.2.N:1234, listed in the report.
  * Merges softcam servers, dvb_tune receivers, users and settings, and reports every clash (same stream id, same
    channel number, same output address or port, dvb:// receiver missing or disabled, unknown cam).

Nothing is sent anywhere and the input files are never modified. Python 3.8+, standard library only.
Passwords and keys stay in the JSON files; the report never prints them.
"""
import argparse
import copy
import json
import re
import sys
from collections import defaultdict

PID_BASE = 1000      # first block of PIDs; every service gets a block of 10 (PMT, audio, video = +0, +1..., +9)
PNR_BASE = 100       # service ids start here
SWAP_CHOICES = ("first", "all", "none")


def as_list(v):
    if v is None:
        return []
    if isinstance(v, list):
        return list(v)
    return [v]


def url_of(entry):
    return entry["url"] if isinstance(entry, dict) else str(entry)


def is_dvb(u):
    return url_of(u).lower().startswith("dvb://")


def is_http(u):
    return url_of(u).lower().startswith(("http://", "https://"))


def dvb_id(u):
    m = re.match(r"dvb://([^#?/]+)", url_of(u), re.I)
    return m.group(1) if m else ""


def cam_of(u):
    m = re.search(r"[#&]cam=([^&]+)", url_of(u))
    return m.group(1) if m else ""


def lcn_key(s):
    try:
        return (0, int(str(s.get("lcn", "")).strip()), s.get("name", ""))
    except ValueError:
        return (1, 0, s.get("name", ""))


# ---------------------------------------------------------------- swapping

def swap_dvb_first(s):
    """Return True when the service was changed."""
    inputs = as_list(s.get("input"))
    parked = as_list(s.get("_input"))
    if not inputs or not is_http(inputs[0]):
        return False
    dvb_in = [u for u in inputs[1:] if is_dvb(u)]
    dvb_parked = [u for u in parked if is_dvb(u)]
    if not dvb_in and not dvb_parked:
        return False
    rest = [u for u in inputs if not is_dvb(u)]
    s["input"] = dvb_in + dvb_parked + rest
    left = [u for u in parked if not is_dvb(u)]
    if left:
        s["_input"] = left
    else:
        s.pop("_input", None)
    return True


# ---------------------------------------------------------------- PIDs

def split_map(v):
    out = []
    for part in as_list(v):
        out.extend(p.strip() for p in str(part).split(",") if p.strip())
    return out


def renumber(s, k):
    """Give service number k (1-based) its own pnr and PIDs and rewrite map / filter~ to match."""
    base = PID_BASE + 10 * k
    pmt, video = base, base + 9
    audio_pids = iter(range(base + 1, base + 9))
    pnr = PNR_BASE + k
    old_out = {}          # old output PID -> new PID, to translate pairs and filter~
    entries = split_map(s.get("map"))
    had_map = bool(entries)
    new = []
    seen_kinds = set()
    first_audio = None
    for e in entries:
        key, _, val = e.partition("=")
        key, val = key.strip(), val.strip()
        low = key.lower()
        if low == "pmt":
            old_out[val] = str(pmt)
            new.append("pmt=%d" % pmt)
            seen_kinds.add("pmt")
        elif low == "pcr":
            new.append("pcr=%d" % video)
            seen_kinds.add("pcr")
        elif low.startswith("video"):
            old_out[val] = str(video)
            new.append("%s=%d" % (key, video))
            seen_kinds.add("video")
        elif low.startswith("audio"):
            n = next(audio_pids)
            old_out[val] = str(n)
            if first_audio is None:
                first_audio = n
            new.append("%s=%d" % (key, n))
            seen_kinds.add("audio")
        elif low == "pnr":
            new.append("pnr=%d" % pnr)
        elif low == "tsid" or not val:
            new.append(e)
        elif key.isdigit() and val.isdigit():
            new.append(("PAIR", key, val))
        else:
            new.append(e)
    # "257=1641" pairs say "output PID 257 takes input PID 1641": move the output side with the kind entry
    final = []
    for e in new:
        if isinstance(e, tuple):
            _, key, val = e
            final.append("%s=%s" % (old_out.get(key, key), val))
        else:
            final.append(e)
    if "pmt" not in seen_kinds:
        final.insert(0, "pmt=%d" % pmt)
    if "video" not in seen_kinds:
        final.append("video=%d" % video)
    if "audio" not in seen_kinds:
        final.append("audio=%d" % next(audio_pids))
        first_audio = base + 1
    if "pcr" not in seen_kinds:
        final.append("pcr=%d" % video)
    s["map"] = ", ".join(final)
    s["set_pnr"] = str(pnr)
    if "filter~" in s:
        flt = [old_out.get(p, p) for p in split_map(s["filter~"])]
        s["filter~"] = ", ".join(flt)
    return {"pnr": pnr, "pmt": pmt, "video": video, "audio": first_audio or base + 1, "added_map": not had_map}


# ---------------------------------------------------------------- merging

def merge_by(first, second, key, notes, what):
    out = {}
    order = []
    for src, items in (("primero", first), ("segundo", second)):
        for it in items:
            k = it.get(key)
            if k in out:
                if out[k] == it:
                    continue
                notes.append("%s: el id %r existe en los dos archivos con datos distintos; se queda el del %s." % (what, k, "primero"))
                continue
            out[k] = it
            order.append(k)
    return [out[k] for k in order]


def merge_tunes(first, second, notes):
    """Receivers of the second file keep their adapter (it is the machine that works today); the first file's
    enabled receivers are moved to free adapters, because both files number the cards from zero."""
    result = [copy.deepcopy(t) for t in second]
    ids = {t["id"] for t in result}
    used = {int(t["adapter"]) for t in result if t.get("enable", True) and "adapter" in t}
    free = [a for a in range(8) if a not in used]
    for t in first:
        t = copy.deepcopy(t)
        if t["id"] in ids:
            notes.append("dvb_tune: el receptor %s ya existe en el segundo archivo; se queda el del segundo." % t["id"])
            continue
        ids.add(t["id"])
        if t.get("enable", True):
            old = t.get("adapter")
            if not free:
                notes.append("dvb_tune: NO queda adaptador libre para %s; queda deshabilitado." % t["id"])
                t["enable"] = False
            else:
                t["adapter"] = free.pop(0)
                notes.append("dvb_tune: %s (%s) pasa del adaptador %s al %s. REVISA que ese puerto tenga el cable de su polaridad."
                             % (t["id"], t.get("polarization", "?"), old, t["adapter"]))
        result.append(t)
    return result


def check_conflicts(streams, tunes, softcams, notes):
    tune = {t["id"]: t for t in tunes}
    cams = {c["id"] for c in softcams}
    for s in streams:
        for u in as_list(s.get("input")):
            if is_dvb(u):
                did = dvb_id(u)
                t = tune.get(did)
                if t is None:
                    notes.append("%s: usa dvb://%s pero no existe ese receptor en dvb_tune." % (s["id"], did))
                elif not t.get("enable", True):
                    notes.append("%s: usa dvb://%s, que esta DESHABILITADO en dvb_tune." % (s["id"], did))
                c = cam_of(u)
                if c and c not in cams:
                    notes.append("%s: usa cam=%s pero no hay un softcam con ese id." % (s["id"], c))
    lcns = defaultdict(list)
    for s in streams:
        if str(s.get("lcn", "")).strip():
            lcns[str(s["lcn"]).strip().lstrip("0") or "0"].append(s["id"])
    for n, ids in sorted(lcns.items()):
        if len(ids) > 1:
            notes.append("lcn %s repetido en: %s" % (n, ", ".join(ids)))
    outs = defaultdict(list)
    for s in streams:
        for u in as_list(s.get("output")):
            u = url_of(u)
            m = re.match(r"udp://(?:[^@/]*@)?([\d.]+:\d+)", u)
            if m:
                outs["udp " + m.group(1)].append(s["id"])
            m = re.match(r"(?:http|srt)://([^/#?]*)", u)
            if m:
                hostport = m.group(1)
                host, _, port = hostport.rpartition(":")
                key = (u.split(":")[0] + " " + (host or "@") + ":" + port)
                outs[key].append(s["id"])
    for k, ids in sorted(outs.items()):
        if len(set(ids)) > 1:
            notes.append("salida repetida %s en: %s" % (k, ", ".join(sorted(set(ids)))))


def udp_only(streams, notes, iface="eno2", base="239.255.2"):
    """Drop every output that is not udp://. Returns the number of removed outputs."""
    taken = set()
    for s in streams:
        for u in as_list(s.get("output")):
            m = re.match(r"udp://(?:[^@/]*@)?([\d.]+):\d+", url_of(u))
            if m:
                taken.add(m.group(1))
    removed, n = 0, 0
    for s in streams:
        outs = as_list(s.get("output"))
        keep = [u for u in outs if url_of(u).lower().startswith("udp://")]
        removed += len(outs) - len(keep)
        if not keep:
            n += 1
            while "%s.%d" % (base, n) in taken:
                n += 1
            addr = "%s.%d" % (base, n)
            taken.add(addr)
            keep = ["udp://%s@%s:1234" % (iface, addr)]
            notes.append("%s: no tenia salida udp; se le asigno NUEVA udp://%s@%s:1234 (cambiala si ya usas ese rango)." % (s["id"], iface, addr))
        s["output"] = keep
    return removed


def merge(first, second, swap="first", only_udp=False):
    notes, swapped, renamed = [], [], []
    f_streams = copy.deepcopy(first.get("make_stream", []))
    s_streams = copy.deepcopy(second.get("make_stream", []))
    for src, streams in (("primero", f_streams), ("segundo", s_streams)):
        if swap == "all" or (swap == "first" and src == "primero"):
            for s in streams:
                if swap_dvb_first(s):
                    swapped.append((src, s["id"]))
        else:
            for s in streams:
                inputs = as_list(s.get("input"))
                parked = as_list(s.get("_input"))
                if inputs and is_http(inputs[0]) and (any(is_dvb(u) for u in inputs[1:]) or any(is_dvb(u) for u in parked)):
                    notes.append("%s (%s): tiene HLS primero y dvb de respaldo; NO se invirtio (usa --swap all para hacerlo)." % (s["id"], src))
    streams = list(f_streams)
    ids = {s["id"] for s in streams}
    for s in s_streams:
        if s["id"] in ids:
            new_id = s["id"] + "_2"
            while new_id in ids:
                new_id += "_2"
            notes.append("id repetido %r: el del segundo archivo pasa a %r (parece el mismo canal; borra el que sobre)." % (s["id"], new_id))
            renamed.append((s["id"], new_id))
            s["id"] = new_id
        ids.add(s["id"])
        streams.append(s)
    streams.sort(key=lcn_key)
    if only_udp:
        n = udp_only(streams, notes)
        notes.append("salidas http y srt quitadas: %d (solo queda udp)." % n)
    table = []
    for k, s in enumerate(streams, 1):
        row = renumber(s, k)
        row.update(id=s["id"], name=s.get("name", ""), lcn=str(s.get("lcn", "")))
        if row["added_map"]:
            notes.append("%s: no tenia map; se agrego uno (solo el primer video y el primer audio). Revisa si tiene mas pistas." % s["id"])
        table.append(row)
    tunes = merge_tunes(first.get("dvb_tune", []), second.get("dvb_tune", []), notes)
    softcams = merge_by(first.get("softcam", []), second.get("softcam", []), "id", notes, "softcam")
    out = copy.deepcopy(second)
    out["make_stream"] = streams
    out["dvb_tune"] = tunes
    out["softcam"] = softcams
    settings = dict(first.get("settings", {}))
    settings.update(second.get("settings", {}))
    out["settings"] = settings
    users = dict(first.get("users", {}))
    users.update(second.get("users", {}))
    out["users"] = users
    check_conflicts(streams, tunes, softcams, notes)
    return out, table, swapped, notes


def report(table, swapped, notes):
    lines = ["# Informe de la union", ""]
    lines.append("## Canales invertidos (dvb primero): %d" % len(swapped))
    lines += ["- %s (%s)" % (i, src) for src, i in swapped]
    lines += ["", "## Avisos: %d" % len(notes)]
    lines += ["- " + n for n in notes]
    lines += ["", "## Ids asignados (pnr, PMT, video, audio unicos)", "",
              "| lcn | id | nombre | pnr | pmt | video | audio |", "|---|---|---|---|---|---|---|"]
    for r in table:
        lines.append("| %s | %s | %s | %d | %d | %d | %d |" % (r["lcn"], r["id"], r["name"], r["pnr"], r["pmt"], r["video"], r["audio"]))
    return "\n".join(lines) + "\n"


def check_file(doc):
    """Conflict checks on one Astra JSON, as it is (nothing is changed or written). Returns the notes."""
    notes = []
    streams = doc.get("make_stream", [])
    if isinstance(streams, dict):
        streams = [dict(v, id=v.get("id", k)) for k, v in streams.items()]
    check_conflicts(streams, doc.get("dvb_tune", []), doc.get("softcam", []), notes)
    ids = defaultdict(int)
    pnrs = defaultdict(list)
    for s in streams:
        ids[s["id"]] += 1
        if str(s.get("set_pnr", "")).strip():
            pnrs[str(s["set_pnr"]).strip()].append(s["id"])
    notes += ["id repetido: %s" % i for i, n in sorted(ids.items()) if n > 1]
    notes += ["set_pnr %s repetido en: %s" % (p, ", ".join(v)) for p, v in sorted(pnrs.items()) if len(v) > 1]
    active = defaultdict(list)
    for t in doc.get("dvb_tune", []):
        if t.get("enable", True):
            active[t.get("adapter")].append(t["id"])
    notes += ["adaptador %s usado por varios receptores habilitados: %s" % (a, ", ".join(v)) for a, v in sorted(active.items(), key=str) if len(v) > 1]
    return notes


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("first")
    ap.add_argument("second", nargs="?")
    ap.add_argument("--check", action="store_true", help="only look for conflicts in the first file; writes nothing")
    ap.add_argument("-o", "--out", default="astra_unido.json")
    ap.add_argument("-r", "--report", default="informe_union.md")
    ap.add_argument("--swap", choices=SWAP_CHOICES, default="first")
    ap.add_argument("--udp-only", action="store_true", help="keep only the udp:// outputs of every service")
    a = ap.parse_args(argv)
    with open(a.first, encoding="utf-8") as f:
        first = json.load(f)
    if a.check:
        notes = check_file(first)
        print("\n".join("- " + n for n in notes) if notes else "sin conflictos")
        return 1 if notes else 0
    if not a.second:
        ap.error("the second file is required (or use --check)")
    with open(a.second, encoding="utf-8") as f:
        second = json.load(f)
    out, table, swapped, notes = merge(first, second, a.swap, a.udp_only)
    with open(a.out, "w", encoding="utf-8") as f:
        json.dump(out, f, indent=4, ensure_ascii=False)
        f.write("\n")
    with open(a.report, "w", encoding="utf-8") as f:
        f.write(report(table, swapped, notes))
    print("servicios: %d, invertidos: %d, avisos: %d" % (len(out["make_stream"]), len(swapped), len(notes)))
    print("escrito: %s y %s" % (a.out, a.report))


if __name__ == "__main__":
    sys.exit(main())
