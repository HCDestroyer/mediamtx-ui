package auth

import (
	"context"
	"crypto/sha256"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limiter slows down password guessing per key (for example the client address): the first failures are
// free, then the wait doubles up to a maximum.
type Limiter struct {
	mu       sync.Mutex
	now      func() time.Time
	free     int
	base     time.Duration
	max      time.Duration
	attempts map[string]*attempt
	running  map[string]int // attempts being checked right now, by key
}

type attempt struct {
	failures int
	until    time.Time
	settled  time.Time      // failures are forgotten one by one from here
	users    map[string]int // the failures of each user name, so its own good login takes only those back
	guesses  []string       // fingerprints of the last wrong credentials, so a repeat is not charged again
}

const (
	// guessMemory is how many wrong credentials per key are remembered.
	guessMemory = 8
	// maxKeys bounds the memory of a limiter under a scan from many addresses.
	maxKeys = 10_000
	// maxUsers is how many user names per key have their failures told apart.
	maxUsers = 32
	// busyWait is the wait answered to a key that already has too many attempts being checked.
	busyWait = time.Second
)

// NewLimiter allows `free` failures, then waits base, 2*base, 4*base… up to max. One failure is forgotten for each
// max that goes by, so an address many people share does not carry everyone's mistakes for ever.
func NewLimiter(free int, base, max time.Duration) *Limiter {
	return &Limiter{now: time.Now, free: free, base: base, max: max, attempts: map[string]*attempt{}, running: map[string]int{}}
}

// NetKey is the limiter key of an address. Whoever has IPv6 has a whole /64 to guess from, so it counts as one.
func NetKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap().WithZone("")
	if a.Is4() {
		return a.String()
	}
	p, _ := a.Prefix(64)
	return p.String()
}

// Wait returns how long the key must wait before trying again; zero means go ahead.
func (l *Limiter) Wait(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.wait(key)
}

func (l *Limiter) wait(key string) time.Duration {
	if a := l.attempts[key]; a != nil {
		if d := a.until.Sub(l.now()); d > 0 {
			return d
		}
	}
	return 0
}

// Enter is Wait for an attempt that starts now: with a zero wait the caller checks the credentials and calls leave
// when done (after Fail or Succeed). Attempts sent at the same time count as failures until they are answered, so a
// burst cannot slip past the limit before the first one is charged.
func (l *Limiter) Enter(key string) (wait time.Duration, leave func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d := l.wait(key); d > 0 {
		return d, func() {}
	}
	failures := 0
	if a := l.attempts[key]; a != nil {
		l.settle(a)
		failures = a.failures
	}
	if n := l.running[key]; n > 0 && failures+n > l.free {
		return busyWait, func() {}
	}
	l.running[key]++
	var once sync.Once
	return 0, func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.running[key]--; l.running[key] <= 0 {
				delete(l.running, key)
			}
		})
	}
}

// EnterQueue is Enter for a check many honest clients of one address start at once (the TVs of a hotel after a
// restart): instead of being turned away they wait their turn, for as long as patience and ctx allow. A key that has
// to wait for its failures is told so at once.
func (l *Limiter) EnterQueue(ctx context.Context, key string, patience time.Duration) (wait time.Duration, leave func()) {
	end := time.Now().Add(patience)
	for {
		l.mu.Lock()
		penalty := l.wait(key)
		l.mu.Unlock()
		if penalty > 0 {
			return penalty, func() {}
		}
		if wait, leave = l.Enter(key); wait == 0 || time.Now().After(end) {
			return wait, leave
		}
		select {
		case <-ctx.Done():
			return wait, leave
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// settle forgets the failures old enough.
func (l *Limiter) settle(a *attempt) {
	if n := int(l.now().Sub(a.settled) / l.max); n > 0 {
		a.failures = max(0, a.failures-n)
		a.settled = a.settled.Add(time.Duration(n) * l.max)
	}
}

// Fail records a wrong password.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fail(key)
}

// FailAs is Fail for the attempt of a user, whose own good login (SucceedAs) takes it back.
func (l *Limiter) FailAs(key, user string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fail(key).charge(user)
}

func (a *attempt) charge(user string) {
	user = strings.ToLower(user)
	if a.users == nil {
		a.users = map[string]int{}
	}
	if _, ok := a.users[user]; ok || len(a.users) < maxUsers {
		a.users[user]++
	}
}

func (l *Limiter) fail(key string) *attempt {
	if len(l.attempts) >= maxKeys && l.attempts[key] == nil {
		l.makeRoom()
	}
	a := l.attempts[key]
	if a == nil {
		a = &attempt{settled: l.now()}
		l.attempts[key] = a
	}
	l.settle(a)
	a.failures++
	if over := a.failures - l.free; over > 0 {
		wait := l.base << min(over-1, 20)
		if wait > l.max || wait <= 0 {
			wait = l.max
		}
		a.until = l.now().Add(wait)
		a.settled = a.until
	}
	return a
}

// makeRoom forgets the keys that are not waiting; only when every one is, it starts over.
func (l *Limiter) makeRoom() {
	now := l.now()
	for k, a := range l.attempts {
		if !a.until.After(now) {
			delete(l.attempts, k)
		}
	}
	if len(l.attempts) >= maxKeys {
		l.attempts = map[string]*attempt{}
	}
}

// FailGuess records wrong credentials, charging them only the first time: a client that keeps sending the same
// stale password (another tab or device after a password change, retrying on every refresh) learns nothing new
// with each repeat and must not lock everyone behind the same address out. A new guess is charged as Fail does.
func (l *Limiter) FailGuess(key, user, password string) { l.FailAt(key, user, password, 0) }

// FailAt is FailGuess for an account whose password has a version (its epoch): the same words are a new guess once
// the password changed.
func (l *Limiter) FailAt(key, user, password string, epoch int) {
	fp := fingerprint(user, password, epoch)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.known(key, fp) {
		return
	}
	a := l.fail(key)
	a.charge(user)
	if len(a.guesses) >= guessMemory {
		a.guesses = a.guesses[1:]
	}
	a.guesses = append(a.guesses, fp)
}

// KnownBad reports whether the key already sent these very credentials and they were wrong for this version of the
// password: the answer is the same, so there is no need to spend another slow check on them.
func (l *Limiter) KnownBad(key, user, password string, epoch int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.known(key, fingerprint(user, password, epoch))
}

func (l *Limiter) known(key, fp string) bool {
	if a := l.attempts[key]; a != nil {
		for _, g := range a.guesses {
			if g == fp {
				return true
			}
		}
	}
	return false
}

func fingerprint(user, password string, epoch int) string {
	sum := sha256.Sum256([]byte(user + "\x00" + password + "\x00" + strconv.Itoa(epoch)))
	return encode(sum[:12])
}

// SucceedAs takes back the failures of user, and only those: whoever has an account of their own could otherwise wipe
// their tries at somebody else's password by signing in with it now and then.
func (l *Limiter) SucceedAs(key, user string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.attempts[key]
	if a == nil {
		return
	}
	user = strings.ToLower(user)
	a.failures -= a.users[user]
	delete(a.users, user)
	if a.failures <= 0 {
		delete(l.attempts, key)
	}
}

// Succeed forgets the key's failures, for a key that belongs to one account or device.
func (l *Limiter) Succeed(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}
