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


unittest.main() if __name__ == "__main__" else None
