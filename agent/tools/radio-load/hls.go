package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// hlsStats is what the HLS players saw.
type hlsStats struct {
	mu       sync.Mutex
	players  int // that got their first segment
	segments int
	missed   int // segments that left the playlist before the player got to them
	failures map[string]int
	times    []time.Duration // of each segment, from asking to its last byte
}

func (h *hlsStats) fail(why string) {
	h.mu.Lock()
	h.failures[why]++
	h.mu.Unlock()
}

func (h *hlsStats) report() (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	slices.Sort(h.times)
	s := fmt.Sprintf("HLS: players %d, segments %d, missed %d, failures %v", h.players, h.segments, h.missed, h.failures)
	if k := len(h.times); k > 0 {
		s += fmt.Sprintf("; a segment took p50 %v  p99 %v", h.times[k/2].Round(100*time.Microsecond), h.times[k*99/100].Round(100*time.Microsecond))
	}
	return s, len(h.failures) == 0 && h.missed == 0
}

// watch is one phone: the master playlist, then the live one every few seconds and each new segment. On the loopback
// every 200 players come from another address, since the server limits how many one address may have.
func watch(ctx context.Context, station *url.URL, i int, h *hlsStats) {
	d := net.Dialer{Timeout: 10 * time.Second}
	if ip := net.ParseIP(station.Hostname()); ip != nil && ip.IsLoopback() {
		d.LocalAddr = &net.TCPAddr{IP: net.IPv4(127, 0, 1, byte(1+i/200))}
	}
	c := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DialContext: d.DialContext, DisableKeepAlives: true}}
	get := func(u *url.URL) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		res, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("answer: %d", res.StatusCode)
		}
		return io.ReadAll(res.Body)
	}
	uris := func(list []byte) (out []string) {
		for _, line := range strings.Split(string(list), "\n") {
			if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
				out = append(out, line)
			}
		}
		return out
	}
	master := *station
	master.Path += ".m3u8"
	b, err := get(&master)
	for try := 0; try < 6 && err != nil && strings.HasSuffix(err.Error(), "503"); try++ { // a station that just went on the air
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
		b, err = get(&master)
	}
	if err != nil || len(uris(b)) == 0 {
		if ctx.Err() == nil {
			h.fail("master " + short(err))
		}
		return
	}
	media, err := master.Parse(uris(b)[0])
	if err != nil {
		h.fail("master " + short(err))
		return
	}
	last := ""
	for ctx.Err() == nil {
		b, err := get(media)
		if err != nil {
			if ctx.Err() == nil {
				h.fail("playlist " + short(err))
			}
		} else {
			list := uris(b)
			at := slices.Index(list, last) + 1
			if last == "" {
				at = max(0, len(list)-3) // a player starts three segments from the end
			} else if at == 0 && len(list) > 0 {
				h.mu.Lock()
				h.missed++
				h.mu.Unlock()
			}
			for _, s := range list[at:] {
				u, err := media.Parse(s)
				if err != nil {
					break
				}
				t0 := time.Now()
				if _, err = get(u); err != nil {
					if ctx.Err() == nil {
						h.fail("segment " + short(err))
					}
					break
				}
				h.mu.Lock()
				if last == "" {
					h.players++
				}
				h.segments++
				h.times = append(h.times, time.Since(t0))
				h.mu.Unlock()
				last = s
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}
