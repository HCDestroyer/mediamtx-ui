package iptv

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"runtime"
	"strings"
	"time"

	"nodo/agent/internal/auth"
)

// Who is calling and how often a password may be tried.

// guesses slows down password guessing per network (an IPv6 /64 counts as one). A player that keeps sending a stale
// password is charged once.
var guesses = auth.NewLimiter(10, time.Second, 2*time.Minute)

// queueFor is how long a login waits its turn when many come at once from one address.
const queueFor = 8 * time.Second

// hashing bounds the passwords checked at the same time: each takes a processor for some milliseconds, and anyone can
// ask for it without an account.
var hashing = make(chan struct{}, max(1, runtime.NumCPU()/2))

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// trusted reports whether what a peer says about whom it calls for is believed: a proxy on this machine, or one the
// operator listed. Not any private address: the subscribers of an access network have private addresses too.
func trusted(peer netip.Addr, proxies []string) bool {
	return peer.IsLoopback() || len(proxies) > 0 && allowedIP(proxies, peer.String())
}

// clientAddr is the caller's address: the peer's or, behind trusted proxies, the last one of X-Forwarded-For that is
// not one of them. The ones before it are whatever the client wrote.
func clientAddr(r *http.Request, proxies []string) string {
	ip := remoteIP(r)
	peer, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0 && trusted(peer.Unmap(), proxies); i-- {
		a, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(hops[i]), "[]"))
		if err != nil {
			break
		}
		peer, ip = a, a.Unmap().String()
	}
	return ip
}

// checkLogin checks a subscriber's user and password for a request. wait is how long the caller's network must wait
// before trying again; 0 with ErrBadLogin when they are wrong. A pair that worked minutes ago goes through even when
// the network is waiting: somebody else behind the same address may be the one guessing.
func (m *Module) checkLogin(ctx context.Context, ip, user, pass string) (sub Subscriber, wait time.Duration, err error) {
	if sub, ok := m.store.Remembered(user, pass); ok {
		return sub, 0, nil
	}
	key := auth.NetKey(ip)
	wait, leave := guesses.EnterQueue(ctx, key, queueFor)
	if wait > 0 {
		return Subscriber{}, wait, ErrBadLogin
	}
	defer leave()
	if sub, err = m.store.Login(user, pass); err != nil {
		if errors.Is(err, ErrBadLogin) {
			guesses.FailGuess(key, user, pass)
		}
		return Subscriber{}, 0, err
	}
	guesses.SucceedAs(key, user)
	return sub, 0, nil
}
