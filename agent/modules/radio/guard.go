package radio

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// What keeps a public port, and the files behind it, from harm.

const (
	// headMax is the most a client may send before its request (or a SHOUTcast source's headers) ends, read-ahead
	// included.
	headMax = 64 << 10
	// connMax is the most connections the radio port keeps at once, and connPerAddr from one address (a /64 in
	// IPv6). A proxy on this same machine has no limit of its own: every listener comes from it.
	connMax     = 50000
	connPerAddr = 2000
)

var errHead = errors.New("the headers are too long")

// headLimit reads a connection and stops after left bytes; a negative left is no limit.
type headLimit struct {
	r    io.Reader
	left int
}

func (h *headLimit) Read(p []byte) (int, error) {
	if h.left < 0 {
		return h.r.Read(p)
	}
	if h.left == 0 {
		return 0, errHead
	}
	n, err := h.r.Read(p[:min(len(p), h.left)])
	h.left -= n
	return n, err
}

// addrKey is whom a connection counts for; empty for this machine.
func addrKey(a net.Addr) string {
	host, _, _ := net.SplitHostPort(a.String())
	ip := net.ParseIP(host)
	switch {
	case ip == nil || ip.IsLoopback():
		return ""
	case ip.To4() == nil:
		return ip.Mask(net.CIDRMask(64, 128)).String()
	}
	return ip.String()
}

// clientIP is the peer's address; behind a proxy on the same host, the one it says it got the request from: the
// last one of X-Forwarded-For. The ones before it are what the client wrote.
func clientIP(c net.Conn, h http.Header) string {
	host, _, _ := net.SplitHostPort(c.RemoteAddr().String())
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if all := h.Values("X-Forwarded-For"); len(all) > 0 {
			last := all[len(all)-1]
			if f := net.ParseIP(strings.TrimSpace(last[strings.LastIndexByte(last, ',')+1:])); f != nil {
				return f.String()
			}
		}
	}
	return host
}

// hintRe is the types of a source that listeners are told: any other could make a browser run what it sends.
var hintRe = regexp.MustCompile(`^(audio/[A-Za-z0-9.+-]+|application/ogg)(; ?codecs="?[A-Za-z0-9.,+-]+"?)?$`)

func safeHint(ctype string) string {
	if ctype = strings.TrimSpace(ctype); hintRe.MatchString(ctype) {
		return ctype
	}
	return ""
}

var errLinkLocal = errors.New("that address is not one a relay may use")

// dialGuard refuses the addresses a link has no business with: the link's own (169.254.0.0/16, where clouds keep
// their machine's secrets) and, when another server sent it there, this machine.
func dialGuard(redirected bool) func(network, address string, _ syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		host, _, _ := net.SplitHostPort(address)
		host, _, _ = strings.Cut(host, "%")
		ip := net.ParseIP(host)
		if ip == nil || ip.IsLinkLocalUnicast() || ip.IsMulticast() || (redirected && (ip.IsLoopback() || ip.IsUnspecified())) {
			return errLinkLocal
		}
		return nil
	}
}

// writeFile writes a file whole or not at all, and on the disk: a power cut leaves the old one or the new one.
func writeFile(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path+".tmp", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		_ = os.Remove(path + ".tmp")
		return err
	}
	return os.Rename(path+".tmp", path)
}

// writeNew is writeFile in a folder that may not exist yet.
func writeNew(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeFile(path, data, perm)
}
