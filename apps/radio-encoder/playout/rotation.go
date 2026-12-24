package playout

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Rotation clocks: the order of categories the auto mode follows (a hit, a ballad, a station ID…), by hours of the
// day. The clock for an hour is the one that lists it, or else the one with no hours; without any, the auto mode
// takes the whole library. A category with no tracks is skipped. Kept in clocks.json next to the settings.

// Clock is one rotation clock.
type Clock struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Hours []int    `json:"hours,omitempty"` // 0 to 23; none is the hours no other clock takes
	Slots []string `json:"slots"`           // categories, in order, repeated
}

// ClocksView is the clocks as the page shows them, with the clock for now.
type ClocksView struct {
	Clocks []Clock `json:"clocks"`
	Now    string  `json:"now,omitempty"` // the id of the clock for this hour
}

const maxSlots = 60

func (p *Player) clocksPath() string { return filepath.Join(filepath.Dir(p.statePath), "clocks.json") }

func (p *Player) loadClocks() {
	if raw, err := os.ReadFile(p.clocksPath()); err == nil {
		_ = json.Unmarshal(raw, &p.clocks)
	}
}

// Clocks lists the clocks.
func (p *Player) Clocks() ClocksView {
	p.mu.Lock()
	defer p.mu.Unlock()
	v := ClocksView{Clocks: append([]Clock{}, p.clocks...)}
	if c := clockFor(p.clocks, time.Now().Hour()); c != nil {
		v.Now = c.ID
	}
	return v
}

// SetClocks checks and saves the clocks; one whose categories changed starts again from its first.
func (p *Player) SetClocks(clocks []Clock) error {
	taken := map[int]string{}
	for i := range clocks {
		c := &clocks[i]
		c.Name = strings.TrimSpace(c.Name)
		if c.Name == "" {
			return errors.New("every clock needs a name")
		}
		var slots []string
		for _, s := range c.Slots {
			if s = strings.TrimSpace(s); s != "" {
				slots = append(slots, s)
			}
		}
		if len(slots) == 0 || len(slots) > maxSlots {
			return errors.New("a clock has from 1 to 60 categories")
		}
		c.Slots = slots
		slices.Sort(c.Hours)
		c.Hours = slices.Compact(c.Hours)
		for _, h := range c.Hours {
			if h < 0 || h > 23 {
				return errors.New("the hours go from 0 to 23")
			}
			if other, ok := taken[h]; ok {
				return errors.New("the hour " + twoDigits(h) + " is in two clocks: " + other + " and " + c.Name)
			}
			taken[h] = c.Name
		}
		if c.ID == "" {
			b := make([]byte, 6)
			_, _ = rand.Read(b)
			c.ID = "c" + hex.EncodeToString(b)
		}
	}
	raw, err := json.MarshalIndent(clocks, "", "  ")
	if err != nil {
		return err
	}
	tmp := p.clocksPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.clocksPath()); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	slot := map[string]int{}
	for _, old := range p.clocks {
		for _, c := range clocks {
			if c.ID == old.ID && slices.Equal(c.Slots, old.Slots) {
				slot[c.ID] = p.slot[c.ID]
			}
		}
	}
	p.clocks, p.slot = clocks, slot
	return nil
}

func twoDigits(h int) string { return string(rune('0'+h/10)) + string(rune('0'+h%10)) }

// clockFor is the clock for an hour of the day.
func clockFor(clocks []Clock, hour int) *Clock {
	var any *Clock
	for i := range clocks {
		if slices.Contains(clocks[i].Hours, hour) {
			return &clocks[i]
		}
		if len(clocks[i].Hours) == 0 && any == nil {
			any = &clocks[i]
		}
	}
	return any
}

// rotationLocked is the tracks the next pick comes from, for a track that will play at about `at`: the next
// category of the clock for that hour with any track, or the whole library.
func (p *Player) rotationLocked(all []Track, at time.Time) []Track {
	c := clockFor(p.clocks, at.Hour())
	if c == nil {
		return all
	}
	for range c.Slots {
		cat := c.Slots[p.slot[c.ID]%len(c.Slots)]
		p.slot[c.ID]++
		var pool []Track
		for _, t := range all {
			if strings.EqualFold(t.Category, cat) {
				pool = append(pool, t)
			}
		}
		if len(pool) > 0 {
			return pool
		}
	}
	return all
}

// queuedSecondsLocked is about how long until the end of the queue: what is left of the song on the air, the
// next one and the queue.
func (p *Player) queuedSecondsLocked() float64 {
	t := 0.0
	if p.cur != nil {
		_, out, _ := p.cur.t.points()
		t += math.Max(0, math.Min(out, 3600)-p.cur.pos)
	}
	if p.next != nil && !p.next.sounding {
		t += p.nextIt.Track.Duration
	}
	for _, it := range p.queue {
		t += it.Track.Duration
	}
	return t
}
