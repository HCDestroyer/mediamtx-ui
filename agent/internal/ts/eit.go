package ts

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

// PIDEIT carries the DVB event information (ETSI EN 300 468 §5.2.4).
const PIDEIT = 0x12

// TableEITPF is the present/following EIT of the actual transport stream: what a service shows now and next.
const TableEITPF = 0x4E

// Event is a programme of the EIT.
type Event struct {
	ID       uint16
	Start    time.Time // zero when the broadcaster left it undefined
	Duration time.Duration
	Lang     string // ISO 639-2 of the short event descriptor
	Name     string
	Text     string
}

// EITSection is a parsed EIT section. In the present/following table, section 0 holds the present event and section
// 1 the following one.
type EITSection struct {
	Table   byte
	Service uint16
	Version byte
	Number  byte
	Events  []Event
}

var errShortEIT = errors.New("ts: short EIT section")

// ParseEIT reads an EIT section (a CRC-valid one, as the Assembler gives).
func ParseEIT(sec []byte) (*EITSection, error) {
	if len(sec) < 18 || sec[0] < 0x4E || sec[0] > 0x6F {
		return nil, errShortEIT
	}
	end := 3 + int(sec[1]&0x0F)<<8 + int(sec[2]) - 4
	if end > len(sec) || end < 14 {
		return nil, errShortEIT
	}
	s := &EITSection{Table: sec[0], Service: uint16(sec[3])<<8 | uint16(sec[4]), Version: sec[5] >> 1 & 0x1F, Number: sec[6]}
	for i := 14; i+12 <= end; {
		e := Event{ID: uint16(sec[i])<<8 | uint16(sec[i+1]), Start: dvbTime(sec[i+2 : i+7]), Duration: bcdDuration(sec[i+7 : i+10])}
		dl := int(sec[i+10]&0x0F)<<8 | int(sec[i+11])
		i += 12
		if i+dl > end {
			break
		}
		for d := i; d+2 <= i+dl; {
			tag, n := sec[d], int(sec[d+1])
			body := sec[d+2 : min(d+2+n, i+dl)]
			if tag == 0x4D && len(body) >= 5 && e.Name == "" { // short event descriptor
				e.Lang = strings.ToLower(string(body[:3]))
				nl := int(body[3])
				if 4+nl < len(body) {
					e.Name = DVBText(body[4 : 4+nl])
					tl := int(body[4+nl])
					if t := body[5+nl:]; tl <= len(t) {
						e.Text = DVBText(t[:tl])
					}
				}
			}
			d += 2 + n
		}
		i += dl
		s.Events = append(s.Events, e)
	}
	return s, nil
}

// dvbTime reads a 40-bit UTC time: 16-bit Modified Julian Date and 6 BCD digits.
func dvbTime(b []byte) time.Time {
	if b[0] == 0xFF && b[1] == 0xFF {
		return time.Time{}
	}
	mjd := int64(b[0])<<8 | int64(b[1])
	secs := (mjd-40587)*86400 + int64(bcd(b[2]))*3600 + int64(bcd(b[3]))*60 + int64(bcd(b[4]))
	return time.Unix(secs, 0).UTC()
}

func bcdDuration(b []byte) time.Duration {
	return time.Duration(bcd(b[0]))*time.Hour + time.Duration(bcd(b[1]))*time.Minute + time.Duration(bcd(b[2]))*time.Second
}

func bcd(b byte) int { return int(b>>4)*10 + int(b&0x0F) }

// DVBText decodes a DVB string (EN 300 468 annex A): the first byte may choose the character table; with none the
// table is ISO/IEC 6937, where an accent comes before its letter. Control codes become spaces or go away.
func DVBText(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	var s string
	switch c := b[0]; {
	case c == 0x15: // UTF-8
		s = strings.ToValidUTF8(string(b[1:]), "")
	case c == 0x11: // UCS-2, big endian
		var sb strings.Builder
		for i := 1; i+1 < len(b); i += 2 {
			sb.WriteRune(rune(b[i])<<8 | rune(b[i+1]))
		}
		s = sb.String()
	case c == 0x10 && len(b) >= 3: // ISO/IEC 8859-n, n in the next two bytes
		s = iso8859(int(b[2]), b[3:])
	case c >= 0x01 && c <= 0x0B: // ISO/IEC 8859-5 to 15
		s = iso8859(int(c)+4, b[1:])
	case c < 0x20: // tables this decoder does not know (Asian): keep the plain letters
		s = iso8859(1, b[1:])
	default:
		if looksLatin1(b) {
			s = iso8859(1, b)
		} else {
			s = iso6937(b)
		}
	}
	return clean(s)
}

