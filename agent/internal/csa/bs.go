package csa

// Bitsliced stream cipher: 64 packets are processed at once, every uint64 holds the same bit of the 64 packets
// (bit p of a word belongs to packet p). The boolean network follows libdvbcsa's bitslice kernel
// (Alexandre Becoulet, GPL-2.0-or-later). The block cipher keeps the table based form (see decryptBlocks).

import "encoding/binary"

// BatchSize is the number of packets DecryptBatch handles in one call.
const BatchSize = 64

// BatchPayload is the payload length (bytes) DecryptBatch requires of every packet: a transport packet without
// adaptation field (188 - 4).
const BatchPayload = 184

// transpose64 transposes a 64x64 bit matrix in place: afterwards bit j of a[i] is the old bit i of a[j].
func transpose64(a *[64]uint64) {
	m := uint64(0x00000000ffffffff)
	for j := 32; j != 0; j >>= 1 {
		for k := 0; k < 64; k = (k + j + 1) &^ j {
			t := (a[k]>>uint(j) ^ a[k+j]) & m
			a[k] ^= t << uint(j)
			a[k+j] ^= t
		}
		m ^= m << uint(j>>1)
	}
}

type bsRegs struct {
	A, B    [42][4]uint64
	X, Y, Z [4]uint64
	D, E, F [4]uint64
	sb      [64]uint64
	p, q, r uint64
}

func bsSbox1(fa, fb, fc, fd, fe uint64) (uint64, uint64) {
	t0 := fa ^ (fb ^ ^(((fa | fb) ^ fc) | (fc ^ fd)))
	t1 := (fa | fb) ^ ^(fc & (fa | (fb ^ fd)))
	t2 := fa ^ ((fb & fd) ^ ((fa & fd) | fc))
	t3 := (fa & fc) ^ (fa ^ ((fa & fb) | fd))
	return t0 ^ (fe & t1), t2 ^ (fe & t3)
}

func bsSbox2(fa, fb, fc, fd, fe uint64) (uint64, uint64) {
	t0 := fa ^ ((fb & (fc | fd)) ^ (fc ^ ^fd))
	t1 := (fa & (fb ^ fd)) | ((fa | fb) & fc)
	t2 := (fb & fd) ^ ((fa & fd) | (fb ^ ^fc))
	t3 := (fa & fd) | (fa ^ (fb ^ (fc & fd)))
	return t0 ^ (fe & t1), t2 ^ (fe & t3)
}

func bsSbox3(fa, fb, fc, fd, fe uint64) (uint64, uint64) {
	t0 := fa ^ (fb ^ ((fc & (fa | fd)) ^ fd))
	t1 := (fa & fc) ^ ((fa ^ fd) | ((fb | fc) ^ ^fd))
	t2 := fa ^ (((fb ^ fc) & fd) ^ fc)
	return t0 ^ (^fe & t1), t2 ^ fe
}

func bsSbox4(fa, fb, fc, fd, fe uint64) (uint64, uint64) {
	t0 := fa ^ ((fc & (fa ^ fd)) | (fb ^ (fc | ^fd)))
	t1 := (fa & fb) ^ (fb ^ (((fa | fc) & fd) ^ fc))
	t2 := fa ^ ((fb & fc) | (((fa & (fb ^ fd)) | fc) ^ fd))
	sa := t0 ^ (fe & (t1 ^ t0))
	return sa, (sa ^ t2) ^ fe
}

func bsSbox5(fa, fb, fc, fd, fe uint64) (uint64, uint64) {
	t0 := (((fa & (fb | fc)) ^ fb) | (((fa ^ fc) | fd) ^ ^uint64(0)))
	t1 := fb ^ ((fc ^ fd) & (fc ^ (fb | (fa ^ fd))))
	t2 := (fa & fc) ^ (fb ^ ((fb | (fa ^ fc)) & fd))
	t3 := ((fa ^ fb) & (fc ^ ^uint64(0))) | fd
	return t0 ^ (fe & t1), t2 ^ (fe & t3)
}

func bsSbox6(fa, fb, fc, fd, fe uint64) (uint64, uint64) {
	t0 := ((fa & fc) & fd) ^ ((fb & (fa | fd)) ^ fc)
	t1 := ^((fa ^ fc) & fd)
	t2 := (fa & (fb | fc)) ^ (fb ^ ((fb & fc) | fd))
	t3 := fc & ((fa & (fb ^ fd)) ^ (fb | fd))
	return t0 ^ (fe & t1), t2 ^ (fe & t3)
}

func bsSbox7(fa, fb, fc, fd, fe uint64) (uint64, uint64) {
	t0 := fb ^ ((fc & fd) | (fa ^ (fc ^ fd)))
	t1 := (fb | fd) & ((fa & fc) | (fb ^ (fc ^ fd)))
	t2 := (fa | fb) ^ ((fc & (fb | fd)) ^ fd)
	t3 := fd | ^(fa & fc)
	return t0 ^ (fe & t1), t2 ^ (fe & t3)
}

