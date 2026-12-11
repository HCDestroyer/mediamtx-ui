import copy
import unittest
import astra_add_http as m

DOC = {"make_stream": [
    {"id": "a", "lcn": "12", "output": ["udp://eno2@239.255.1.12:1234"]},
    {"id": "b", "lcn": "12", "output": ["udp://eno2@239.255.1.13:1234"]},
    {"id": "c", "output": ["udp://eno2@239.255.1.14:1234"]},
    {"id": "d", "lcn": "5", "output": ["srt://x:1"]},
    {"id": "e", "lcn": "7", "output": ["udp://eno2@239.255.1.7:1234", "http://192.168.250.2:8807/play.m3u8"]}], "users": {"x": 1}}


class T(unittest.TestCase):
    def test_add(self):
        before = copy.deepcopy(DOC)
        out, notes, table = m.add_http(DOC, "192.168.250.2", 8800)
        self.assertEqual(DOC, before)
        o = {s["id"]: s["output"] for s in out["make_stream"]}
        self.assertEqual(o["a"][-1], "http://192.168.250.2:8812/play.m3u8")
        self.assertEqual(o["b"][-1], "http://192.168.250.2:8813/play.m3u8")  # the multicast address says 13
        self.assertEqual(o["c"][-1], "http://192.168.250.2:8814/play.m3u8")
        self.assertEqual(o["d"], ["srt://x:1"])
        self.assertEqual(len(o["e"]), 2)
        self.assertEqual(out["users"], {"x": 1})
        ports = [p for p, _, _ in table]
        self.assertEqual(len(ports), len(set(ports)))

    def test_duplicate_numbers_get_the_next_free_one(self):
        doc = {"make_stream": [
            {"id": "a", "output": ["udp://e@239.255.1.20:1234"]},
            {"id": "b", "output": ["udp://e@239.255.1.20:1234"]},
            {"id": "ch07", "output": ["udp://e@239.255.3.7:1234"]}]}
        out, notes, table = m.add_http(doc, "1.1.1.1", 8800)
        o = {s["id"]: s["output"][-1] for s in out["make_stream"]}
        self.assertEqual(o["a"], "http://1.1.1.1:8820/play.m3u8")
        self.assertEqual(o["b"], "http://1.1.1.1:8821/play.m3u8")
        self.assertEqual(o["ch07"], "http://1.1.1.1:8807/play.m3u8")
        self.assertEqual(len(notes), 1)


unittest.main() if __name__ == "__main__" else None
