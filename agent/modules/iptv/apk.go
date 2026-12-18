package iptv

import (
	"archive/zip"
	"encoding/binary"
	"fmt"
	"io"
	"unicode/utf16"
)

// The Android app updates itself from the node: the operator uploads the APK in the panel and every app on an older
// version offers it. Nodo reads the package and version straight from the APK, so nobody types them.

// apkInfo is what Nodo reads from an APK's manifest.
type apkInfo struct {
	Package     string
	VersionCode int64
	VersionName string
}

// readAPK opens an APK (a zip) and reads its binary AndroidManifest.xml.
func readAPK(r io.ReaderAt, size int64) (apkInfo, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return apkInfo{}, fmt.Errorf("%w: not an APK (%v)", ErrInvalid, err)
	}
	for _, f := range z.File {
		if f.Name != "AndroidManifest.xml" {
			continue
		}
		if f.UncompressedSize64 > 4<<20 {
			return apkInfo{}, fmt.Errorf("%w: the manifest is too large", ErrInvalid)
		}
		rc, err := f.Open()
		if err != nil {
			return apkInfo{}, err
		}
		defer rc.Close()
		data, err := io.ReadAll(io.LimitReader(rc, 4<<20))
		if err != nil {
			return apkInfo{}, err
		}
		return readManifest(data)
	}
	return apkInfo{}, fmt.Errorf("%w: the APK has no AndroidManifest.xml", ErrInvalid)
}

// Android's resource ids of the manifest attributes Nodo needs; package has none.
const (
	attrVersionCode = 0x0101021b
	attrVersionName = 0x0101021c
)

var errManifest = fmt.Errorf("%w: the APK's manifest cannot be read", ErrInvalid)

// readManifest reads the <manifest> element of Android's binary XML: its string pool, its resource map (which ties
// attribute names to Android's ids) and the attributes of the first element.
func readManifest(b []byte) (apkInfo, error) {
	le := binary.LittleEndian
	if len(b) < 8 || le.Uint16(b) != 0x0003 {
		return apkInfo{}, errManifest
	}
	var strs []string
	var resMap []uint32
	for off := int(le.Uint16(b[2:])); off+8 <= len(b); {
		typ, hdr, size := le.Uint16(b[off:]), int(le.Uint16(b[off+2:])), int(le.Uint32(b[off+4:]))
		if size < 8 || off+size > len(b) {
			return apkInfo{}, errManifest
		}
		chunk := b[off : off+size]
		switch typ {
		case 0x0001: // string pool
			var err error
			if strs, err = stringPool(chunk); err != nil {
				return apkInfo{}, err
			}
		case 0x0180: // resource map
			for i := hdr; i+4 <= len(chunk); i += 4 {
				resMap = append(resMap, le.Uint32(chunk[i:]))
			}
		case 0x0102: // start of an element: the first is <manifest>
			if len(chunk) < 36 {
				return apkInfo{}, errManifest
			}
			str := func(i uint32) string {
				if int(i) < len(strs) {
					return strs[i]
				}
				return ""
			}
			if str(le.Uint32(chunk[20:])) != "manifest" {
				return apkInfo{}, errManifest
			}
			attrStart, attrSize, count := int(le.Uint16(chunk[24:])), int(le.Uint16(chunk[26:])), int(le.Uint16(chunk[28:]))
			var info apkInfo
			for k := range count {
				a := 16 + attrStart + k*attrSize
				if attrSize < 20 || a+20 > len(chunk) {
					return apkInfo{}, errManifest
				}
				name, raw := le.Uint32(chunk[a+4:]), le.Uint32(chunk[a+8:])
				dataType, data := chunk[a+15], le.Uint32(chunk[a+16:])
				var id uint32
				if int(name) < len(resMap) {
					id = resMap[name]
				}
				text := str(raw)
				if text == "" && dataType == 0x03 {
					text = str(data)
				}
				switch {
				case id == attrVersionCode || (id == 0 && str(name) == "versionCode"):
					if dataType >= 0x10 && dataType <= 0x11 {
						info.VersionCode = int64(data)
					}
				case id == attrVersionName || (id == 0 && str(name) == "versionName"):
					info.VersionName = text
				case str(name) == "package":
					info.Package = text
				}
			}
			if info.Package == "" || info.VersionCode <= 0 {
				return apkInfo{}, errManifest
			}
			return info, nil
		}
		off += size
	}
	return apkInfo{}, errManifest
}

// stringPool decodes a binary XML string pool, UTF-8 or UTF-16.
func stringPool(c []byte) ([]string, error) {
	le := binary.LittleEndian
	if len(c) < 28 {
		return nil, errManifest
	}
	count, flags, start := int(le.Uint32(c[8:])), le.Uint32(c[16:]), int(le.Uint32(c[20:]))
	utf8 := flags&0x100 != 0
	if count < 0 || count > 1<<20 || 28+count*4 > len(c) {
		return nil, errManifest
	}
	out := make([]string, count)
	for i := range count {
		p := start + int(le.Uint32(c[28+i*4:]))
		if p >= len(c) {
			return nil, errManifest
		}
		if utf8 {
			_, n := strLen8(c[p:]) // length in UTF-16 units, unused
			l, m := strLen8(c[p+n:])
			s := p + n + m
			if s+l > len(c) {
				return nil, errManifest
			}
			out[i] = string(c[s : s+l])
			continue
		}
		if p+2 > len(c) {
			return nil, errManifest
		}
		l, s := int(le.Uint16(c[p:])), p+2
		if l&0x8000 != 0 {
			if p+4 > len(c) {
				return nil, errManifest
			}
			l, s = (l&0x7fff)<<16|int(le.Uint16(c[p+2:])), p+4
		}
		if s+l*2 > len(c) {
			return nil, errManifest
		}
		u := make([]uint16, l)
		for k := range u {
			u[k] = le.Uint16(c[s+k*2:])
		}
		out[i] = string(utf16.Decode(u))
	}
	return out, nil
}

// strLen8 reads a UTF-8 pool length: one byte, or two when the high bit is set.
func strLen8(b []byte) (int, int) {
	if len(b) == 0 {
		return 0, 1
	}
	if b[0]&0x80 == 0 || len(b) < 2 {
		return int(b[0]), 1
	}
	return int(b[0]&0x7f)<<8 | int(b[1]), 2
}

