package radio

import "math"

// Silence is found without decoding, from what the encoder wrote in each frame.
//
// MP3: a layer III frame's side information gives, for every granule and channel, the global gain and the Huffman
// table of each region of big values; each table caps the quantized values it can code (table 1: 1, tables 2-3: 2 …
// table 15: 15, tables 16-31: 15 + 2^linbits - 1) and the count1 region holds only 0 or 1. So |q|^(4/3) ×
// 2^((global_gain-210)/4) bounds every spectral line of the granule (scale factors and subblock gains only lower it).
// The bound is in the encoder's own scale; quietDb was measured with LAME through FFmpeg at 64, 128 and 320 kbps:
// tones at −60 dBFS stay under it in every frame, tones at −40 dBFS and louder never do.
//
// AAC: a frame is quiet when every band of its channels uses the zero codebook (nothing coded): digital silence.
//
// Ogg (Opus, Vorbis) and anything else is never called quiet.

// quietDb is the bound under which an MP3 granule is silence (see above; about −60 dBFS).
const quietDb = -62.0

// tableMax is the largest value each Huffman table of layer III codes.
var tableMax = [32]int{0, 1, 2, 2, 0, 3, 3, 5, 5, 5, 7, 7, 7, 15, 0, 15,
	15 + 1, 15 + 3, 15 + 7, 15 + 15, 15 + 63, 15 + 255, 15 + 1023, 15 + 8191,
	15 + 15, 15 + 31, 15 + 63, 15 + 127, 15 + 255, 15 + 511, 15 + 2047, 15 + 8191}

// granuleDb is the bound on the loudest spectral line of a granule.
func granuleDb(gain, maxQ int) float64 {
	return 1.505*float64(gain-210) + 26.67*math.Log10(float64(max(maxQ, 1)))
}

// Quietness of a frame.
const (
	quietUnknown int8 = iota // not MP3 or AAC, or a frame this reader does not follow
	quietNo
	quietYes
)

// bits reads big-endian bit fields.
type bits struct {
	b   []byte
	pos int
}

func (r *bits) read(n int) (int, bool) {
	v := 0
	for range n {
		i := r.pos >> 3
		if i >= len(r.b) {
			return 0, false
		}
		v = v<<1 | int(r.b[i]>>(7-uint(r.pos&7))&1)
		r.pos++
	}
	return v, true
}

// mp3Quiet reads the side information of an MPEG audio layer III frame.
func mp3Quiet(fr []byte) int8 {
	if len(fr) < 6 || fr[0] != 0xff || fr[1]&0xe0 != 0xe0 || (fr[1]>>1)&3 != 1 {
		return quietUnknown // not layer III
	}
	mpeg1 := (fr[1]>>3)&3 == 3
	mono := fr[3]>>6 == 3
	off := 4
	if fr[1]&1 == 0 {
		off += 2 // CRC
	}
	r := bits{b: fr[off:]}
	nch, ngr := 2, 2
	if mono {
		nch = 1
	}
	skip := 0
	if mpeg1 {
		skip = 9 + 3 + 4*nch // main_data_begin, private bits, scfsi
		if mono {
			skip = 9 + 5 + 4
		}
	} else {
		ngr = 1
		skip = 8 + 2 // main_data_begin, private bits
		if mono {
			skip = 8 + 1
		}
	}
	if _, ok := r.read(skip); !ok {
		return quietUnknown
	}
	// Per granule and channel: part2_3_length 12, big_values 9, global_gain 8, scalefac_compress 4 (MPEG-1) or 9,
	// window_switching_flag 1, then 22 bits with the table selects, then 3 bits (MPEG-1) or 2.
	sfc, tail := 4, 3
	if !mpeg1 {
		sfc, tail = 9, 2
	}
	for range ngr * nch {
		p23, ok1 := r.read(12)
		big, ok2 := r.read(9)
		gain, ok3 := r.read(8)
		_, ok4 := r.read(sfc)
		wsf, ok5 := r.read(1)
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
			return quietUnknown
		}
		var tables [3]int
		n := 3
		if wsf == 1 {
			if _, ok := r.read(3); !ok { // block_type, mixed_block_flag
				return quietUnknown
			}
			n = 2
		}
		for i := range n {
			v, ok := r.read(5)
			if !ok {
				return quietUnknown
			}
			tables[i] = v
		}
		if wsf == 1 {
			_, ok := r.read(9) // subblock gains
			if !ok {
				return quietUnknown
			}
		} else if _, ok := r.read(7); !ok { // region counts
			return quietUnknown
		}
		if _, ok := r.read(tail); !ok {
			return quietUnknown
		}
		if p23 == 0 {
			continue // nothing coded: silence
		}
		maxQ := 1 // count1 values
		if big > 0 {
			for _, t := range tables[:n] {
				maxQ = max(maxQ, tableMax[t])
			}
		}
		if granuleDb(gain, maxQ) > quietDb {
			return quietNo
		}
	}
	return quietYes
}

