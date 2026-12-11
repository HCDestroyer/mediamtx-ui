#!/usr/bin/env python3
"""Show which PAT/PMT layouts one multicast group carries (to spot two senders or a flipping PMT).
   python3 psi.py 239.255.1.51 [seconds] [interface]      (or: python3 psi.py file.ts)"""
import collections, socket, struct, sys, time

def packets_from_file(path):
    d = open(path, "rb").read()
    for i in range(0, len(d) - 187, 188):
        yield d[i:i + 188]

def packets_from_group(group, secs, ifname):
    import os
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.bind((group, 1234))
    idx = socket.if_nametoindex(ifname)
    s.setsockopt(socket.IPPROTO_IP, socket.IP_ADD_MEMBERSHIP, struct.pack("4s4sI", socket.inet_aton(group), b"\0" * 4, idx))
    s.settimeout(1)
    end = time.time() + secs
    while time.time() < end:
        try:
            d, src = s.recvfrom(2048)
        except socket.timeout:
            continue
        srcs[src] += 1
        for i in range(0, len(d) - 187, 188):
            yield d[i:i + 188]

srcs = collections.Counter()
arg = sys.argv[1]
if arg.endswith(".ts"):
    pk = packets_from_file(arg)
else:
    pk = packets_from_group(arg, float(sys.argv[2]) if len(sys.argv) > 2 else 8, sys.argv[3] if len(sys.argv) > 3 else "eno2")

pat_pids, seen = {}, collections.Counter()
def section(p):
    if not (p[1] & 0x40): return None
    off = 4 + (1 + p[4] if p[3] & 0x20 and False else 0)
    afc = (p[3] >> 4) & 3
    off = 4 + ((1 + p[4]) if afc in (2, 3) else 0)
    ptr = p[off]; off += 1 + ptr
    return p[off:]

order = []
for p in pk:
    if p[0] != 0x47: continue
    pid = ((p[1] & 0x1F) << 8) | p[2]
    if pid != 0 and pid not in pat_pids.values(): continue
    s = section(p)
    if not s or len(s) < 12: continue
    tid, ln = s[0], ((s[1] & 0x0F) << 8) | s[2]
    body = s[:3 + ln]
    if pid == 0 and tid == 0:
        progs = {}
        for i in range(8, len(body) - 4, 4):
            n = (body[i] << 8) | body[i + 1]; pp = ((body[i + 2] & 0x1F) << 8) | body[i + 3]
            if n: progs[n] = pp
        pat_pids = progs or pat_pids
        key = "PAT programas->pmt_pid: " + ", ".join("%d->%d" % kv for kv in sorted(progs.items()))
    elif tid == 2:
        num = (body[3] << 8) | body[4]; ver = (body[5] >> 1) & 0x1F
        pcr = ((body[8] & 0x1F) << 8) | body[9]; pil = ((body[10] & 0x0F) << 8) | body[11]
        i = 12 + pil; es = []
        while i + 5 <= len(body) - 4:
            st = body[i]; ep = ((body[i + 1] & 0x1F) << 8) | body[i + 2]; il = ((body[i + 3] & 0x0F) << 8) | body[i + 4]
            es.append("%d(tipo 0x%02x)" % (ep, st)); i += 5 + il
        key = "PMT pid %d programa %d version %d PCR %d streams: %s" % (pid, num, ver, pcr, " ".join(es))
    else:
        continue
    if key not in seen: order.append(key)
    seen[key] += 1
print("emisores (ip:puerto -> datagramas):", dict(srcs) if srcs else "n/a")
for k in order: print("%5d x  %s" % (seen[k], k))
distinct = {k.split(" version")[0] for k in order if k.startswith("PMT")}
print("\nVEREDICTO:", "capas distintas de PAT/PMT -> hay mas de un emisor o la tabla cambia" if len(order) > 2 and len(seen) > 2 else "una sola estructura: estable")
