// Package softcam is a newcamd client: it asks a card server for the control words that unlock a scrambled service.
// The wire format (a 14 byte key exchange, a 3DES-CBC frame with a checksum and an 8 byte IV, a 12 byte header)
// follows the newcamd 5.25 protocol as implemented by OSCam and mgcamd.
package softcam

import (
	"crypto/cipher"
	"crypto/des"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

// Newcamd command numbers.
const (
	cmdLogin      = 0xe0
	cmdLoginAck   = 0xe1
	cmdLoginNak   = 0xe2
	cmdCardReq    = 0xe3
	cmdCardData   = 0xe4
	cmdKeepalive  = 0xfd
	cmdAddCard    = 0xd3
	clientID      = 0x8888
	headerLen     = 10 // msgid(2) + sid(2) caid(2) provid(3) reserved(1)
	maxFrame      = 400
	loginSalt     = "abcdefgh"
	defaultKeyHex = "0102030405060708091011121314"
)

var errBadFrame = errors.New("newcamd: corrupt frame (wrong DES key?)")

// spreadKey turns a 14 byte key into the 16 bytes of a two-key 3DES key (7 significant bits per byte; the parity bit
// is left to the cipher, which ignores it).
func spreadKey(n []byte) [16]byte {
	var s [16]byte
	for half := 0; half < 2; half++ {
		b := n[half*7 : half*7+7]
		o := half * 8
		s[o+0] = b[0] & 0xfe
		s[o+1] = (b[0]<<7 | b[1]>>1) & 0xfe
		s[o+2] = (b[1]<<6 | b[2]>>2) & 0xfe
		s[o+3] = (b[2]<<5 | b[3]>>3) & 0xfe
		s[o+4] = (b[3]<<4 | b[4]>>4) & 0xfe
		s[o+5] = (b[4]<<3 | b[5]>>5) & 0xfe
		s[o+6] = (b[5]<<2 | b[6]>>6) & 0xfe
		s[o+7] = b[6] << 1
	}
	return s
}

// loginKey mixes a 14 byte base key with a second byte string (repeated over the 14 bytes) into the frame key.
func loginKey(base, mix []byte) [16]byte {
	var k [14]byte
	copy(k[:], base)
	for i, v := range mix {
		k[i%14] ^= v
	}
	return spreadKey(k[:])
}

func ede(key [16]byte) (cipher.Block, error) {
	var k24 [24]byte
	copy(k24[:], key[:])
	copy(k24[16:], key[:8])
	return des.NewTripleDESCipher(k24[:])
}

// seal builds the bytes to send for a plaintext (msgid onwards): padding, checksum, IV and CBC encryption, with the
// two byte length in front.
func seal(plain []byte, key [16]byte) ([]byte, error) {
	if len(plain)+12 > maxFrame {
		return nil, fmt.Errorf("newcamd: message too long (%d bytes)", len(plain))
	}
	block, err := ede(key)
	if err != nil {
		return nil, err
	}
	pad := (8 - (len(plain)+1)%8) % 8
	data := make([]byte, 0, len(plain)+pad+1+8)
	data = append(data, plain...)
	padding := make([]byte, pad+8)
	if _, err := io.ReadFull(rand.Reader, padding); err != nil {
		return nil, err
	}
	data = append(data, padding[:pad]...)
	var sum byte
	for _, b := range data {
		sum ^= b
	}
	data = append(data, sum)
	iv := padding[pad:]
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(data, data)
	data = append(data, iv...)
	out := make([]byte, 2, 2+len(data))
	out[0], out[1] = byte(len(data)>>8), byte(len(data))
	return append(out, data...), nil
}

// open decrypts a received frame (without the two byte length) and checks its checksum. The result is the plaintext
// with its padding and checksum still attached; parse() reads only what the inner length says.
func open(frame []byte, key [16]byte) ([]byte, error) {
	if len(frame) < 16 || len(frame)%8 != 0 {
		return nil, errBadFrame
	}
	block, err := ede(key)
	if err != nil {
		return nil, err
	}
	n := len(frame) - 8
	data := make([]byte, n)
	cipher.NewCBCDecrypter(block, frame[n:]).CryptBlocks(data, frame[:n])
	var sum byte
	for _, b := range data {
		sum ^= b
	}
	if sum != 0 {
		return nil, errBadFrame
	}
	return data, nil
}

// message is one decoded newcamd message.
type message struct {
	id   uint16
	cmd  byte
	data []byte
}

// encode builds the plaintext of a message. The cmd/length bytes come from the data itself for an ECM (the ECM
// section already starts with its table id and length), so callers pass the whole message in raw.
func encode(id uint16, sid, caid uint16, prov uint32, raw []byte) []byte {
	pt := make([]byte, headerLen+len(raw))
	pt[0], pt[1] = byte(id>>8), byte(id)
	pt[2], pt[3] = byte(sid>>8), byte(sid)
	pt[4], pt[5] = byte(caid>>8), byte(caid)
	pt[6], pt[7], pt[8] = byte(prov>>16), byte(prov>>8), byte(prov)
	copy(pt[headerLen:], raw)
	// The inner length excludes the three leading bytes (command and length).
	pt[headerLen+1] = pt[headerLen+1]&0xf0 | byte((len(raw)-3)>>8)&0x0f
	pt[headerLen+2] = byte(len(raw) - 3)
	return pt
}

// command builds a message that has no payload besides a command.
func command(cmd byte, data []byte) []byte {
	raw := make([]byte, 3+len(data))
	raw[0] = cmd
	copy(raw[3:], data)
	return raw
}

// parse reads the plaintext of a frame.
func parse(pt []byte) (message, error) {
	if len(pt) < headerLen+3 {
		return message{}, errBadFrame
	}
	m := pt[headerLen:]
	n := int(m[1]&0x0f)<<8 | int(m[2])
	if 3+n > len(m) {
		return message{}, errBadFrame
	}
	return message{id: uint16(pt[0])<<8 | uint16(pt[1]), cmd: m[0], data: m[3 : 3+n]}, nil
}
