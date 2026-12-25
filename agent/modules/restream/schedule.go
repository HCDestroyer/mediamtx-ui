package restream

import (
	"slices"
	"time"
)

// span is one time a slot covers.
type span struct{ from, to time.Time }

// on is the slot's span that begins on the day of d, if it has one.
func (s Slot) on(d time.Time) (span, bool) {
	if s.Date != "" {
		if d.Format(time.DateOnly) != s.Date {
			return span{}, false
		}
	} else if !slices.Contains(s.Days, int(d.Weekday())) {
		return span{}, false
	}
	at := func(clock string, plus int) time.Time {
		t, _ := time.Parse("15:04", clock)
		return time.Date(d.Year(), d.Month(), d.Day()+plus, t.Hour(), t.Minute(), 0, 0, d.Location())
	}
	next := 0
	if s.To <= s.From {
		next = 1 // it goes past midnight
	}
	return span{at(s.From, 0), at(s.To, next)}, true
}

// slotNow is the end of the schedule in progress at now; ok is false outside the schedule. Of several that overlap,
// or follow each other without a gap, it is the last end.
func slotNow(slots []Slot, now time.Time) (end time.Time, ok bool) {
	at := now
	for range 2 * len(slots) { // each turn goes on from the end of the one before
		grew := false
		for _, s := range slots {
			for _, back := range []int{0, -1} { // one that began yesterday may still be on
				if sp, has := s.on(at.AddDate(0, 0, back)); has && !at.Before(sp.from) && at.Before(sp.to) && sp.to.After(end) {
					end, ok, grew = sp.to, true, true
				}
			}
		}
		if !grew {
			break
		}
		at = end
	}
	return end, ok
}

// nextSlot is when the schedule starts again after now, within two weeks (or on a later date of its own).
func nextSlot(slots []Slot, now time.Time) (time.Time, bool) {
	var best time.Time
	take := func(sp span) {
		if sp.from.After(now) && (best.IsZero() || sp.from.Before(best)) {
			best = sp.from
		}
	}
	for _, s := range slots {
		if s.Date != "" {
			if d, err := time.ParseInLocation(time.DateOnly, s.Date, now.Location()); err == nil {
				if sp, ok := s.on(d); ok {
					take(sp)
				}
			}
			continue
		}
		for day := range 8 {
			if sp, ok := s.on(now.AddDate(0, 0, day)); ok {
				take(sp)
			}
		}
	}
	return best, !best.IsZero()
}

// wanted says whether a broadcast should be going out now: the operator started it, or its schedule says so and they
// did not stop this turn of it.
func (b Broadcast) wanted(now time.Time) bool {
	if b.Live {
		return true
	}
	if _, in := slotNow(b.Schedule, now); !in {
		return false
	}
	return b.SkipUntil == nil || !now.Before(*b.SkipUntil)
}
