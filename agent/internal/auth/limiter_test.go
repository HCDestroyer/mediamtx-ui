package auth

import (
	"strconv"
	"testing"
	"time"
)

func TestNetKeyTakesAnIPv6NetworkAsOne(t *testing.T) {
	for in, want := range map[string]string{
		"10.0.0.1": "10.0.0.1", "::ffff:10.0.0.1": "10.0.0.1", "2001:db8:1:2:3::9": "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::1": "2001:db8:1:2::/64", "fe80::1%eth0": "fe80::/64", "pipe": "pipe",
	} {
		if got := NetKey(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestAttemptsInFlightCount(t *testing.T) {
	l := NewLimiter(3, 10*time.Second, time.Minute)
	var leaves []func()
	for i := 0; i < 4; i++ {
		wait, leave := l.Enter("ip")
		if wait != 0 {
			t.Fatalf("attempt %d refused", i)
		}
		leaves = append(leaves, leave)
	}
	if wait, _ := l.Enter("ip"); wait == 0 {
		t.Fatal("the fifth at once must wait")
	}
	if wait, leave := l.Enter("other"); wait != 0 {
		t.Fatal("limits are per key")
	} else {
		leave()
	}
	for _, f := range leaves {
		f()
		f() // calling it twice must not free somebody else's place
	}
	if wait, _ := l.Enter("ip"); wait != 0 || l.running["ip"] != 1 || len(l.running) != 1 {
		t.Fatalf("places were not given back: %v", l.running)
	}
}

func TestAKnownWrongPasswordIsWrongOnlyUntilThePasswordChanges(t *testing.T) {
	l := NewLimiter(3, 10*time.Second, time.Minute)
	l.FailAt("ip", "admin", "nope", 4)
	if !l.KnownBad("ip", "admin", "nope", 4) || l.KnownBad("ip", "admin", "nope", 5) || l.KnownBad("ip2", "admin", "nope", 4) {
		t.Fatal("wrong memory")
	}
}

func TestAScanDoesNotFreeWhoIsWaiting(t *testing.T) {
	l := NewLimiter(0, time.Hour, time.Hour)
	l.Fail("guesser")
	l.free = 5
	for i := 0; i < 2*maxKeys; i++ {
		l.Fail(strconv.Itoa(i))
	}
	if l.Wait("guesser") == 0 {
		t.Fatal("filling the table freed an address that was waiting")
	}
	if len(l.attempts) > maxKeys {
		t.Fatalf("%d keys", len(l.attempts))
	}
}