// run executes 32 cipher steps (8 output bytes). With init set it mixes the IV held in sb into the registers,
// otherwise it leaves 64 output bit-planes in sb.
func (g *bsRegs) run(init bool) {
	base := 32
	for i := 0; i < 8; i++ {
		for j := 0; j < 4; j++ {
			A := &g.A
			B := &g.B
			e3 := B[base+2][0] ^ B[base+5][1] ^ B[base+6][2] ^ B[base+8][3]
			e2 := B[base+5][0] ^ B[base+7][1] ^ B[base+2][3] ^ B[base+3][2]
			e1 := B[base+4][3] ^ B[base+7][2] ^ B[base+3][0] ^ B[base+4][1]
			e0 := B[base+8][2] ^ B[base+5][3] ^ B[base+2][1] ^ B[base+7][0]
			odd := j&1 == 1
			for b := 0; b < 4; b++ {
				v := A[base+9][b] ^ g.X[b]
				if init {
					v ^= g.D[b]
					if odd {
						v ^= g.sb[8*i+b]
					} else {
						v ^= g.sb[8*i+4+b]
					}
				}
				A[base-1][b] = v
			}
			for b := 0; b < 4; b++ {
				v := B[base+6][b] ^ B[base+9][b] ^ g.Y[b]
				if init {
					if odd {
						v ^= g.sb[8*i+4+b]
					} else {
						v ^= g.sb[8*i+b]
					}
				}
				B[base-1][b] = v
			}
			{
				n := &B[base-1]
				t0, t1, t2, t3, p := n[0], n[1], n[2], n[3], g.p
				n[3] = t3 ^ ((t3 ^ t2) & p)
				n[2] = t2 ^ ((t2 ^ t1) & p)
				n[1] = t1 ^ ((t1 ^ t0) & p)
				n[0] = t0 ^ ((t0 ^ t3) & p)
			}
			ex := [4]uint64{e0, e1, e2, e3}
			carry := g.r
			q := g.q
			for b := 0; b < 4; b++ {
				t0 := g.Z[b] ^ g.E[b]
				t1 := g.Z[b] & g.E[b]
				t2 := g.F[b]
				g.F[b] = g.E[b] ^ (q & (g.Z[b] ^ carry))
				g.D[b] = ex[b] ^ t0
				g.E[b] = t2
				carry = t1 | (t0 & carry)
			}
			g.r ^= q & (carry ^ g.r)

			a := func(k, b int) uint64 { return A[base+k][b] }
			g.X[0], g.Z[2] = bsSbox1(a(0, 2), a(5, 1), a(6, 3), a(8, 0), a(3, 0))
			g.X[1], g.Z[3] = bsSbox2(a(2, 2), a(5, 3), a(6, 0), a(8, 1), a(1, 1))
			g.Y[0], g.X[2] = bsSbox3(a(1, 0), a(4, 1), a(4, 3), a(5, 2), a(0, 3))
			g.Y[1], g.X[3] = bsSbox4(a(0, 1), a(1, 3), a(3, 2), a(7, 0), a(2, 3))
			g.Z[0], g.Y[2] = bsSbox5(a(3, 3), a(5, 0), a(7, 1), a(8, 2), a(4, 2))
			g.Z[1], g.Y[3] = bsSbox6(a(3, 1), a(4, 0), a(6, 2), a(8, 3), a(2, 1))
			g.p, g.q = bsSbox7(a(2, 0), a(6, 1), a(7, 2), a(7, 3), a(1, 2))
			base--
			if !init {
				g.sb[i*8+7-2*j] = g.D[2] ^ g.D[3]
				g.sb[i*8+6-2*j] = g.D[0] ^ g.D[1]
			}
		}
	}
	for i := 0; i < 10; i++ {
		g.A[32+i] = g.A[i]
		g.B[32+i] = g.B[i]
	}
}

// DecryptBatch descrambles up to BatchSize payloads of BatchPayload bytes each, in place, using the bitsliced
// stream cipher and interleaved block decryption. The result equals calling Decrypt on every packet.
func (k *Key) DecryptBatch(pkts [][]byte) {
	if len(pkts) == 0 {
		return
	}
	var g bsRegs
	var m [64]uint64
	for p, d := range pkts {
		m[p] = binary.LittleEndian.Uint64(d[:8])
	}
	transpose64(&m)
	g.sb = m
	k.bsLoad(&g)
	g.run(true)
	for h := 8; h < BatchPayload; h += 8 {
		g.run(false)
		m = g.sb
		transpose64(&m)
		for p, d := range pkts {
			binary.LittleEndian.PutUint64(d[h:], binary.LittleEndian.Uint64(d[h:])^m[p])
		}
	}
	for _, d := range pkts {
		k.decryptBlocks(d)
	}
}

func (k *Key) bsLoad(g *bsRegs) {
	cw := binary.LittleEndian.Uint64(k.cws[:])
	for i := 0; i < 8; i++ {
		for b := 0; b < 4; b++ {
			if cw>>uint(4*i+b)&1 != 0 {
				g.A[32+i][b] = ^uint64(0)
			}
			if cw>>uint(32+4*i+b)&1 != 0 {
				g.B[32+i][b] = ^uint64(0)
			}
		}
	}
}

// decryptBlocks runs the block-cipher half of Decrypt (everything after the stream cipher) on one payload. The
// blocks are independent decryptions, so they go through four at a time; the chaining is applied afterwards:
// plain[i] = D(c[i]) ^ c[i+1].
func (k *Key) decryptBlocks(data []byte) {
	n := len(data) / 8
	var dec [BatchPayload/8 + 1][8]byte
	if n > len(dec) {
		n = len(dec)
	}
	i := 0
	for ; i+4 <= n; i += 4 {
		var w [4][8]byte
		for j := 0; j < 4; j++ {
			copy(w[j][:], data[(i+j)*8:])
		}
		k.blockDecrypt4(&w)
		copy(dec[i:i+4], w[:])
	}
	for ; i < n; i++ {
		copy(dec[i][:], data[i*8:])
		k.blockDecrypt(&dec[i])
	}
	for i := 0; i < n; i++ {
		b := data[i*8 : i*8+8]
		copy(b, dec[i][:])
		if i+1 < n {
			c := data[(i+1)*8 : (i+1)*8+8]
			for j := range b {
				b[j] ^= c[j]
			}
		}
	}
}
