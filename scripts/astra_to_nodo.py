#!/usr/bin/env python3
"""Reduce an Astra JSON export to what Nodo imports, with UDP outputs only.

    python3 astra_to_nodo.py astra_unido.json -o para_nodo.json

Keeps make_stream (outputs limited to udp://), dvb_tune and softcam. Everything else is left out on purpose: users and
their password hashes, settings and the InfluxDB token never need to reach Nodo. Streams left without a udp output are
kept (Nodo still serves them over HTTP play) and listed. Nothing is changed in the input file.
"""
import argparse
import json
import re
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


def base_udp(u):
    """udp://eno2@239.255.1.5:1234#cbr=6000 -> udp://eno2@239.255.1.5:1234"""
    return url_of(u).split("#")[0]


def lcn_key(s):
    try:
        return (int(str(s.get("lcn", "")).strip() or 10**6), s.get("id", ""))
    except ValueError:
        return (10**6, s.get("id", ""))


def channel_number(s, udp):
    """The channel's own number, so ports follow the same sequence as its multicast address: 239.255.1.N gives N;
    otherwise lcn, otherwise the digits of the id (ch16 gives 16)."""
    m = re.match(r"^udp://(?:[^@/]*@)?239\.255\.1\.(\d+):", udp)
    if m:
        return int(m.group(1))
    lcn = str(s.get("lcn", "")).strip()
    if lcn.isdigit() and int(lcn) > 0:
        return int(lcn)
    m = re.search(r"(\d+)$", str(s.get("id", "")))
    return int(m.group(1)) if m and int(m.group(1)) > 0 else 0


def number_map(doc):
    """One number per channel that has a udp:// output, the same on every machine that reads the same Astra file: the
    headend's SRT listener and each site's SRT caller must agree on it. Returns ({id: number}, notes)."""
    streams = sorted(doc.get("make_stream", []), key=lcn_key)
    udps = {s.get("id"): [url_of(o) for o in (s.get("output") or []) if url_of(o).startswith("udp://")] for s in streams}
    top = max([channel_number(s, base_udp(udps[s.get("id")][0])) for s in streams if udps[s.get("id")]] + [0])
    numbers, notes, used = {}, [], set()
    for s in streams:
        udp = udps[s.get("id")]
        if not udp:
            continue
        k = channel_number(s, base_udp(udp[0]))
        if k == 0 or k in used:
            top += 1
            notes.append("%s: número de canal %s; usa el %d" % (s.get("id"), "repetido (%d)" % k if k else "sin número", top))
            k = top
        used.add(k)
        numbers[s.get("id")] = k
    return numbers, notes


def udp_in_srt_out(doc, sites, listen_base, latency, passphrase, http_out=None):
    """Nodo receives the multicast Astra already produces and sends SRT. Every service keeps its PIDs (map, set_pnr).

    sites: list of (host, base_port): Nodo calls host:base_port+k. listen_base: Nodo listens on listen_base+k.
    k is the channel's own number (see channel_number), so the port follows the same sequence as its multicast address
    (channel 16 -> listen_base+16, like 239.255.1.16). A missing or repeated number gets the next free one above the
    highest and is reported.
    """
    out, table = [], []
    numbers, notes = number_map(doc)
    for s in sorted(doc.get("make_stream", []), key=lcn_key):
        udp = [base_udp(o) for o in (s.get("output") or []) if url_of(o).startswith("udp://")]
        if not udp:
            notes.append("%s: no tiene salida udp en Astra; se omite" % s.get("id"))
            continue
        k = numbers[s.get("id")]
        opts = "latency=%d" % latency + ("&passphrase=" + passphrase if passphrase else "")
        outputs = []
        if listen_base:
            outputs.append("srt://0.0.0.0:%d#mode=listener&%s" % (listen_base + k, opts))
        for host, base in sites:
            outputs.append("srt://%s:%d#mode=caller&%s" % (host, base + k, opts))
        if http_out:
            outputs.append("http://%s:%d/play.m3u8" % (http_out[0], http_out[1] + k))
        n = {key: s[key] for key in ("id", "name", "lcn", "type", "map", "set_pnr", "set_tsid") if key in s}
        n.update(input=[udp[0]], output=outputs, enable=bool(s.get("enable", True)))
        if len(udp) > 1:
            notes.append("%s: tiene %d salidas udp; se usa la primera (%s)" % (s.get("id"), len(udp), udp[0]))
        out.append(n)
        table.append((k, s.get("id"), udp[0]))
    return {"make_stream": out, "dvb_tune": [], "softcam": []}, notes, table


