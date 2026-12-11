package softcam

import "testing"

func TestMD5CryptKnownValues(t *testing.T) {
	// Produced with: openssl passwd -1 -salt abcdefgh <password>
	cases := map[string]string{
		"secret":                               "$1$abcdefgh$cHJi5PXp/ki/ktXzqlk6I1",
		"":                                     "$1$abcdefgh$M55TzYaaccxVGbptZWaxX/",
		"a-longer-password-than-sixteen-bytes": "$1$abcdefgh$5L2nyH/LhYrmP2fKIVQ/g1",
		"x":                                    "$1$abcdefgh$znAnv9M.XU2pRYfmSs46h/",
	}
	for pw, want := range cases {
		if got := md5Crypt(pw, "abcdefgh"); got != want {
			t.Errorf("%q: got %s want %s", pw, got, want)
		}
	}
}
