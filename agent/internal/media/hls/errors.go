// Package hls reads live HLS playlists of MPEG-TS segments without FFmpeg. It never imports package media: the
// caller hands it the variant choice and the redaction function, so the two stay free of cycles.
package hls

import (
	"errors"
	"fmt"
)

// Kind classifies why a reader stopped.
type Kind string

const (
	KindNetwork     Kind = "network"           // reset, timeout, DNS, 5xx after retries
	KindAuth        Kind = "auth"              // 401/403 that a fresh master did not cure
	KindGone        Kind = "gone"              // 404/410 on the playlist, or many segments in a row
	KindStalled     Kind = "stalled"           // the live playlist stopped advancing
	KindBadPlaylist Kind = "bad-playlist"      // not a playlist, or one we cannot use
	KindBadSegment  Kind = "bad-segment"       // too many segments that are not MPEG-TS
	KindTooLarge    Kind = "segment-too-large" // a segment above the memory limit
	KindUnsupported Kind = "unsupported"       // fMP4, LL-HLS, DRM, separate audio: FFmpeg reads it instead
	KindEnded       Kind = "ended"             // the playlist has #EXT-X-ENDLIST and was read to the end
)

// ErrUnsupported matches (errors.Is) every error of kind unsupported: the caller falls back to FFmpeg.
var ErrUnsupported = errors.New("hls: unsupported feature")

// Error is what a reader returns. Msg never holds a URL, a token or a header value.
type Error struct {
	Kind Kind
	Msg  string
}

func (e *Error) Error() string { return "HLS: " + e.Msg }

// Is makes errors.Is(err, ErrUnsupported) true for unsupported errors.
func (e *Error) Is(target error) bool { return target == ErrUnsupported && e.Kind == KindUnsupported }

func newErr(k Kind, format string, a ...any) *Error {
	return &Error{Kind: k, Msg: fmt.Sprintf(format, a...)}
}

// Unsupported builds an unsupported error; the reason is shown to the user, so it must not hold a URL.
func Unsupported(reason string) error { return newErr(KindUnsupported, "%s", reason) }

// KindOf returns the kind of an error from this package, or "" for any other error.
func KindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return ""
}
