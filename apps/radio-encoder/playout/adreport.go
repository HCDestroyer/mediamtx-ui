package playout

import (
	"bytes"
	"encoding/csv"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"
)

// AdPlay is a spot that went out, from the broadcast log.
type AdPlay struct {
	At         string  `json:"at"` // YYYY-MM-DD HH:MM:SS, the booth's time
	Advertiser string  `json:"advertiser"`
	Name       string  `json:"name"`
	Break      string  `json:"break,omitempty"`
	Secs       float64 `json:"secs"`
	// Result is "" when it went out whole, or ResultCut or ResultOff.
	Result string `json:"result,omitempty"`
}

// AdTotal is how often a spot went out whole.
type AdTotal struct {
	Advertiser string `json:"advertiser"`
	Name       string `json:"name"`
	Plays      int    `json:"plays"`
	Failed     int    `json:"failed"` // cut, or with nothing on the air: not to be charged
}

// AdReport is what went out between two days.
type AdReport struct {
	From        string    `json:"from"`
	To          string    `json:"to"`
	Advertisers []string  `json:"advertisers"` // all the ones in those days
	Totals      []AdTotal `json:"totals"`
	Plays       []AdPlay  `json:"plays"`
}

const reportDays = 400

// Report reads the spots that went out from day from to day to (both in it), of an advertiser or of all with "".
func (p *Player) Report(from, to, advertiser string) (AdReport, error) {
	first, err1 := time.Parse(time.DateOnly, from)
	last, err2 := time.Parse(time.DateOnly, to)
	if err1 != nil || err2 != nil {
		return AdReport{}, errors.New("the dates are YYYY-MM-DD")
	}
	if last.Before(first) || last.Sub(first) > reportDays*24*time.Hour {
		return AdReport{}, errors.New("the report goes from a day to a later one, a year at most")
	}
	r := AdReport{From: from, To: to, Advertisers: []string{}, Totals: []AdTotal{}, Plays: []AdPlay{}}
	names, totals := map[string]bool{}, map[[2]string]*AdTotal{}
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		raw, err := p.LogFile(d.Format(time.DateOnly))
		if err != nil {
			continue // nothing on the air that day
		}
		for _, a := range adsOfLog(raw) {
			names[a.Advertiser] = true
			if advertiser != "" && a.Advertiser != advertiser {
				continue
			}
			r.Plays = append(r.Plays, a)
			k := [2]string{a.Advertiser, a.Name}
			if totals[k] == nil {
				totals[k] = &AdTotal{Advertiser: a.Advertiser, Name: a.Name}
			}
			if a.Result != "" {
				totals[k].Failed++
			} else {
				totals[k].Plays++
			}
		}
	}
	for n := range names {
		r.Advertisers = append(r.Advertisers, n)
	}
	sort.Strings(r.Advertisers)
	for _, t := range totals {
		r.Totals = append(r.Totals, *t)
	}
	sort.Slice(r.Totals, func(i, j int) bool {
		a, b := r.Totals[i], r.Totals[j]
		return a.Advertiser < b.Advertiser || a.Advertiser == b.Advertiser && a.Name < b.Name
	})
	sort.SliceStable(r.Plays, func(i, j int) bool { return r.Plays[i].At < r.Plays[j].At })
	return r, nil
}

// adsOfLog are the spots in a day's log file; lines of other kinds, and of older versions, are passed over.
func adsOfLog(raw []byte) []AdPlay {
	cr := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\ufeff"))))
	cr.Comma, cr.FieldsPerRecord, cr.LazyQuotes = ';', -1, true
	var out []AdPlay
	for {
		f, err := cr.Read()
		if err != nil {
			var bad *csv.ParseError
			if errors.As(err, &bad) {
				continue
			}
			return out
		}
		if len(f) < 8 || f[1] != kindNames[KindAd] {
			continue
		}
		result := ResultCut
		for k, v := range resultNames {
			if v == f[7] {
				result = k
			}
		}
		secs, _ := strconv.ParseFloat(strings.ReplaceAll(f[6], ",", "."), 64)
		out = append(out, AdPlay{At: f[0], Name: f[2], Advertiser: f[4], Break: f[5], Secs: secs, Result: result})
	}
}

// CSV is the report as a file for the advertiser: each play, for a spreadsheet.
func (r AdReport) CSV() []byte {
	var b bytes.Buffer
	b.WriteString("\ufeff")
	w := csv.NewWriter(&b)
	w.Comma = ';'
	_ = w.Write([]string{"Fecha", "Hora", "Anunciante", "Cuña", "Tanda", "Segundos", "Estado"})
	for _, a := range r.Plays {
		day, hour, _ := strings.Cut(a.At, " ")
		_ = w.Write([]string{day, hour, a.Advertiser, a.Name, a.Break, secsText(a.Secs), resultNames[a.Result]})
	}
	w.Flush()
	return b.Bytes()
}
