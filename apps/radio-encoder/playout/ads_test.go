package playout

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// adPlayer is a player with a long track on the air and two advertisers' spots, 1.5 s each.
func adPlayer(t *testing.T) (p *Player, read func(time.Duration), spots []string) {
	t.Helper()
	ff := ffmpegOr(t)
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "music"), 0o755)
	for i, n := range []string{"café", "taller", "farmacia"} {
		spots = append(spots, filepath.Join(dir, n+".wav"))
		tone(t, ff, filepath.Join(dir, n+".mp3"), float64(500+100*i), 1.5, 0, 0, 0.3, "", n)
		spots[i] = filepath.Join(dir, n+".mp3")
	}
	p, src := newPlaying(t, ff, dir)
	return p, func(d time.Duration) { readFor(t, src, d, nil) }, spots
}

func queueAds(p *Player) string {
	var out []string
	for _, it := range p.Status().Queue {
		name := "-"
		if it.Ad != nil {
			name = it.Ad.Name
		}
		out = append(out, name)
	}
	return strings.Join(out, " ")
}

func TestAdsAreChecked(t *testing.T) {
	p, _, files := adPlayer(t)
	ok := Spot{Advertiser: "Café Uno", Path: files[0]}
	bad := []Ads{
		{Spots: []Spot{{Path: files[0]}}},
		{Spots: []Spot{{Advertiser: "Café Uno"}}},
		{Spots: []Spot{{Advertiser: "Café Uno", Path: files[0] + ".no"}}},
		{Spots: []Spot{{Advertiser: "Café Uno", Path: files[0], From: "24/12/2026"}}},
		{Spots: []Spot{{Advertiser: "Café Uno", Path: files[0], From: "2026-12-24", To: "2026-12-23"}}},
		{Breaks: []Break{{Times: []string{"9:00"}}}},
		{Breaks: []Break{{Days: []int{8}}}},
		{Breaks: []Break{{Max: -1}}},
		{Breaks: []Break{{Open: files[0] + ".no"}}},
	}
	for i, a := range bad {
		if p.SetAds(a) == nil {
			t.Fatalf("taken: %d %+v", i, a)
		}
	}
	if err := p.SetAds(Ads{Spots: []Spot{ok}, Breaks: []Break{{Name: "Tanda", Times: []string{"10:00", "09:00", "10:00"}, Spots: []string{"gone"}}}}); err != nil {
		t.Fatal(err)
	}
	v := p.AdsView()
	if len(v.Spots) != 1 || v.Spots[0].Name != "café" || v.Spots[0].ID == "" || len(v.Running) != 1 || v.Next == nil ||
		!slices.Equal(v.Breaks[0].Times, []string{"09:00", "10:00"}) || len(v.Breaks[0].Spots) != 0 {
		t.Fatalf("view %+v", v)
	}
	// A disk that is away does not stop the page from saving the rest.
	_ = os.Rename(files[0], files[0]+".away")
	if err := p.SetAds(v.Ads); err != nil {
		t.Fatalf("a spot already there: %v", err)
	}
	_ = os.Rename(files[0]+".away", files[0])
}

func TestBreaksTakeTurnsAndKeepTheirDates(t *testing.T) {
	p, read, files := adPlayer(t)
	read(200 * time.Millisecond)
	day := time.Date(2026, 12, 23, 10, 0, 1, 0, time.Local)
	ads := Ads{
		Spots: []Spot{
			{ID: "a", Advertiser: "Café Uno", Name: "A", Path: files[0]},
			{ID: "b", Advertiser: "Taller Dos", Name: "B", Path: files[1], To: "2026-12-23"},
			{ID: "c", Advertiser: "Farmacia Tres", Name: "C", Path: files[2], From: "2026-12-24"},
		},
		Breaks: []Break{
			{ID: "all", Name: "Completa", Times: []string{"10:00"}, Spots: []string{"a", "b", "c"}, Open: files[2], Close: files[2]},
			{ID: "turns", Name: "Por turnos", Spots: []string{"a", "b", "c"}, Max: 1},
			{ID: "late", Name: "Vacía", Spots: []string{"c"}},
		},
	}
	if err := p.SetAds(ads); err != nil {
		t.Fatal(err)
	}
	// An event of the same minute goes first, whole, and the break after it.
	if err := p.SetEvents([]Event{{Name: "Hora", Time: "10:00", Action: ActPlay, Path: files[2]}}); err != nil {
		t.Fatal(err)
	}
	p.tickEvents(day)
	p.tickEvents(day.Add(10 * time.Second))
	if q := queueAds(p); q != "- - A B -" {
		t.Fatalf("10:00 on the 23rd: %s", q)
	}
	if it := p.Status().Queue[2]; it.Event != "Completa" || it.Ad.Advertiser != "Café Uno" || it.Ad.Break != "Completa" || !it.Quiet {
		t.Fatalf("a spot in the queue: %+v", it)
	}
	got := ""
	for range 4 { // the next day B is over and C begins
		p.ClearQueue()
		if err := p.playBreak("turns", day.AddDate(0, 0, 1)); err != nil {
			t.Fatal(err)
		}
		got += queueAds(p)
	}
	if got != "ACAC" {
		t.Fatalf("turns %s", got)
	}
	if err := p.playBreak("late", day); err != ErrNoSpots {
		t.Fatalf("no spots today: %v", err)
	}
	if err := p.PlayBreak("nada"); err == nil {
		t.Fatal("a break that is not there")
	}
}

