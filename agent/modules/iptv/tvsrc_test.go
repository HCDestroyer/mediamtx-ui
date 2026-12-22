package iptv

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// tv/tv.js is served and packaged as one file, but it is edited as the pieces in tvsrc/: it must be exactly their
// concatenation in file-name order (what scripts/build-tv-js.mjs writes).
func TestTVJSIsBuiltFromTvsrc(t *testing.T) {
	pieces, err := filepath.Glob(filepath.Join("tvsrc", "*.js"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pieces) == 0 {
		t.Fatal("no pieces in tvsrc/")
	}
	sort.Strings(pieces)
	var built bytes.Buffer
	for _, p := range pieces {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if n := bytes.Count(b, []byte("\n")); n > 800 {
			t.Errorf("%s has %d lines; keep each piece under 800 lines and split it at a section", p, n)
		}
		built.Write(b)
	}
	current, err := os.ReadFile(filepath.Join("tv", "tv.js"))
	if err != nil {
		t.Fatal(err)
	}
	// Compared with LF line ends: a Windows checkout (core.autocrlf) may hold some files with CRLF.
	lf := func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }
	if !bytes.Equal(lf(current), lf(built.Bytes())) {
		names := make([]string, len(pieces))
		for i, p := range pieces {
			names[i] = filepath.Base(p)
		}
		t.Fatalf("tv/tv.js is not the concatenation of tvsrc/{%s}: edit the pieces in tvsrc/ and run "+
			"`node scripts/build-tv-js.mjs` from the repo root", strings.Join(names, ","))
	}
}
