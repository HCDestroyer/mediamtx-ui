package ts

import "testing"

// FuzzSections throws arbitrary bytes at every parser that reads data straight from the network.
func FuzzSections(f *testing.F) {
	f.Add(BuildPAT(1, 0, 100, 4096))
	f.Add(BuildPMT(PMT{Program: 100, PCRPID: 256, Streams: []ESInfo{{PID: 256, StreamType: 0x1b}, {PID: 257, StreamType: 0x0f, Descriptors: LanguageDescriptor("spa")}}}))
	f.Add(BuildSDT(1, 1, 100, "Nodo", "Canal"))
	f.Add([]byte{})
	f.Add([]byte{0x02, 0xb0, 0x00})
	f.Add([]byte{0x00, 0xb0, 0x0d, 0, 1, 0xc1, 0, 0, 0, 1, 0xe0, 0x20})
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParsePAT(data)
		_, _ = ParsePMT(data)
		_ = Language(data)
		_ = descriptorTags(data)
		_ = CRC32(data)

		// Reassemble as if the bytes were the payloads of consecutive packets on one PID.
		var a Assembler
		for off := 0; off < len(data); off += 184 {
			end := min(off+184, len(data))
			p := make([]byte, PacketSize)
			p[0], p[1], p[2], p[3] = SyncByte, 0x40*byte(1-(off/184)%2), 0x20, 0x10|byte((off/184)&0x0F)
			copy(p[4:], data[off:end])
			for _, sec := range a.Push(p) {
				_, _ = ParsePAT(sec)
				_, _ = ParsePMT(sec)
			}
		}
	})
}
