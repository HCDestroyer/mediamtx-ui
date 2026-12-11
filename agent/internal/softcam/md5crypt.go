package softcam

import (
	"crypto/md5"
	"strings"
)

const crypt64 = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// md5Crypt is the classic "$1$" password hash. Newcamd sends the password hashed with the fixed salt "abcdefgh".
func md5Crypt(password, salt string) string {
	pw := []byte(password)
	s := []byte(salt)
	alt := md5.Sum(append(append(append([]byte{}, pw...), s...), pw...))
	h := md5.New()
	h.Write(pw)
	h.Write([]byte("$1$"))
	h.Write(s)
	for n := len(pw); n > 0; n -= 16 {
		if n > 16 {
			h.Write(alt[:])
		} else {
			h.Write(alt[:n])
		}
	}
	for n := len(pw); n > 0; n >>= 1 {
		if n&1 == 1 {
			h.Write([]byte{0})
		} else {
			h.Write(pw[:1])
		}
	}
	sum := h.Sum(nil)
	for i := 0; i < 1000; i++ {
		h = md5.New()
		if i&1 == 1 {
			h.Write(pw)
		} else {
			h.Write(sum)
		}
		if i%3 != 0 {
			h.Write(s)
		}
		if i%7 != 0 {
			h.Write(pw)
		}
		if i&1 == 1 {
			h.Write(sum)
		} else {
			h.Write(pw)
		}
		sum = h.Sum(nil)
	}
	var out strings.Builder
	out.WriteString("$1$" + salt + "$")
	put := func(a, b, c byte, n int) {
		v := uint(a)<<16 | uint(b)<<8 | uint(c)
		for i := 0; i < n; i++ {
			out.WriteByte(crypt64[v&0x3f])
			v >>= 6
		}
	}
	put(sum[0], sum[6], sum[12], 4)
	put(sum[1], sum[7], sum[13], 4)
	put(sum[2], sum[8], sum[14], 4)
	put(sum[3], sum[9], sum[15], 4)
	put(sum[4], sum[10], sum[5], 4)
	put(0, 0, sum[11], 2)
	return out.String()
}