HTTP_RELAY = re.compile(r"^http://([^:/]+):(\d+)/play\.m3u8$")


def _passphrase_of(url):
    for part in url.partition("#")[2].split("&"):
        if part.startswith("passphrase="):
            return part[len("passphrase="):]
    return None


def srt_ingest(doc, srt_host, http_hosts, latency, passphrase, fix_short=False, strip_key=False, listen_base=0, slate="", slate_kbps=2000, port_base=0):
    """Keep the whole Astra configuration, but take the channels Astra pulled over HTTP from a relay ("http://HOST:PORT/
    play.m3u8") through SRT from srt_host instead, on the same port. Every other input (multicast, MediaMTX, internet
    sources, backups) and every output stay as they are.
    """
    streams, changed = [], 0
    numbers, notes = number_map(doc) if (listen_base or port_base) else ({}, [])
    for s in doc.get("make_stream", []):
        s = dict(s)
        new_inputs = []
        for raw in s.get("input") or []:
            url = url_of(raw)
            m = HTTP_RELAY.match(url)
            if m and m.group(1) in http_hosts:
                port = str(port_base + numbers[s["id"]]) if port_base and s.get("id") in numbers else m.group(2)
                url = "srt://%s:%s#mode=caller&latency=%d" % (srt_host, port, latency) + ("&passphrase=" + passphrase if passphrase else "")
                changed += 1
            elif url.startswith("srt://%s:" % srt_host) and strip_key and _passphrase_of(url) is not None:
                base, _, opts = url.partition("#")  # the source listens without a key
                kept = [o for o in opts.split("&") if o and not o.startswith("passphrase=")]
                url = base + ("#" + "&".join(kept) if kept else "")
            elif url.startswith("srt://"):
                p = _passphrase_of(url)
                if p is not None and not 10 <= len(p) <= 79:
                    if fix_short and passphrase:
                        url = re.sub(r"passphrase=[^&]*", "passphrase=" + passphrase, url)
                        notes.append("%s: la clave SRT de %s era demasiado corta (menos de 10); se cambió y debe cambiarse también en el origen" % (s.get("id"), url.split("#")[0]))
                    else:
                        notes.append("%s: la clave SRT de %s tiene menos de 10 caracteres y Nodo la rechaza; cámbiala en los dos extremos" % (s.get("id"), url.split("#")[0]))
            new_inputs.append(url)
        if slate and new_inputs and not any(u.startswith("file://") for u in new_inputs):
            new_inputs.append("file://%s#rate=%d" % (slate, slate_kbps))  # last resort: plays when every real input is down
        s["input"] = new_inputs
        for k in [k for k in s if k.startswith("_") or k.endswith("~")]:
            s.pop(k)  # Astra's disabled alternatives ("_input", "filter~")
        for o in s.get("output") or []:
            u = url_of(o)
            p = _passphrase_of(u) if u.startswith("srt://") else None
            if p is not None and not 10 <= len(p) <= 79:
                notes.append("%s: la clave de la salida %s tiene menos de 10 caracteres y Nodo la rechaza" % (s.get("id"), u.split("#")[0]))
        if listen_base and s.get("id") in numbers:
            opts = "latency=%d" % latency + ("&passphrase=" + passphrase if passphrase else "")
            s["output"] = list(s.get("output") or []) + ["srt://0.0.0.0:%d#mode=listener&%s" % (listen_base + numbers[s["id"]], opts)]
        streams.append(s)
    return {"make_stream": streams, "dvb_tune": doc.get("dvb_tune", []), "softcam": doc.get("softcam", [])}, notes, changed