// frameQuiet tells the quietness of an MPEG audio or ADTS frame.
func frameQuiet(fr []byte) int8 {
	if len(fr) < 2 || fr[0] != 0xff {
		return quietUnknown
	}
	if fr[1]&0xf6 == 0xf0 { // ADTS: sync, layer 0
		return aacQuiet(fr)
	}
	return mp3Quiet(fr)
}

// aacQuiet reads the section data of the channels of an ADTS frame with one raw data block (AAC LC).
func aacQuiet(fr []byte) int8 {
	if len(fr) < 9 || fr[6]&3 != 0 {
		return quietUnknown // several raw data blocks
	}
	off := 7
	if fr[1]&1 == 0 {
		off = 9 // CRC
	}
	r := bits{b: fr[off:]}
	checked := false
	for {
		id, ok := r.read(3)
		if !ok {
			return quietUnknown
		}
		switch id {
		case 0, 3: // single channel, LFE
			if _, ok := r.read(4); !ok {
				return quietUnknown
			}
			if q := aacChannel(&r, nil); q != quietYes {
				return q
			}
		case 1: // channel pair
			_, ok1 := r.read(4) // element tag
			common, ok2 := r.read(1)
			if !ok1 || !ok2 {
				return quietUnknown
			}
			var info *icsInfo
			if common == 1 {
				i, ok := readIcsInfo(&r)
				if !ok {
					return quietUnknown
				}
				ms, ok := r.read(2)
				if !ok {
					return quietUnknown
				}
				if ms == 1 {
					if _, ok := r.read(i.maxSfb * i.groups); !ok {
						return quietUnknown
					}
				}
				info = &i
			}
			for range 2 {
				if q := aacChannel(&r, info); q != quietYes {
					return q
				}
			}
		default: // fill (SBR), data, program config, coupling, end: the channels before tell
			if !checked {
				return quietUnknown
			}
			return quietYes
		}
		checked = true
	}
}

type icsInfo struct {
	short          bool
	maxSfb, groups int
}

func readIcsInfo(r *bits) (icsInfo, bool) {
	v, ok := r.read(4) // reserved, window_sequence, window_shape
	if !ok {
		return icsInfo{}, false
	}
	i := icsInfo{groups: 1}
	if v>>1&3 == 2 { // eight short windows
		i.short = true
		sfb, ok1 := r.read(4)
		grouping, ok2 := r.read(7)
		if !ok1 || !ok2 {
			return icsInfo{}, false
		}
		i.maxSfb = sfb
		for b := 6; b >= 0; b-- {
			if grouping>>b&1 == 0 {
				i.groups++
			}
		}
		return i, true
	}
	sfb, ok1 := r.read(6)
	pred, ok2 := r.read(1)
	if !ok1 || !ok2 || pred == 1 { // prediction is AAC Main, not followed
		return icsInfo{}, false
	}
	i.maxSfb = sfb
	return i, true
}

// aacChannel reads one channel's stream; it can go on past it only when nothing was coded.
func aacChannel(r *bits, common *icsInfo) int8 {
	if _, ok := r.read(8); !ok { // global gain
		return quietUnknown
	}
	var info icsInfo
	if common != nil {
		info = *common
	} else {
		i, ok := readIcsInfo(r)
		if !ok {
			return quietUnknown
		}
		info = i
	}
	lenBits := 5
	if info.short {
		lenBits = 3
	}
	esc := 1<<lenBits - 1
	for range info.groups {
		for k := 0; k < info.maxSfb; {
			cb, ok := r.read(4)
			if !ok {
				return quietUnknown
			}
			if cb != 0 {
				return quietNo
			}
			n := 0
			for {
				inc, ok := r.read(lenBits)
				if !ok {
					return quietUnknown
				}
				n += inc
				if inc != esc {
					break
				}
			}
			if n == 0 {
				return quietUnknown
			}
			k += n
		}
	}
	// No scale factors and no spectral data follow for zero bands; pulse, TNS and gain control must be absent.
	flags, ok := r.read(3)
	if !ok || flags != 0 {
		return quietUnknown
	}
	return quietYes
}
