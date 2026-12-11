import unittest
import astra_to_nodo as m

DOC = {"make_stream": [{"id": "a", "output": ["udp://eno2@239.255.1.1:1234", "http://x:1/y"]}, {"id": "b", "output": ["srt://x:1"]}],
       "dvb_tune": [{"id": "1"}], "softcam": [{"id": "c", "pass": "p"}], "settings": {"tsdb_token": "T"}, "users": {"admin": {"cipher": "x"}}}


class T(unittest.TestCase):
    def test_reduce(self):
        out, notes = m.reduce_doc(DOC)
        self.assertEqual(set(out), {"make_stream", "dvb_tune", "softcam"})
        self.assertEqual(out["make_stream"][0]["output"], ["udp://eno2@239.255.1.1:1234"])
        self.assertEqual(out["make_stream"][1]["output"], [])
        self.assertEqual(len(notes), 3)
        self.assertIn("pass", DOC["softcam"][0])


    def test_udp_in_srt_out(self):
        doc = {"make_stream": [
            {"id": "b", "lcn": "2", "map": "pmt=1020", "set_pnr": "102", "input": ["dvb://1"], "output": ["udp://eno2@239.255.1.2:1234#cbr=6000"]},
            {"id": "a", "lcn": "1", "input": ["x"], "output": ["udp://eno2@239.255.1.1:1234"]},
            {"id": "z", "input": ["x"], "output": ["http://h"]}]}
        out, notes, table = m.udp_in_srt_out(doc, [("10.0.0.1", 9000)], 20000, 2000, "")
        by = [s["id"] for s in out["make_stream"]]
        self.assertEqual(by, ["a", "b"])
        b = out["make_stream"][1]
        self.assertEqual(b["input"], ["udp://eno2@239.255.1.2:1234"])
        self.assertEqual(b["output"], ["srt://0.0.0.0:20002#mode=listener&latency=2000", "srt://10.0.0.1:9002#mode=caller&latency=2000"])
        self.assertEqual(b["map"], "pmt=1020")
        out2, _, _ = m.udp_in_srt_out(doc, [], 0, 2000, "", ("192.168.250.2", 8800))
        self.assertEqual(out2["make_stream"][1]["output"], ["http://192.168.250.2:8802/play.m3u8"])
        self.assertEqual(len(notes), 1)


unittest.main() if __name__ == "__main__" else None
