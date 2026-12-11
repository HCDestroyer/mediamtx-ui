import unittest

import astra_merge as m


def stream(i, inputs, **kw):
    s = {"id": i, "name": i.upper(), "type": "spts", "input": inputs, "enable": True}
    s.update(kw)
    return s


FIRST = {
    "make_stream": [
        stream("a", ["http://h/a.m3u8", "dvb://11170#pnr=5&cam=iks"], lcn="20", map="audio=257, video=256", set_pnr="4096",
               output=["udp://eno2@239.255.1.20:1234"]),
        stream("b", ["http://h/b.m3u8"], output=["http://1.2.3.4:8000/play.m3u8", "srt://@:9000#passphrase=abcdefghij"], _input=["dvb://10970#pnr=7&cam=iks", "srt://x:1#passphrase=abcdefghij"], lcn="21",
               map="257=1641, audio=257, 256=1649, video=256", filter="256", **{"filter~": "256, 257"}, set_pnr="4096"),
        stream("c", ["srt://x:2#passphrase=abcdefghij"], _input=["dvb://11170#pnr=8&cam=iks"], lcn="22"),
        stream("ch67", ["http://h/c.m3u8"], lcn="67", output=["udp://eno2@239.255.1.67:1234"]),
    ],
    "dvb_tune": [
        {"id": "11170", "adapter": 3, "enable": True, "polarization": "V"},
        {"id": "10970", "adapter": 5, "enable": False, "polarization": "V"},
        {"id": "11174", "adapter": 1, "enable": True, "polarization": "H"},
    ],
    "softcam": [{"id": "iks", "pass": "x"}],
    "settings": {"a": 1}, "users": {"admin": {"cipher": "1"}},
}
SECOND = {
    "make_stream": [
        stream("d", ["dvb://11090#pnr=1&cam=new"], lcn="20", map="pmt=1260, audio=1261, video=1269, pcr=1269", set_pnr="99",
               output=["udp://eno2@239.255.1.20:1234"]),
        stream("ch67", ["http://h/d.m3u8", "dvb://11050#pnr=9&cam=new"], lcn="67", output=["udp://eno2@239.255.1.67:1234"]),
    ],
    "dvb_tune": [
        {"id": "11090", "adapter": 3, "enable": True, "polarization": "V"},
        {"id": "11050", "adapter": 7, "enable": True, "polarization": "V"},
    ],
    "softcam": [{"id": "new", "pass": "y"}],
    "settings": {"b": 2}, "users": {"admin": {"cipher": "1"}},
}


class CheckTest(unittest.TestCase):
    def test_check_reports_without_changing(self):
        import copy
        before = copy.deepcopy(FIRST)
        notes = m.check_file(FIRST)
        self.assertEqual(before, FIRST)
        doc = {"make_stream": [stream("z", ["dvb://10970#pnr=1&cam=nope"], output=["udp://eno2@239.255.1.1:1234"])],
               "dvb_tune": FIRST["dvb_tune"], "softcam": []}
        text = "\n".join(m.check_file(doc))
        self.assertIn("DESHABILITADO", text)
        self.assertIn("cam=nope", text)
        self.assertEqual(m.check_file({"make_stream": [], "dvb_tune": [], "softcam": []}), [])


class MergeTest(unittest.TestCase):
    def run_merge(self, swap="first"):
        return m.merge(FIRST, SECOND, swap)

    def test_swap_only_first_file(self):
        out, _, swapped, notes = self.run_merge()
        by = {s["id"]: s for s in out["make_stream"]}
        self.assertEqual(by["a"]["input"][0], "dvb://11170#pnr=5&cam=iks")
        self.assertEqual(by["b"]["input"][0], "dvb://10970#pnr=7&cam=iks")
        self.assertEqual(by["b"]["_input"], ["srt://x:1#passphrase=abcdefghij"])
        self.assertEqual(by["c"]["input"][0], "srt://x:2#passphrase=abcdefghij")  # SRT first: not touched
        self.assertEqual([i for _, i in swapped], ["a", "b"])
        self.assertTrue(any("ch67_2" in n or "ch67" in n for n in notes))
        self.assertTrue(any("DESHABILITADO" in n for n in notes))

    def test_swap_all(self):
        out, _, swapped, _ = self.run_merge("all")
        self.assertIn(("segundo", "ch67"), swapped)

    def test_unique_ids(self):
        out, table, _, _ = self.run_merge()
        for key in ("pnr", "pmt", "video", "audio"):
            vals = [r[key] for r in table]
            self.assertEqual(len(vals), len(set(vals)), key)
        pids = [p for r in table for p in (r["pmt"], r["video"], r["audio"])]
        self.assertEqual(len(pids), len(set(pids)))
        self.assertTrue(all(0x20 <= p <= 0x1FFE for p in pids))
        by = {s["id"]: s for s in out["make_stream"]}
        r = {t["id"]: t for t in table}["b"]
        self.assertIn("video=%d" % r["video"], by["b"]["map"])
        self.assertIn("%d=1641" % r["audio"], by["b"]["map"])      # output side of the pair follows the audio PID
        self.assertEqual(by["b"]["filter~"], "%d, %d" % (r["video"], r["audio"]))
        self.assertEqual(by["b"]["set_pnr"], str(r["pnr"]))

    def test_tunes_and_softcams(self):
        out, _, _, notes = self.run_merge()
        ad = {t["id"]: t["adapter"] for t in out["dvb_tune"]}
        self.assertEqual((ad["11090"], ad["11050"]), (3, 7))
        enabled = [t["adapter"] for t in out["dvb_tune"] if t.get("enable", True)]
        self.assertEqual(len(enabled), len(set(enabled)))
        self.assertEqual({c["id"] for c in out["softcam"]}, {"iks", "new"})
        self.assertEqual(out["settings"], {"a": 1, "b": 2})

    def test_inputs_not_modified(self):
        import copy
        before = copy.deepcopy(FIRST)
        self.run_merge()
        self.assertEqual(before, FIRST)

    def test_udp_only(self):
        out, _, _, notes = m.merge(FIRST, SECOND, "first", True)
        for s in out["make_stream"]:
            self.assertTrue(s["output"] and all(u.startswith("udp://") for u in s["output"]), s["id"])
        by = {s["id"]: s for s in out["make_stream"]}
        self.assertEqual(by["b"]["output"], ["udp://eno2@239.255.2.1:1234"])
        self.assertTrue(any("NUEVA" in n for n in notes))

    def test_conflict_notes(self):
        _, _, _, notes = self.run_merge()
        text = "\n".join(notes)
        self.assertIn("lcn 20 repetido", text)
        self.assertIn("salida repetida udp 239.255.1.20:1234", text)


if __name__ == "__main__":
    unittest.main()
