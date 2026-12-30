package restream

import (
	"testing"
	"time"
)

// A program that begins takes little to replace the waiting screen; one that comes back from a cut has to show it stays.
func TestWhenTheProgramReplacesTheWaitingScreen(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name  string
		shown bool
		on    time.Duration // how long its signal has been there
		want  string
	}{
		{"just begun", false, firstAfter / 2, fromClip},
		{"begun a while ago", false, firstAfter + time.Second, fromMain},
		{"just back", true, firstAfter + time.Second, fromClip},
		{"back a while ago", true, backAfter + time.Second, fromMain},
	} {
		s := &sources{began: now.Add(-time.Minute), shown: c.shown, clip: &tap{}, main: &tap{last: now, since: now.Add(-c.on)}, bad: map[string]time.Time{}}
		if got := s.choose(fromClip); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	s := &sources{began: now.Add(-time.Minute), clip: &tap{}, main: &tap{last: now.Add(-tapGap - time.Second), since: now.Add(-time.Hour)}, bad: map[string]time.Time{}}
	if got := s.choose(fromClip); got != fromClip {
		t.Errorf("without a signal: %q", got)
	}
}
