package softcam

import (
	"encoding/hex"
	"testing"
)

// pc1 reproduces OSCam's doPC1: its DES works on keys already permuted by PC1, while Go's crypto/des takes the plain
// key. Applying it to our key must give the bytes OSCam derives, which checks the xor and the 7-bit spreading.
var pc1Table = [7][8]int{
	{57, 49, 41, 33, 25, 17, 9, 1},
	{58, 50, 42, 34, 26, 18, 10, 2},
	{59, 51, 43, 35, 27, 19, 11, 3},
	{60, 52, 44, 36, 63, 55, 47, 39},
	{31, 23, 15, 7, 62, 54, 46, 38},
	{30, 22, 14, 6, 61, 53, 45, 37},
	{29, 21, 13, 5, 28, 20, 12, 4},
}

func pc1(data []byte) {
	var buf [8]byte
	for j := 0; j < 7; j++ {
		for i := 0; i < 8; i++ {
			l := pc1Table[j][i]
			buf[j] |= byte(((int(data[l>>3]) >> uint(8-(l&7))) & 1) << uint(7-i))
		}
	}
	copy(data, buf[:])
}

func TestLoginKeyMatchesOSCamReference(t *testing.T) {
	// Printed by OSCam's nc_des_login_key_get compiled from its own source:
	// base 0102030405060708090a0b0c0d0e, mixed with 0f0e0d0c0b0a09080706050403020100 (14 bytes used).
	const want = "182860e0783810001c3050c0602c0000"
	base, _ := hex.DecodeString("0102030405060708090a0b0c0d0e")
	mix, _ := hex.DecodeString("0f0e0d0c0b0a090807060504030201")
	k := loginKey(base, mix[:14])
	pc1(k[:8])
	pc1(k[8:])
	if got := hex.EncodeToString(k[:]); got != want {
		t.Fatalf("key = %s, OSCam = %s", got, want)
	}
}