def srt_pull(doc, host, base, latency, passphrase, http_out=None, udp_iface="", only=""):
    """The receiving Nodo: reads each channel over SRT from another Nodo (the one running --udp-in with --listen-base
    BASE) and puts it back on the local network. The port is base + channel number on both ends, so the channel 16 here
    pulls srt://host:base+16, which is the port the headend listens on. The outputs are the udp:// ones the stream had
    in Astra (plus an optional http one on its own base).
    """
    out, table = [], []
    if only:  # keep just the channels whose udp output is inside this multicast prefix, e.g. "239.255.1."
        doc = dict(doc)
        doc["make_stream"] = [x for x in doc.get("make_stream", []) if any(re.match(r"^udp://(?:[^@/]*@)?" + re.escape(only), url_of(o)) for o in (x.get("output") or []))]
    numbers, notes = number_map(doc)
    for s in sorted(doc.get("make_stream", []), key=lcn_key):
        udp = [url_of(o) for o in (s.get("output") or []) if url_of(o).startswith("udp://")]
        if only:
            udp = [u for u in udp if re.match(r"^udp://(?:[^@/]*@)?" + re.escape(only), u)]
        if not udp:
            notes.append("%s: no tiene salida udp en Astra; se omite" % s.get("id"))
            continue
        k = numbers[s.get("id")]
        opts = "mode=caller&latency=%d" % latency + ("&passphrase=" + passphrase if passphrase else "")
        outputs = [re.sub(r"^udp://(?:[^@/]*@)?", "udp://%s@" % udp_iface, u) if udp_iface else u for u in udp]
        if http_out:
            outputs.append("http://%s:%d/play.m3u8" % (http_out[0], http_out[1] + k))
        n = {key: s[key] for key in ("id", "name", "lcn", "type") if key in s}
        n.update(input=["srt://%s:%d#%s" % (host, base + k, opts)], output=outputs, enable=bool(s.get("enable", True)))
        out.append(n)
        table.append((k, s.get("id"), "srt://%s:%d" % (host, base + k)))
    return {"make_stream": out, "dvb_tune": [], "softcam": []}, notes, table


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("input")
    ap.add_argument("-o", "--out", default="para_nodo.json")
    ap.add_argument("--udp-in", action="store_true", help="Nodo takes Astra's UDP multicast as input and sends SRT")
    ap.add_argument("--site", action="append", default=[], metavar="HOST:BASEPORT", help="SRT site Nodo calls (repeatable); channel k uses BASEPORT+k")
    ap.add_argument("--listen-base", type=int, default=0, metavar="PORT", help="Nodo also listens for SRT callers on PORT+N (N = channel number); with --srt-ingest it adds that listener to every channel")
    ap.add_argument("--http-out", metavar="IP:BASEPORT", help="also serve each channel as MPEG-TS over HTTP on IP:BASEPORT+k/play.m3u8 (for an IPTV server)")
    ap.add_argument("--latency", type=int, default=2000, help="SRT latency in ms (default 2000)")
    ap.add_argument("--srt-ingest", metavar="HOST", help="keep every service; channels Astra reads over http://RELAY:PORT/play.m3u8 are read over SRT from HOST on the same port")
    ap.add_argument("--from-http", default="172.31.254.2,172.31.254.3", help="relay addresses whose http inputs become SRT (comma separated)")
    ap.add_argument("--no-key", action="store_true", help="the SRT source (the --srt-ingest host) listens without a passphrase: remove it from the SRT inputs that point at that host")
    ap.add_argument("--fix-short-passphrases", action="store_true", help="with NODO_SRT_PASSPHRASE: replace SRT input passphrases shorter than 10 characters (change them at the source too)")
    ap.add_argument("--srt-pull", metavar="HOST:BASEPORT", help="receiving Nodo: read channel N over SRT from HOST:BASEPORT+N (the headend's --listen-base) and output the udp:// outputs it had in Astra")
    ap.add_argument("--udp-iface", default="", help="with --srt-pull: network interface of the udp:// outputs at the receiving site (the headend's name may not exist there)")
    ap.add_argument("--srt-port-base", type=int, default=0, metavar="PORT", help="with --srt-ingest: SRT port of each channel = PORT + channel number (e.g. 20000) instead of the relay's HTTP port")
    ap.add_argument("--only-range", default="", metavar="PREFIX", help="with --srt-pull: only channels with a udp output starting with this multicast prefix (e.g. 239.255.1.)")
    ap.add_argument("--keep-config", action="store_true", help="with --srt-ingest: keep every other top-level key (settings, users, interface, ...) so the result is a complete Astra config to load back into Astra")
    ap.add_argument("--slate", default="", metavar="FILE.ts", help="with --srt-ingest: add this MPEG-TS file (looped at a constant rate) as the last input of every channel, played when all the others are down")
    ap.add_argument("--slate-rate", type=int, default=2000, metavar="KBPS", help="bitrate the slate file is played at (default 2000)")
    ap.add_argument("--no-softcam-secrets", action="store_true", help="remove softcam passwords and keys (enter them in the panel)")
    a = ap.parse_args(argv)
    with open(a.input, encoding="utf-8") as f:
        doc = json.load(f)
    if a.srt_pull:
        import os
        h, _, p = a.srt_pull.rpartition(":")
        if not h or not p.isdigit():
            ap.error("--srt-pull must look like HOST:BASEPORT, got %r" % a.srt_pull)
        http_out = None
        if a.http_out:
            hh, _, pp = a.http_out.rpartition(":")
            if not hh or not pp.isdigit():
                ap.error("--http-out must look like IP:BASEPORT, got %r" % a.http_out)
            http_out = (hh, int(pp))
        phrase = os.environ.get("NODO_SRT_PASSPHRASE", "")
        if phrase and not 10 <= len(phrase) <= 79:
            ap.error("NODO_SRT_PASSPHRASE must be 10 to 79 characters")
        out, notes, table = srt_pull(doc, h, int(p), a.latency, phrase, http_out, a.udp_iface, a.only_range)
        if a.keep_config:
            full = {k: v for k, v in doc.items() if k not in ("dvb_tune", "softcam")}
            full["make_stream"] = out["make_stream"]
            out = full
        with open(a.out, "w", encoding="utf-8") as f:
            json.dump(out, f, indent=2, ensure_ascii=False)
            f.write("\n")
        with open(a.out.rsplit(".", 1)[0] + "_puertos.txt", "w", encoding="utf-8") as f:
            f.write("canal  id  entrada\n" + "\n".join("%d  %s  %s" % r for r in table) + "\n")
        print("servicios: %d -> %s (puertos en %s_puertos.txt)" % (len(out["make_stream"]), a.out, a.out.rsplit(".", 1)[0]))
        for n in notes:
            print("- " + n)
        return 0
    if a.srt_ingest:
        import os
        phrase = os.environ.get("NODO_SRT_PASSPHRASE", "")
        if phrase and not 10 <= len(phrase) <= 79:
            ap.error("NODO_SRT_PASSPHRASE must be 10 to 79 characters")
        out, notes, changed = srt_ingest(doc, a.srt_ingest, {h.strip() for h in a.from_http.split(",") if h.strip()}, a.latency, phrase, a.fix_short_passphrases, a.no_key, a.listen_base, a.slate, a.slate_rate, a.srt_port_base)
        if a.keep_config:
            full = dict(doc)
            full["make_stream"] = out["make_stream"]
            out = full
        with open(a.out, "w", encoding="utf-8") as f:
            json.dump(out, f, indent=2, ensure_ascii=False)
            f.write("\n")
        print("servicios: %d, entradas http pasadas a SRT: %d -> %s" % (len(out["make_stream"]), changed, a.out))
        for n in notes:
            print("- " + n)
        return 0
    if a.udp_in:
        import os
        sites = []
        for v in a.site:
            host, _, port = v.rpartition(":")
            if not host or not port.isdigit():
                ap.error("--site must look like HOST:BASEPORT, got %r" % v)
            sites.append((host, int(port)))
        http_out = None
        if a.http_out:
            h, _, p = a.http_out.rpartition(":")
            if not h or not p.isdigit():
                ap.error("--http-out must look like IP:BASEPORT, got %r" % a.http_out)
            http_out = (h, int(p))
        if not sites and not a.listen_base and not http_out:
            ap.error("with --udp-in give at least one of --site HOST:BASEPORT, --listen-base PORT or --http-out IP:BASEPORT")
        phrase = os.environ.get("NODO_SRT_PASSPHRASE", "")  # from the environment so it never shows in the process list
        if phrase and not 10 <= len(phrase) <= 79:
            ap.error("NODO_SRT_PASSPHRASE must be 10 to 79 characters")
        out, notes, table = udp_in_srt_out(doc, sites, a.listen_base, a.latency, phrase, http_out)
        with open(a.out, "w", encoding="utf-8") as f:
            json.dump(out, f, indent=2, ensure_ascii=False)
            f.write("\n")
        with open(a.out.rsplit(".", 1)[0] + "_puertos.txt", "w", encoding="utf-8") as f:
            f.write("k  id  entrada\n" + "\n".join("%d  %s  %s" % r for r in table) + "\n")
        print("servicios: %d -> %s (puertos en %s_puertos.txt)" % (len(out["make_stream"]), a.out, a.out.rsplit(".", 1)[0]))
        for n in notes:
            print("- " + n)
        return 0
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
