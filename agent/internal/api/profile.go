package api

import (
	"bytes"
	"fmt"
	"net/http"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/pprof/profile"
)

var profiling sync.Mutex

// cpuProfile samples the agent for a few seconds and answers a plain-text list of the functions that used the most
// CPU, so a high load can be diagnosed from a terminal (curl) without Go tools. Admin only; one at a time.
func (s *Server) cpuProfile(w http.ResponseWriter, r *http.Request) {
	secs, _ := strconv.Atoi(r.URL.Query().Get("seconds"))
	if secs < 1 || secs > 30 {
		secs = 10
	}
	if !profiling.TryLock() {
		writeError(w, http.StatusConflict, "another profile is running")
		return
	}
	defer profiling.Unlock()
	var buf bytes.Buffer
	if err := pprof.StartCPUProfile(&buf); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	select {
	case <-time.After(time.Duration(secs) * time.Second):
	case <-r.Context().Done():
	}
	pprof.StopCPUProfile()
	p, err := profile.ParseData(buf.Bytes())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, profileTop(p, 30))
}

// profileTop lists the functions with the most CPU time in themselves ("flat") and including their callees ("cum").
func profileTop(p *profile.Profile, n int) string {
	idx := len(p.SampleType) - 1
	for i, st := range p.SampleType {
		if st.Type == "cpu" {
			idx = i
		}
	}
	flat, cum := map[string]int64{}, map[string]int64{}
	var total int64
	for _, smp := range p.Sample {
		v := smp.Value[idx]
		total += v
		seen := map[string]bool{}
		for i, loc := range smp.Location {
			for _, ln := range loc.Line {
				name := ln.Function.Name
				if i == 0 {
					flat[name] += v
				}
				if !seen[name] {
					seen[name] = true
					cum[name] += v
				}
				break
			}
		}
	}
	unit := "ns"
	var out strings.Builder
	secs := float64(total) / 1e9
	fmt.Fprintf(&out, "CPU sampled: %.1f s of CPU in %.1f s (%.0f%% of one core)\n\n", secs, float64(p.DurationNanos)/1e9, 100*float64(total)/float64(max64(p.DurationNanos, 1)))
	write := func(title string, m map[string]int64) {
		type kv struct {
			k string
			v int64
		}
		var l []kv
		for k, v := range m {
			l = append(l, kv{k, v})
		}
		sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v })
		fmt.Fprintf(&out, "%s\n", title)
		for i := 0; i < len(l) && i < n; i++ {
			fmt.Fprintf(&out, "%6.1f%%  %s\n", 100*float64(l[i].v)/float64(max64(total, 1)), l[i].k)
		}
		out.WriteString("\n")
	}
	_ = unit
	write("== flat (time spent in the function itself)", flat)
	write("== cumulative (including what it calls)", cum)
	return out.String()
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
