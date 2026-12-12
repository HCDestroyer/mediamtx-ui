#!/usr/bin/env python3
"""Count MPEG-TS continuity-counter errors in a tcpdump capture of one multicast channel.

    sudo tcpdump -nn -i enp3s0 -c 20000 -w /tmp/c.pcap udp and dst 239.255.1.15
    python3 cc_check.py /tmp/c.pcap

Reads a classic pcap (what tcpdump -w writes) of Ethernet frames carrying UDP (or RTP over UDP) with 188-byte TS
packets. Reports, per PID, how many packets were read and how many continuity breaks there were, plus the largest
gap between datagrams, so a burst or a hole shows up. Needs only the Python standard library.
"""
import struct
import sys


def datagrams(path):
    with open(path, "rb") as f:
        head = f.read(24)
        if len(head) < 24:
            raise SystemExit("not a pcap file")
        magic = struct.unpack("<I", head[:4])[0]
        end = "<" if magic in (0xA1B2C3D4, 0xA1B23C4D) else ">"
        nano = magic in (0xA1B23C4D, 0x4D3CB2A1)
        link = struct.unpack(end + "I", head[20:24])[0]
        while True:
            h = f.read(16)
            if len(h) < 16:
                return
            sec, frac, n, _ = struct.unpack(end + "IIII", h)
            data = f.read(n)
            t = sec + frac / (1e9 if nano else 1e6)
            off = 14 if link == 1 else 16 if link == 113 else 0  # Ethernet, Linux cooked, raw
            if len(data) < off + 28:
                continue
            if link in (1, 113) and data[off - 2:off] == b"\x81\x00":
                off += 4
            ip = data[off:]
            if ip[0] >> 4 != 4 or ip[9] != 17:
                continue
            ihl = (ip[0] & 15) * 4
            yield t, ip[ihl + 8:]


def main():
    if len(sys.argv) != 2:
        raise SystemExit(__doc__)
    last, count, errors = {}, {}, {}
    prev, gap, datagram_count, total = None, 0.0, 0, 0
    for t, pl in datagrams(sys.argv[1]):
        if len(pl) % 188 and len(pl) > 12 and (pl[0] >> 6) == 2:
            pl = pl[12:]  # RTP header
        if len(pl) < 188 or len(pl) % 188:
            continue
        datagram_count += 1
        if prev is not None:
            gap = max(gap, t - prev)
        prev = t
        for i in range(0, len(pl), 188):
            p = pl[i:i + 188]
            if p[0] != 0x47:
                continue
            pid = ((p[1] & 0x1F) << 8) | p[2]
            if pid == 0x1FFF:
                continue
            total += 1
            afc, cc = (p[3] >> 4) & 3, p[3] & 15
            count[pid] = count.get(pid, 0) + 1
            if not afc & 1:  # no payload: the counter does not advance
                continue
            if pid in last:
                if cc == last[pid]:
                    pass  # one repeat is allowed (a retransmitted packet)
                elif cc != (last[pid] + 1) & 15:
                    errors[pid] = errors.get(pid, 0) + 1
            last[pid] = cc
    print("datagramas: %d, paquetes TS: %d, mayor silencio entre datagramas: %.0f ms" % (datagram_count, total, gap * 1000))
    print("PID     paquetes   saltos de CC")
    for pid in sorted(count, key=lambda k: -errors.get(k, 0)):
        print("%-6d  %-9d  %d" % (pid, count[pid], errors.get(pid, 0)))
    print("total de saltos de CC: %d" % sum(errors.values()))


if __name__ == "__main__":
    main()
