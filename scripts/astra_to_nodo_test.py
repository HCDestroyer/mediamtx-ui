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

    def test_srt_ingest(self):
        doc = {"make_stream": [
            {"id": "a", "input": ["http://172.31.254.2:8916/play.m3u8", "srt://127.0.0.1:8890#streamid=read:x"], "output": ["udp://e@239.1.1.1:1234", "http://172.31.1.9:8916/play.m3u8"], "_input": ["x"], "filter~": "1"},
            {"id": "b", "input": ["srt://172.27.2.3:8948#passphrase=ch48", "http://10.10.2.4:8000/play/ch1/index.m3u8"], "output": ["srt://@:8959#passphrase=ch59"]},
            {"id": "c", "input": ["http://172.31.254.3:8993/play.m3u8"], "output": []}],
            "users": {"admin": {"cipher": "x"}}, "settings": {"tsdb_token": "T"}}
        out, notes, changed = m.srt_ingest(doc, "172.27.2.3", {"172.31.254.2", "172.31.254.3"}, 2000, "")
        self.assertEqual(changed, 2)
        a, b, c = out["make_stream"]
        self.assertEqual(a["input"], ["srt://172.27.2.3:8916#mode=caller&latency=2000", "srt://127.0.0.1:8890#streamid=read:x"])
        self.assertEqual(c["input"], ["srt://172.27.2.3:8993#mode=caller&latency=2000"])
        self.assertEqual(a["output"], doc["make_stream"][0]["output"])
        self.assertNotIn("_input", a)
        self.assertNotIn("filter~", a)
        self.assertEqual(b["input"][1], "http://10.10.2.4:8000/play/ch1/index.m3u8")
        self.assertEqual(set(out), {"make_stream", "dvb_tune", "softcam"})
        self.assertEqual(len(notes), 2)  # short passphrase on b's input and output
        out2, notes2, _ = m.srt_ingest(doc, "172.27.2.3", {"172.31.254.2"}, 2000, "0123456789ab", True)
        self.assertIn("passphrase=0123456789ab", out2["make_stream"][0]["input"][0])
        self.assertIn("passphrase=0123456789ab", out2["make_stream"][1]["input"][0])
        self.assertEqual(out2["make_stream"][2]["input"], ["http://172.31.254.3:8993/play.m3u8"])

    def test_srt_ingest_without_key(self):
        doc = {"make_stream": [{"id": "b", "input": ["srt://172.27.2.3:8948#passphrase=ch48", "srt://172.27.2.3:8949#passphrase=ch49&latency=500", "srt://1.2.3.4:5#passphrase=zz"]}]}
        out, notes, _ = m.srt_ingest(doc, "172.27.2.3", set(), 2000, "", False, True)
        self.assertEqual(out["make_stream"][0]["input"], ["srt://172.27.2.3:8948", "srt://172.27.2.3:8949#latency=500", "srt://1.2.3.4:5#passphrase=zz"])
        self.assertEqual(len(notes), 1)  # only the other host's short key is reported

    def test_ports_follow_the_channel_number(self):
        doc = {"make_stream": [
            {"id": "ch09", "lcn": "9", "input": ["x"], "output": ["udp://e@239.255.1.9:1234"]},
            {"id": "ch16", "lcn": "16", "input": ["x"], "output": ["udp://e@239.255.1.16:1234"]},
            {"id": "ch50", "lcn": "50", "input": ["x"], "output": ["udp://e@239.255.1.50:1234"]},
            {"id": "dup", "lcn": "16", "input": ["x"], "output": ["udp://e@239.255.3.18:1234"]}]}
        out, notes, table = m.udp_in_srt_out(doc, [("10.0.0.1", 9000)], 20000, 2000, "", ("1.1.1.1", 8800))
        by = {s["id"]: s["output"] for s in out["make_stream"]}
        self.assertEqual(by["ch09"], ["srt://0.0.0.0:20009#mode=listener&latency=2000", "srt://10.0.0.1:9009#mode=caller&latency=2000", "http://1.1.1.1:8809/play.m3u8"])
        self.assertIn("srt://0.0.0.0:20016#", by["ch16"][0])
        self.assertIn("srt://0.0.0.0:20051#", by["dup"][0])  # lcn 16 is taken: next free above the highest (50)
        self.assertEqual(sorted(r[0] for r in table), [9, 16, 50, 51])
        self.assertEqual(len(notes), 1)

    def test_srt_pull_matches_the_headend_ports(self):
        doc = {"make_stream": [
            {"id": "ch16", "lcn": "16", "name": "A", "input": ["x"], "map": "pmt=1", "output": ["udp://enp3s0@239.255.1.16:1234", "http://h:1/p"]},
            {"id": "ch105", "lcn": "105", "input": ["x"], "output": ["udp://enp3s0@239.255.1.105:1234"]},
            {"id": "z", "input": ["x"], "output": ["http://h"]}]}
        head, _, _ = m.udp_in_srt_out(doc, [], 20000, 2000, "")
        pull, notes, table = m.srt_pull(doc, "10.0.0.1", 20000, 2000, "", ("1.1.1.1", 8800))
        for h, p in zip(head["make_stream"], pull["make_stream"]):
            port = h["output"][0].split(":")[2].split("#")[0]
            self.assertTrue(p["input"][0].startswith("srt://10.0.0.1:%s#mode=caller" % port), (h["output"], p["input"]))
        a = pull["make_stream"][0]
        self.assertEqual(a["output"], ["udp://enp3s0@239.255.1.16:1234", "http://1.1.1.1:8816/play.m3u8"])
        self.assertNotIn("map", a)
        self.assertEqual(len(notes), 1)

    def test_headend_and_sites_agree(self):
        doc = {"make_stream": [
            {"id": "ch16", "lcn": "16", "input": ["http://172.31.254.2:8916/play.m3u8", "udp://e@235.1.1.1:1234"], "output": ["udp://enp3s0@239.255.1.16:1234"]},
            {"id": "dup", "lcn": "16", "input": ["https://x/y.m3u8"], "output": ["udp://enp3s0@239.255.3.5:1234"]},
            {"id": "ch40", "input": ["srt://1.2.3.4:5"], "output": ["udp://enp3s0@239.255.1.40:1234"]}]}
        head, hn, _ = m.srt_ingest(doc, "172.27.2.3", {"172.31.254.2"}, 2000, "", False, True, 20000)
        pull, _, _ = m.srt_pull(doc, "9.9.9.9", 20000, 2000, "")
        ports = {s["id"]: s["output"][-1].split(":")[2].split("#")[0] for s in head["make_stream"]}
        for s in pull["make_stream"]:
            self.assertTrue(s["input"][0].startswith("srt://9.9.9.9:%s#" % ports[s["id"]]), (s["id"], s["input"], ports))
        self.assertEqual(ports["ch16"], "20016")
        self.assertEqual(head["make_stream"][0]["input"][0], "srt://172.27.2.3:8916#mode=caller&latency=2000")
        self.assertEqual(head["make_stream"][0]["input"][1], "udp://e@235.1.1.1:1234")

    def test_srt_pull_udp_interface(self):
        doc = {"make_stream": [{"id": "ch16", "output": ["udp://enp3s0@239.255.1.16:1234", "udp://239.255.1.17:1234"]}]}
        pull, _, _ = m.srt_pull(doc, "h", 20000, 2000, "", None, "eno2")
        self.assertEqual(pull["make_stream"][0]["output"], ["udp://eno2@239.255.1.16:1234", "udp://eno2@239.255.1.17:1234"])

    def test_slate_is_the_last_input(self):
        doc = {"make_stream": [{"id": "a", "input": ["udp://e@239.1.1.1:1234", "srt://h:1"], "output": []},
                               {"id": "b", "input": ["file:///x/own.ts#loop"], "output": []}, {"id": "c", "output": []}]}
        out, _, _ = m.srt_ingest(doc, "172.27.2.3", set(), 2000, "", slate="/var/lib/nodo/slate.ts", slate_kbps=1500)
        a, b, c = out["make_stream"]
        self.assertEqual(a["input"][-1], "file:///var/lib/nodo/slate.ts#rate=1500")
        self.assertEqual(len(a["input"]), 3)
        self.assertEqual(b["input"], ["file:///x/own.ts#loop"])  # already has a file input
        self.assertEqual(c["input"], [])


unittest.main() if __name__ == "__main__" else None
