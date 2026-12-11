// Package csa implements DVB-CSA (Common Scrambling Algorithm v1), the cipher used on most pay-TV transport streams.
//
// The algorithm and its tables are a Go port of libdvbcsa by Alexandre Becoulet (GPL-2.0-or-later, see
// https://www.videolan.org/developers/libdvbcsa.html); because of that, this package is GPL-2.0-or-later too. It is
// the plain (non-bitslice) variant: simple and fast enough for a few hundred Mbps per core.
package csa

import "encoding/binary"

const keySchedule = 56

// Key is the expanded form of one 8-byte control word.
type Key struct {
	cws [8]byte // control word with the nibbles of every byte swapped, as the stream cipher wants it
	sch [keySchedule]byte
}

// NewKey expands a control word.
func NewKey(cw [8]byte) *Key {
	k := &Key{}
	k.Set(cw)
	return k
}

// Set replaces the control word.
func (k *Key) Set(cw [8]byte) {
	a := binary.LittleEndian.Uint64(cw[:])
	binary.LittleEndian.PutUint64(k.cws[:], (a&0xf0f0f0f0f0f0f0f0)>>4|(a&0x0f0f0f0f0f0f0f0f)<<4)
	var ks [7]uint64
	ks[6] = a
	for i := 6; i > 0; i-- {
		ks[i-1] = permuteKey(ks[i])
	}
	for i := 0; i < 7; i++ {
		for j := 0; j < 8; j++ {
			k.sch[i*8+j] = byte(ks[i]>>(uint(j)*8)) ^ byte(i)
		}
	}
}

func permuteKey(k uint64) uint64 {
	var n uint64
	for i := 0; i < 8; i++ {
		n |= keyPerm[i*256+int(k&0xff)]
		k >>= 8
	}
	return n
}

func (k *Key) blockDecrypt(w *[8]byte) {
	w0, w1, w2, w3, w4, w5, w6, w7 := w[0], w[1], w[2], w[3], w[4], w[5], w[6], w[7]
	for i := keySchedule - 1; i >= 0; i-- {
		s := blockSbox[k.sch[i]^w6]
		l := w7 ^ s
		w7 = w6
		w6 = w5 ^ blockPerm[s]
		w5 = w4
		w4 = w3 ^ l
		w3 = w2 ^ l
		w2 = w1 ^ l
		w1 = w0
		w0 = l
	}
	w[0], w[1], w[2], w[3], w[4], w[5], w[6], w[7] = w0, w1, w2, w3, w4, w5, w6, w7
}

func (k *Key) blockEncrypt(w *[8]byte) {
	for i := 0; i < keySchedule; i++ {
		s := blockSbox[k.sch[i]^w[7]]
		l := w[1]
		w[1] = w[2] ^ w[0]
		w[2] = w[3] ^ w[0]
		w[3] = w[4] ^ w[0]
		w[4] = w[5]
		w[5] = w[6] ^ blockPerm[s]
		w[6] = w[7]
		w[7] = w[0] ^ s
		w[0] = l
	}
}

// Decrypt descrambles a transport packet payload in place (the length may be any value of 8 or more; a trailing
// partial block is only touched by the stream cipher, as the standard says).
func (k *Key) Decrypt(data []byte) {
	if len(data) < 8 {
		return
	}
	var iv [8]byte
	copy(iv[:], data)
	k.streamXor(&iv, data[8:])
	if len(data) <= BatchPayload+8 {
		k.decryptBlocks(data)
		return
	}
	whole := len(data) &^ 7
	var w [8]byte
	copy(w[:], data[:8])
	k.blockDecrypt(&w)
	copy(data[:8], w[:])
	for i := 8; i < whole; i += 8 {
		// The previous (already decrypted) block is chained with this still-scrambled one.
		for j := 0; j < 8; j++ {
			data[i-8+j] ^= data[i+j]
		}
		copy(w[:], data[i:i+8])
		k.blockDecrypt(&w)
		copy(data[i:i+8], w[:])
	}
}

// Encrypt scrambles a payload in place. It exists for tests and for building test streams.
func (k *Key) Encrypt(data []byte) {
	if len(data) < 8 {
		return
	}
	whole := len(data) &^ 7
	var w [8]byte
	copy(w[:], data[whole-8:whole])
	k.blockEncrypt(&w)
	copy(data[whole-8:whole], w[:])
	for i := whole - 16; i >= 0; i -= 8 {
		for j := 0; j < 8; j++ {
			data[i+j] ^= data[i+8+j]
		}
		copy(w[:], data[i:i+8])
		k.blockEncrypt(&w)
		copy(data[i:i+8], w[:])
	}
	var iv [8]byte
	copy(iv[:], data)
	k.streamXor(&iv, data[8:])
}

func swapNibbles(b byte) byte { return b>>4 | b<<4 }

func streamRotate(pqzyx, x uint32) uint32 {
	if pqzyx&0x1000 != 0 {
		return (x<<1 | (x>>3)&1) & 0xf
	}
	return x
}

