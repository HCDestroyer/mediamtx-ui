//go:build linux && (amd64 || arm64)

package srt

import (
	"net"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// batchSender sends several datagrams with one sendmmsg call. Each datagram would otherwise cost a system call
// of its own, which is the largest single cost of a busy SRT listener.
type batchSender struct {
	rc    syscall.RawConn
	inet6 bool // the socket is AF_INET6 (dual stack): IPv4 peers are addressed as ::ffff:a.b.c.d

	hdrs  []mmsghdr
	iovs  []syscall.Iovec
	names []syscall.RawSockaddrInet6
}

type mmsghdr struct {
	hdr syscall.Msghdr
	n   uint32
	_   [4]byte
}

const maxBatch = 64

func newBatchSender(pc *net.UDPConn) *batchSender {
	rc, err := pc.SyscallConn()
	if err != nil {
		return nil
	}
	b := &batchSender{rc: rc}
	ok := false
	_ = rc.Control(func(fd uintptr) {
		domain, err := syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, 0x27) // SO_DOMAIN
		if err == nil && (domain == syscall.AF_INET || domain == syscall.AF_INET6) {
			b.inet6 = domain == syscall.AF_INET6
			ok = true
		}
	})
	if !ok {
		return nil
	}
	b.hdrs = make([]mmsghdr, maxBatch)
	b.iovs = make([]syscall.Iovec, maxBatch)
	b.names = make([]syscall.RawSockaddrInet6, maxBatch)
	return b
}

func htons(p int) uint16 { return uint16(p>>8) | uint16(p&0xff)<<8 }

// fill prepares message i for the datagram data to addr.
func (b *batchSender) fill(i int, data []byte, addr *net.UDPAddr) bool {
	nm := &b.names[i]
	var nameLen uint32
	if b.inet6 {
		*nm = syscall.RawSockaddrInet6{Family: syscall.AF_INET6, Port: htons(addr.Port)}
		if ip4 := addr.IP.To4(); ip4 != nil {
			nm.Addr[10], nm.Addr[11] = 0xff, 0xff
			copy(nm.Addr[12:], ip4)
		} else if ip6 := addr.IP.To16(); ip6 != nil {
			copy(nm.Addr[:], ip6)
		} else {
			return false
		}
		nameLen = syscall.SizeofSockaddrInet6
	} else {
		ip4 := addr.IP.To4()
		if ip4 == nil {
			return false
		}
		sa := (*syscall.RawSockaddrInet4)(unsafe.Pointer(nm))
		*sa = syscall.RawSockaddrInet4{Family: syscall.AF_INET, Port: htons(addr.Port)}
		copy(sa.Addr[:], ip4)
		nameLen = syscall.SizeofSockaddrInet4
	}
	b.iovs[i] = syscall.Iovec{Base: &data[0], Len: uint64(len(data))}
	b.hdrs[i] = mmsghdr{hdr: syscall.Msghdr{Name: (*byte)(unsafe.Pointer(nm)), Namelen: nameLen, Iov: &b.iovs[i], Iovlen: 1}}
	return true
}

// send writes all the datagrams (data[i] to addrs[i]). A datagram the kernel refuses is dropped, as the single
// WriteTo path always did. It reports false when sendmmsg is not usable at all, so the caller can fall back.
func (b *batchSender) send(data [][]byte, addrs []*net.UDPAddr) (usable bool) {
	var idx [maxBatch]int // position, in data, of each message prepared in the headers
	for len(data) > 0 {
		cnt, consumed := 0, 0
		for consumed < len(data) && cnt < maxBatch {
			if len(data[consumed]) > 0 && b.fill(cnt, data[consumed], addrs[consumed]) {
				idx[cnt] = consumed
				cnt++
			}
			consumed++
		}
		if cnt == 0 {
			data, addrs = data[consumed:], addrs[consumed:]
			continue
		}
		var sent int
		var errno syscall.Errno
		err := b.rc.Write(func(fd uintptr) bool {
			r, _, e := syscall.Syscall6(unix.SYS_SENDMMSG, fd, uintptr(unsafe.Pointer(&b.hdrs[0])), uintptr(cnt), 0, 0, 0)
			if e == syscall.EAGAIN {
				return false // wait until the socket is writable
			}
			sent, errno = int(r), e
			return true
		})
		if err != nil {
			return true // the socket was closed: nothing more to send
		}
		advance := consumed
		switch {
		case errno == syscall.ENOSYS || errno == syscall.EINVAL || errno == syscall.EAFNOSUPPORT:
			return false
		case errno != 0 || sent <= 0:
			// buffer full or unreachable peer: this round is dropped, like WriteTo ignoring its error
		case sent < cnt:
			advance = idx[sent-1] + 1 // the rest is retried from where it stopped
		}
		data, addrs = data[advance:], addrs[advance:]
	}
	return true
}
