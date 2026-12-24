package radio

import (
	"encoding/base64"
	"encoding/binary"
	"io"
	"net/http"
	"testing"
	"unicode/utf16"
)

// installer is the least of a Windows program that has a version resource.
func installer(description, version string) []byte {
	var rsrc []byte
	for _, kv := range [][2]string{{"FileDescription", description}, {"ProductVersion", version}} {
		for _, s := range kv {
			for _, u := range utf16.Encode([]rune(s + "\x00")) {
				rsrc = binary.LittleEndian.AppendUint16(rsrc, u)
			}
			for len(rsrc)%4 != 0 {
				rsrc = append(rsrc, 0)
			}
		}
		rsrc = append(rsrc, 0x44, 0, 9, 0, 1, 0) // the next string's lengths and type
	}
	b := make([]byte, 64)
	copy(b, "MZ")
	b[0x3c] = 64
	b = append(b, "PE\x00\x00"...)
	coff := make([]byte, 20)
	binary.LittleEndian.PutUint16(coff, 0x8664)
	coff[2] = 1 // one section
	b = append(b, coff...)
	sec := make([]byte, 40)
	copy(sec, ".rsrc")
	binary.LittleEndian.PutUint32(sec[8:], uint32(len(rsrc)))
	binary.LittleEndian.PutUint32(sec[16:], uint32(len(rsrc)))
	binary.LittleEndian.PutUint32(sec[20:], uint32(len(b)+40))
	return append(append(b, sec...), rsrc...)
}

func TestCabina(t *testing.T) {
	s := newSuite(t)
	s.station("live", Input{ID: "main", Name: "Estudio", Password: "password-1"})
	addr, _ := s.addrs()
	get := func(path, pass string) (int, string) {
		req, _ := http.NewRequest("GET", "http://"+addr+cabinaPath+path+"?mount=live", nil)
		req.SetBasicAuth("source", pass)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	const url = "/api/v1/radio/cabina"
	put := func(exe []byte) int {
		return s.call("PUT", url, map[string]string{"data": base64.StdEncoding.EncodeToString(exe)}, nil)
	}
	if code, body := get("", "password-1"); code != 200 || body != "{}" {
		t.Fatalf("nothing on offer: %d %s", code, body)
	}
	for _, bad := range [][]byte{nil, []byte("MZ but no program"), installer("Otro programa", "1.0.0"), installer("Instalador de Nodo Radio Cabina", "../../x")} {
		if code := put(bad); code != 400 {
			t.Fatalf("a bad installer: %d", code)
		}
	}
	exe := installer("Instalador de Nodo Radio Cabina", "0.3.10")
	if code := put(exe); code != 200 {
		t.Fatalf("upload: %d", code)
	}
	var rel cabinaRelease
	if code := s.call("GET", url, nil, &rel); code != 200 || rel.Version != "0.3.10" || rel.Size != int64(len(exe)) || len(rel.SHA256) != 64 {
		t.Fatalf("release: %d %+v", code, rel)
	}
	if code, body := get("/setup.exe", "password-1"); code != 200 || body != string(exe) {
		t.Fatalf("download: %d", code)
	}
	if code, _ := get("/setup.exe", "wrong"); code != 401 {
		t.Fatalf("without the password: %d", code)
	}
	if code, _ := get("/release.json", "password-1"); code != 404 {
		t.Fatalf("another file: %d", code)
	}
	if code := s.call("DELETE", url, nil, nil); code != 204 {
		t.Fatal(code)
	}
	if code, _ := get("/setup.exe", "password-1"); code != 404 {
		t.Fatalf("after taking it away: %d", code)
	}
}