func TestSpotsAreProvedInTheReport(t *testing.T) {
	p, read, files := adPlayer(t)
	live := true
	p.SetLive(func() bool { return live })
	p.checkLive()
	if err := p.SetAds(Ads{
		Spots:  []Spot{{ID: "a", Advertiser: "Café Uno", Name: "Oferta; hoy", Path: files[0]}, {ID: "b", Advertiser: "Taller Dos", Name: "Frenos", Path: files[1]}},
		Breaks: []Break{{ID: "one", Name: "Tanda A", Spots: []string{"a"}, Cut: true}, {ID: "two", Name: "Tanda B", Spots: []string{"b"}, Cut: true}},
	}); err != nil {
		t.Fatal(err)
	}
	// play puts a break on the air and waits until its spot sounds.
	play := func(id string) {
		t.Helper()
		if _, err := p.Add(filepath.Join(filepath.Dir(files[0]), "music", "largo.mp3"), -1); err != nil {
			t.Fatal(err)
		}
		if err := p.playBreak(id, time.Now()); err != nil {
			t.Fatal(err)
		}
		for range 60 {
			read(50 * time.Millisecond)
			if n := p.Status().Now; n != nil && n.Ad != nil {
				return
			}
		}
		t.Fatalf("the spot of %s never sounded: %+v", id, p.Status())
	}
	read(200 * time.Millisecond)
	play("one")
	read(1800 * time.Millisecond) // whole
	play("two")
	p.mu.Lock()
	p.cur.fadeOut(0.05) // skipped at once
	p.mu.Unlock()
	read(300 * time.Millisecond)
	live = false
	p.checkLive()
	play("one")
	read(1800 * time.Millisecond) // whole, but nobody could hear it
	time.Sleep(200 * time.Millisecond)

	today := time.Now().Format(time.DateOnly)
	from := time.Now().AddDate(0, 0, -1).Format(time.DateOnly)
	r, err := p.Report(from, today, "")
	if err != nil || len(r.Plays) != 3 || !slices.Equal(r.Advertisers, []string{"Café Uno", "Taller Dos"}) {
		t.Fatalf("report %+v %v", r, err)
	}
	if a := r.Plays[0]; a.Result != "" || a.Name != "Oferta; hoy" || a.Break != "Tanda A" || a.Secs < 1.2 || a.Secs > 1.7 {
		t.Fatalf("the whole one: %+v", a)
	}
	if r.Plays[1].Result != ResultCut || r.Plays[1].Secs > 1.4 || r.Plays[2].Result != ResultOff {
		t.Fatalf("the cut one and the one off the air: %+v", r.Plays[1:])
	}
	if want := (AdTotal{Advertiser: "Café Uno", Name: "Oferta; hoy", Plays: 1, Failed: 1}); r.Totals[0] != want {
		t.Fatalf("totals %+v", r.Totals)
	}
	r, _ = p.Report(today, today, "Taller Dos")
	csv := string(r.CSV())
	if len(r.Plays) != 1 || len(r.Advertisers) != 2 || !strings.Contains(csv, ";Taller Dos;Frenos;Tanda B;") || !strings.Contains(csv, ";Cortada") {
		t.Fatalf("one advertiser: %+v %s", r, csv)
	}
	if _, err := p.Report(today, from, ""); err == nil {
		t.Fatal("a report that goes back")
	}
	// The day files of older versions, with four columns, are read without spots.
	if got := adsOfLog([]byte("\ufeffHora;Tipo;Nombre;Archivo\n2026-12-01 10:00:00;Tema;\"a\";b\n")); len(got) != 0 {
		t.Fatalf("an old file: %+v", got)
	}
}

func TestSpotsSurviveARestart(t *testing.T) {
	p, read, files := adPlayer(t)
	if err := p.SetAds(Ads{
		Spots:  []Spot{{ID: "a", Advertiser: "Café Uno", Name: "A", Path: files[0]}, {ID: "b", Advertiser: "Taller Dos", Name: "B", Path: files[1]}},
		Breaks: []Break{{ID: "one", Name: "Tanda", Spots: []string{"a", "b"}, Cut: true}},
	}); err != nil {
		t.Fatal(err)
	}
	read(200 * time.Millisecond)
	if err := p.PlayBreak("one"); err != nil {
		t.Fatal(err)
	}
	for i := 0; p.Status().Now == nil || p.Status().Now.Ad == nil; i++ {
		if i > 60 {
			t.Fatal("the spot never sounded")
		}
		read(50 * time.Millisecond)
	}
	read(300 * time.Millisecond)
	p.Close()
	again := NewPlayer(context.Background(), p.lib, p.ffmpeg, p.statePath, nil)
	defer again.Close()
	if q := queueAds(again); !strings.HasPrefix(q, "A B") {
		t.Fatalf("after a restart: %s", q)
	}
	if again.Status().Queue[0].Track.Path != files[0] || again.queue[0].start != 0 {
		t.Fatal("the spot broken off does not start again")
	}
	today := time.Now().Format(time.DateOnly)
	if r, _ := again.Report(today, today, ""); len(r.Plays) != 1 || r.Plays[0].Result != ResultCut {
		t.Fatalf("the one broken off is in the log as cut: %+v", r.Plays)
	}
}