func streamSboxes(a uint64) uint32 {
	var t uint64
	t = a & 0x2018004200
	res := uint32(streamSbox[1*32+int((t>>37^t>>27^t>>25^t>>11^t>>5)&0x1f)])
	t = a & 0x4201480000
	res |= uint32(streamSbox[4*32+int((t>>38^t>>32^t>>22^t>>16^t>>18)&0x1f)])
	t = a & 0x8040122000
	res |= uint32(streamSbox[5*32+int((t>>39^t>>29^t>>18^t>>14^t>>9)&0x1f)])
	t = a & 0x1082010040
	res |= uint32(streamSbox[0*32+int((t>>36^t>>30^t>>23^t>>3^t>>12)&0x1f)])
	t = a & 0x0004a00180
	res |= uint32(streamSbox[2*32+int((t>>26^t>>22^t>>19^t>>5^t>>3)&0x1f)])
	t = a & 0x0100048820
	res |= uint32(streamSbox[3*32+int((t>>32^t>>17^t>>9^t>>2^t>>11)&0x1f)])
	t = a & 0x0c20001400
	res |= uint32(streamSbox[6*32+int((t>>35^t>>33^t>>27^t>>9^t>>6)&0x1f)])
	return res
}

func streamBSel(b uint64) uint32 {
	t := uint32(b >> 9)
	return ((t ^ t>>27) & 0x8) ^
		(t >> 18 & 0x9) ^
		((t>>22 ^ t>>7) & 0x4) ^
		(t >> 4 & 0x5) ^
		((t>>24 ^ t>>6 ^ t>>11) & 0x2) ^
		((t>>29 ^ t>>23) & 0x1) ^
		(t >> 13 & 0xe)
}

func streamCfed(pqzyx, cfed uint32) uint32 {
	return (cfed&0x0f00)>>4 | uint32(streamCdef[((cfed&0x10ff)|(pqzyx&0x2f00))>>4])
}

type streamState struct {
	a, b        uint64
	pqzyx, cfed uint32
}

func (s *streamState) initRound(iv uint32) {
	s.a <<= 4
	s.a |= (uint64(s.a>>40) ^ uint64(s.pqzyx) ^ uint64(s.cfed) ^ uint64(iv>>4)) & 0x0f
	tmp := (uint32(s.b>>24) ^ uint32(s.b>>36) ^ s.pqzyx>>4 ^ iv) & 0x0f
	tmp = streamRotate(s.pqzyx, tmp)
	s.b <<= 4
	s.b |= uint64(tmp)
	s.cfed = streamCfed(s.pqzyx, s.cfed) ^ streamBSel(s.b)
	s.pqzyx = streamSboxes(s.a)
}

func (s *streamState) round() {
	s.a <<= 4
	s.a |= (uint64(s.a>>40) ^ uint64(s.pqzyx)) & 0xf
	tmp := (uint32(s.b>>24) ^ uint32(s.b>>36) ^ s.pqzyx>>4) & 0xf
	s.b <<= 4
	s.b |= uint64(streamRotate(s.pqzyx, tmp))
	s.cfed = streamCfed(s.pqzyx, s.cfed) ^ streamBSel(s.b)
	s.pqzyx = streamSboxes(s.a)
}

func (k *Key) streamXor(iv *[8]byte, data []byte) {
	a := uint64(binary.LittleEndian.Uint32(k.cws[:4]))
	b := uint64(binary.LittleEndian.Uint32(k.cws[4:]))
	var pqzyx, cfed uint32

	// The registers stay in local variables so they live in CPU registers. initStep also mixes a byte of the IV in.
	initStep := func(v uint32) {
		a = a<<4 | (a>>36^uint64(pqzyx)^uint64(cfed)^uint64(v>>4))&0x0f
		tmp := (uint32(b>>24) ^ uint32(b>>36) ^ pqzyx>>4 ^ v) & 0x0f
		if pqzyx&0x1000 != 0 {
			tmp = (tmp<<1 | (tmp>>3)&1) & 0xf
		}
		b = b<<4 | uint64(tmp)
		cfed = (cfed&0x0f00)>>4 | uint32(streamCdef[((cfed&0x10ff)|(pqzyx&0x2f00))>>4])
		cfed ^= streamBSel(b)
		pqzyx = streamSboxes(a)
	}
	runStep := func() {
		a = a<<4 | (a>>36^uint64(pqzyx))&0x0f
		tmp := (uint32(b>>24) ^ uint32(b>>36) ^ pqzyx>>4) & 0x0f
		if pqzyx&0x1000 != 0 {
			tmp = (tmp<<1 | (tmp>>3)&1) & 0xf
		}
		b = b<<4 | uint64(tmp)
		cfed = (cfed&0x0f00)>>4 | uint32(streamCdef[((cfed&0x10ff)|(pqzyx&0x2f00))>>4])
		cfed ^= streamBSel(b)
		pqzyx = streamSboxes(a)
	}
	for i := 0; i < 8; i++ {
		v := uint32(iv[i])
		n := uint32(swapNibbles(iv[i]))
		initStep(v)
		initStep(n)
		initStep(v)
		initStep(n)
	}
	for i := range data {
		var out byte
		runStep()
		out |= streamOut[cfed&0xf] & 0xc0
		runStep()
		out |= streamOut[cfed&0xf] & 0x30
		runStep()
		out |= streamOut[cfed&0xf] & 0x0c
		runStep()
		out |= streamOut[cfed&0xf] & 0x03
		data[i] ^= out
	}
}