// looksLatin1 catches the many sources that send Latin-1 without saying so (no table byte means ISO/IEC 6937). In
// 6937, 0xE0-0xFF are letters such as Ŧ or ĸ that Spanish or English guides never use, while in Latin-1 they are
// á é í ó ú ñ; and a 6937 accent (0xC1-0xCF) is always followed by its letter, while Latin-1 Á or É may end a word.
func looksLatin1(b []byte) bool {
	for i, c := range b {
		if c >= 0xE0 {
			return true
		}
		if c >= 0xC1 && c <= 0xCF {
			next := byte(0)
			if i+1 < len(b) {
				next = b[i+1]
			}
			if !(next >= 'A' && next <= 'Z' || next >= 'a' && next <= 'z') {
				return true
			}
			// A 6937 accent makes one letter with the next (á, ñ, ü); Latin-1 Á before a consonant ("Área") does not.
			if mark, ok := accents6937[c]; ok && utf8.RuneCountInString(norm.NFC.String(string([]rune{rune(next), mark}))) != 1 {
				return true
			}
		}
	}
	return false
}

var iso8859Tables = map[int]*charmap.Charmap{1: charmap.ISO8859_1, 2: charmap.ISO8859_2, 3: charmap.ISO8859_3, 4: charmap.ISO8859_4,
	5: charmap.ISO8859_5, 6: charmap.ISO8859_6, 7: charmap.ISO8859_7, 8: charmap.ISO8859_8, 9: charmap.ISO8859_9,
	10: charmap.ISO8859_10, 13: charmap.ISO8859_13, 14: charmap.ISO8859_14, 15: charmap.ISO8859_15, 16: charmap.ISO8859_16}

func iso8859(n int, b []byte) string {
	cm, ok := iso8859Tables[n]
	if !ok {
		cm = charmap.ISO8859_1
	}
	var sb strings.Builder
	for _, c := range b {
		if c >= 0x80 && c < 0xA0 {
			sb.WriteRune(rune(c)) // control codes, cleaned below
			continue
		}
		sb.WriteRune(cm.DecodeByte(c))
	}
	return sb.String()
}

// The non-spacing accents of ISO/IEC 6937 (0xC1-0xCF), as Unicode combining marks.
var accents6937 = map[byte]rune{0xC1: 0x300, 0xC2: 0x301, 0xC3: 0x302, 0xC4: 0x303, 0xC5: 0x304, 0xC6: 0x306, 0xC7: 0x307,
	0xC8: 0x308, 0xCA: 0x30A, 0xCB: 0x327, 0xCD: 0x30B, 0xCE: 0x328, 0xCF: 0x30C}

// The spacing characters of ISO/IEC 6937 above 0xA0 that differ from Latin-1 or are worth keeping.
var spacing6937 = map[byte]rune{0xA4: '$', 0xA6: '#', 0xA8: '¤', 0xA9: '‘', 0xAA: '“', 0xAC: '←', 0xAD: '↑', 0xAE: '→', 0xAF: '↓',
	0xB4: '×', 0xB8: '÷', 0xB9: '’', 0xBA: '”', 0xD0: '―', 0xD1: '¹', 0xD2: '®', 0xD3: '©', 0xD4: '™', 0xD5: '♪',
	0xE0: 'Ω', 0xE1: 'Æ', 0xE2: 'Đ', 0xE3: 'ª', 0xE4: 'Ħ', 0xE6: 'Ĳ', 0xE7: 'Ŀ', 0xE8: 'Ł', 0xE9: 'Ø', 0xEA: 'Œ', 0xEB: 'º',
	0xEC: 'Þ', 0xED: 'Ŧ', 0xEE: 'Ŋ', 0xEF: 'ŉ', 0xF0: 'ĸ', 0xF1: 'æ', 0xF2: 'đ', 0xF3: 'ð', 0xF4: 'ħ', 0xF5: 'ı', 0xF6: 'ĳ',
	0xF7: 'ŀ', 0xF8: 'ł', 0xF9: 'ø', 0xFA: 'œ', 0xFB: 'ß', 0xFC: 'þ', 0xFD: 'ŧ', 0xFE: 'ŋ'}

