package csa

import "testing"

func BenchmarkDecryptPacket(b *testing.B) {
	k := NewKey([8]byte{1, 2, 3, 6, 4, 5, 6, 15})
	buf := make([]byte, 184)
	b.SetBytes(188)
	for i := 0; i < b.N; i++ {
		k.Decrypt(buf)
	}
}
