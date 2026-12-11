package csa

import (
	"bytes"
	"math/rand"
	"testing"
)

func TestTranspose64(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	var a, orig [64]uint64
	for i := range a {
		a[i] = r.Uint64()
	}
	orig = a
	transpose64(&a)
	for i := 0; i < 64; i++ {
		for j := 0; j < 64; j++ {
			if a[j]>>uint(i)&1 != orig[i]>>uint(j)&1 {
				t.Fatalf("bit (%d,%d) wrong", i, j)
			}
		}
	}
}

func TestDecryptBatchMatchesScalar(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for _, n := range []int{1, 5, 63, 64} {
		var cw [8]byte
		r.Read(cw[:])
		k := NewKey(cw)
		pk := make([][]byte, n)
		want := make([][]byte, n)
		for i := range pk {
			pk[i] = make([]byte, BatchPayload)
			r.Read(pk[i])
			want[i] = append([]byte(nil), pk[i]...)
			k.Decrypt(want[i])
		}
		k.DecryptBatch(pk)
		for i := range pk {
			if !bytes.Equal(pk[i], want[i]) {
				t.Fatalf("n=%d packet %d differs", n, i)
			}
		}
	}
}

func BenchmarkDecryptBatch(b *testing.B) {
	var cw [8]byte
	k := NewKey(cw)
	pk := make([][]byte, BatchSize)
	for i := range pk {
		pk[i] = make([]byte, BatchPayload)
	}
	b.SetBytes(int64(BatchSize * 188))
	for i := 0; i < b.N; i++ {
		k.DecryptBatch(pk)
	}
}
