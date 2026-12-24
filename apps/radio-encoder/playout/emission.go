package playout

import (
	"bytes"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// The broadcast log: every track, cart and microphone turn with the time it went on the air, one file a day
// (registro/2026-12-23.csv next to the settings), as proof that an advert went out. The files are CSV with «;»
// and a BOM, which a spreadsheet opens as it is.

var dayRe = regexp.MustCompile(`^\d{4}-\d\d-\d\d$`)

// recordLocked adds a line to the log shown on the page and to the day's file.
func (p *Player) recordLocked(e Played) {
	p.log = append(p.log, e)
	if len(p.log) > history {
		p.log = p.log[len(p.log)-history:]
	}
	select {
	case p.logCh <- e:
	default: // the disk is stuck: the page still has it
	}
	p.changed()
}

// logWriter appends the log's lines to their day's file.
func (p *Player) logWriter() {
	defer p.wg.Done()
	for {
		select {
		case <-p.ctx.Done():
			for {
				select {
				case e := <-p.logCh:
					p.writeLine(e)
				default:
					return
				}
			}
		case e := <-p.logCh:
			p.writeLine(e)
		}
	}
}

func (p *Player) logDir() string { return filepath.Join(filepath.Dir(p.statePath), "registro") }

func (p *Player) writeLine(e Played) {
	dir := p.logDir()
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	path := filepath.Join(dir, e.At.Format("2006-01-02")+".csv")
	var b bytes.Buffer
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		b.WriteString("\ufeff")
		w := csv.NewWriter(&b)
		w.Comma = ';'
		_ = w.Write([]string{"Hora", "Tipo", "Nombre", "Archivo"})
		w.Flush()
	}
	w := csv.NewWriter(&b)
	w.Comma = ';'
	kind := map[string]string{"": "Tema", KindCart: "Cartucho", KindMic: "Micrófono"}[e.Kind]
	_ = w.Write([]string{e.At.Format("2006-01-02 15:04:05"), kind, e.Name, e.Path})
	w.Flush()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(b.Bytes())
	_ = f.Close()
}

// LogDays are the days that have a log file, newest first.
func (p *Player) LogDays() []string {
	entries, _ := os.ReadDir(p.logDir())
	days := []string{}
	for _, e := range entries {
		if d, ok := strings.CutSuffix(e.Name(), ".csv"); ok && dayRe.MatchString(d) {
			days = append(days, d)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(days)))
	return days
}

// LogFile is the log of a day (YYYY-MM-DD), as written.
func (p *Player) LogFile(day string) ([]byte, error) {
	if !dayRe.MatchString(day) {
		return nil, errors.New("the day is YYYY-MM-DD")
	}
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(p.logDir(), day+".csv"))
}
