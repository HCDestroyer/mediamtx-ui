package engine

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// titleEvery is how often a «now playing» file is read.
const titleEvery = time.Second

// WatchTitleFile follows a text file where the playout program writes the song it plays (ZaraRadio, RadioBOSS,
// SAM and others can) and sends each new title. The first line counts; a file in the Windows code page (what older
// programs write) is read as such.
func (e *Engine) WatchTitleFile(ctx context.Context, path string) {
	last := ""
	t := time.NewTicker(titleEvery)
	defer t.Stop()
	for {
		if b, err := readTitleFile(path); err == nil {
			if title := readTitle(b); title != "" && title != last {
				last = title
				e.SetTitle(ctx, title)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// titleFileMax is how much of the file is read: a title is its first line.
const titleFileMax = 4 << 10

// readTitleFile reads the beginning of a plain file: a device or a pipe could last for ever.
func readTitleFile(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("the title file is not a file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, titleFileMax))
}

func readTitle(b []byte) string {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if i := bytes.IndexAny(b, "\r\n"); i >= 0 {
		b = b[:i]
	}
	return Text(b)
}

// Text reads a title that may be UTF-8 or, from old programs and servers, Windows-1252.
func Text(b []byte) string {
	s := string(b)
	if !utf8.ValidString(s) {
		s = fromCP1252(b)
	}
	return strings.TrimSpace(s)
}

// cp1252 holds the characters Windows-1252 puts at 0x80 to 0x9F; the rest of its upper half is Latin-1.
var cp1252 = [32]rune{'€', '\u0081', '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', '\u008d', 'Ž', '\u008f',
	'\u0090', '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', '\u009d', 'ž', 'Ÿ'}

func fromCP1252(b []byte) string {
	var sb strings.Builder
	for _, c := range b {
		switch {
		case c < 0x80:
			sb.WriteByte(c)
		case c < 0xA0:
			sb.WriteRune(cp1252[c-0x80])
		default:
			sb.WriteRune(rune(c))
		}
	}
	return sb.String()
}
