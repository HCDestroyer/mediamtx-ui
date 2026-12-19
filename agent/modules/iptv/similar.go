package iptv

import (
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Matching old channel names to services when they are not the same after normName: "MX: Canal Once" and
// "Canal Once HD", "ESPN Deportes" and "ESPN Deporte". The names are compared by their letter pairs (Dice), also
// without a short leading or trailing tag (a country, "TV"), and never across different numbers, so "Canal 5" is
// not "Canal 7" and "ESPN" is not "ESPN 2". A name that looks as much like two services as like one is left for the
// operator.

const (
	similarMin    = 0.75 // how alike two names must be
	similarMargin = 0.08 // how much better the best service must be than the next one
)

// nameWords folds a name like normName but keeps the words apart.
func nameWords(s string) []string {
	s = norm.NFD.String(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	var words []string
	for _, f := range strings.Fields(b.String()) {
		switch f {
		case "hd", "fhd", "sd", "uhd", "4k", "hevc", "h264", "h265", "hq", "lq", "backup", "bk", "logo", "png", "jpg", "jpeg", "svg", "webp", "gif":
			continue
		}
		words = append(words, f)
	}
	return words
}

// digitsOf is the numbers in a name, in order: two names with different numbers are different channels.
func digitsOf(words []string) string {
	var b strings.Builder
	for _, w := range words {
		for _, r := range w {
			if unicode.IsDigit(r) {
				b.WriteRune(r)
			} else if b.Len() > 0 && !strings.HasSuffix(b.String(), " ") {
				b.WriteByte(' ')
			}
		}
		b.WriteByte(' ')
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func shortTag(w string) bool {
	if len(w) > 3 {
		return false
	}
	for _, r := range w {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// nameForms is a name and the same name without a short leading or trailing tag ("mx canal once", "canal once").
func nameForms(words []string) []string {
	forms := []string{strings.Join(words, "")}
	if len(words) > 1 && shortTag(words[0]) {
		forms = append(forms, strings.Join(words[1:], ""))
	}
	if len(words) > 1 && shortTag(words[len(words)-1]) {
		forms = append(forms, strings.Join(words[:len(words)-1], ""))
	}
	if len(words) > 2 && shortTag(words[0]) && shortTag(words[len(words)-1]) {
		forms = append(forms, strings.Join(words[1:len(words)-1], ""))
	}
	return forms
}

func bigrams(s string) map[string]int {
	r := []rune(s)
	out := map[string]int{}
	for i := 0; i+1 < len(r); i++ {
		out[string(r[i:i+2])]++
	}
	return out
}

func dice(a, b string) float64 {
	if a == b {
		return 1
	}
	if len([]rune(a)) < 3 || len([]rune(b)) < 3 {
		return 0
	}
	x, y := bigrams(a), bigrams(b)
	shared, total := 0, 0
	for k, n := range x {
		total += n
		if m := y[k]; m > 0 {
			shared += min(n, m)
		}
	}
	for _, n := range y {
		total += n
	}
	return 2 * float64(shared) / float64(total)
}

type similarName struct {
	forms  []string
	digits string
}

func newSimilarName(s string) similarName {
	w := nameWords(s)
	return similarName{forms: nameForms(w), digits: digitsOf(w)}
}

// likeness is how alike two names are, from 0 to 1.
func likeness(a, b similarName) float64 {
	if a.digits != b.digits {
		return 0
	}
	best := 0.0
	for _, x := range a.forms {
		for _, y := range b.forms {
			if x == "" || y == "" {
				continue
			}
			if d := dice(x, y); d > best {
				best = d
			}
		}
	}
	return best
}

// contains tells whether a service's name holds the whole of a stream's name ("discoverykids" holds "discovery").
func contains(service, stream similarName) bool {
	if service.digits != stream.digits {
		return false
	}
	s := stream.forms[0]
	if len([]rune(s)) < 4 {
		return false
	}
	for _, v := range service.forms {
		if strings.Contains(v, s) {
			return true
		}
	}
	return false
}

type similarPick struct {
	stream  int
	service string
	score   float64
}

// matchSimilar pairs streams with free services by likeness: each stream gets its clearly best service, and each
// service goes to the stream most like it.
func matchSimilar(streams []string, services map[string]string) []similarPick {
	names := make(map[string]similarName, len(services))
	for id, name := range services {
		names[id] = newSimilarName(name)
	}
	var picks []similarPick
	for i, s := range streams {
		sn := newSimilarName(s)
		best, second, bestID, holders := 0.0, 0.0, "", 0
		for id, n := range names {
			if contains(n, sn) {
				holders++
			}
			l := likeness(sn, n)
			switch {
			case l > best:
				best, second, bestID = l, best, id
			case l > second:
				second = l
			}
		}
		// "Discovery" with "Discovery Kids" and "Discovery Channel" is either: leave it to the operator.
		if best >= similarMin && best-second >= similarMargin && (holders < 2 || best == 1) {
			picks = append(picks, similarPick{stream: i, service: bestID, score: best})
		}
	}
	sort.SliceStable(picks, func(a, b int) bool { return picks[a].score > picks[b].score })
	taken := map[string]bool{}
	out := picks[:0]
	for _, p := range picks {
		if taken[p.service] {
			continue
		}
		taken[p.service] = true
		out = append(out, p)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].stream < out[b].stream })
	return out
}