func iso6937(b []byte) string {
	var sb strings.Builder
	for i := 0; i < len(b); i++ {
		c := b[i]
		if mark, ok := accents6937[c]; ok {
			if i+1 < len(b) && b[i+1] >= 0x20 && b[i+1] < 0x7F {
				sb.WriteByte(b[i+1])
				sb.WriteRune(mark)
				i++
			}
			continue
		}
		if r, ok := spacing6937[c]; ok {
			sb.WriteRune(r)
		} else {
			sb.WriteRune(rune(c)) // ASCII, and above 0xA0 as Latin-1: right for most of the rest
		}
	}
	return norm.NFC.String(sb.String())
}

// clean turns the DVB control codes into what a screen shows: 0x8A (line break) a space, the emphasis marks and the
// other control characters nothing; runs of spaces become one.
func clean(s string) string {
	var sb strings.Builder
	space := false
	for _, r := range s {
		switch {
		case r == 0x8A || r == '\n' || r == '\r' || r == '\t' || r == ' ':
			space = sb.Len() > 0
			continue
		case r < 0x20 || (r >= 0x7F && r < 0xA0) || r == utf8.RuneError:
			continue
		}
		if space {
			sb.WriteByte(' ')
			space = false
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// NowNext follows a service's present/following EIT.
type NowNext struct {
	Now, Next *Event
}

// EITReader keeps the present and following events of one service from the packets of PID 0x12.
type EITReader struct {
	asm     Assembler
	service uint16
	seen    [2]int // version+1 of the section kept (0: none)
	events  [2]*Event
}

// NewEITReader reads the present/following events of the service (program number).
func NewEITReader(service uint16) *EITReader {
	return &EITReader{asm: Assembler{Table: TableEITPF}, service: service}
}

// Service is the program number the reader follows.
func (r *EITReader) Service() uint16 { return r.service }

// Feed takes a packet of PID 0x12 and tells whether the present or following event changed.
func (r *EITReader) Feed(p []byte) bool {
	changed := false
	for _, sec := range r.asm.Push(p) {
		// Most sections are other services': skip them before parsing.
		if len(sec) < 7 || uint16(sec[3])<<8|uint16(sec[4]) != r.service || sec[6] > 1 {
			continue
		}
		n := sec[6]
		if r.seen[n] == int(sec[5]>>1&0x1F)+1 {
			continue
		}
		s, err := ParseEIT(sec)
		if err != nil {
			continue
		}
		r.seen[n] = int(s.Version) + 1
		var e *Event
		if len(s.Events) > 0 {
			e = &s.Events[0]
		}
		r.events[n] = e
		changed = true
	}
	return changed
}

// Current is what the reader knows. Without a start time, the present event lasts as long as the broadcaster keeps it.
func (r *EITReader) Current() NowNext { return NowNext{Now: r.events[0], Next: r.events[1]} }

// RewriteEITPF gives a present/following section of another stream as the section of a service of this one: its
// service id and stream ids change, the events and their descriptors stay, and the CRC is computed again.
func RewriteEITPF(sec []byte, service, tsid, onid uint16) []byte {
	out := append([]byte(nil), sec[:len(sec)-4]...)
	out[3], out[4] = byte(service>>8), byte(service)
	out[8], out[9] = byte(tsid>>8), byte(tsid)
	out[10], out[11] = byte(onid>>8), byte(onid)
	return withCRC(out)
}

// BuildEITPF makes a present (number 0) or following (number 1) section with one event, with a short event
// descriptor in Spanish. Text must already be in a DVB table (plain ASCII is).
func BuildEITPF(service, tsid, onid uint16, version, number byte, e Event) []byte {
	toBCD := func(v int) byte { return byte(v/10<<4 | v%10) }
	start := e.Start.UTC()
	mjd := int(start.Unix()/86400) + 40587
	desc := append([]byte{0x4D, 0, 's', 'p', 'a', byte(len(e.Name))}, e.Name...)
	desc = append(append(desc, byte(len(e.Text))), e.Text...)
	desc[1] = byte(len(desc) - 2)
	ev := []byte{byte(e.ID >> 8), byte(e.ID), byte(mjd >> 8), byte(mjd), toBCD(start.Hour()), toBCD(start.Minute()), toBCD(start.Second()),
		toBCD(int(e.Duration.Hours())), toBCD(int(e.Duration.Minutes()) % 60), toBCD(int(e.Duration.Seconds()) % 60),
		0x80 | byte(len(desc)>>8), byte(len(desc))}
	sec := []byte{TableEITPF, 0xF0, 0, byte(service >> 8), byte(service), 0xC1 | version<<1, number, 1,
		byte(tsid >> 8), byte(tsid), byte(onid >> 8), byte(onid), 1, TableEITPF}
	sec = append(append(sec, ev...), desc...)
	return withCRC(sec)
}
