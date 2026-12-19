package iptv

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"testing"
	"time"
)

func TestMessageTargets(t *testing.T) {
	sub := Subscriber{ID: 7, Username: "ana", Zone: "Norte", State: StateActive, PackageID: 3}
	cases := []struct {
		msg  Message
		want bool
	}{
		{Message{Target: TargetAll}, true},
		{Message{Target: TargetPackage, TargetValue: "3"}, true},
		{Message{Target: TargetPackage, TargetValue: "4"}, false},
		{Message{Target: TargetZone, TargetValue: "norte"}, true},
		{Message{Target: TargetState, TargetValue: StateActive}, true},
		{Message{Target: TargetState, TargetValue: BillOverdue}, false},
		{Message{Target: TargetSubscriber, TargetValue: "ana"}, true},
		{Message{Target: TargetSubscriber, TargetValue: "7"}, true},
		{Message{Target: TargetSubscriber, TargetValue: "8"}, false},
	}
	for _, c := range cases {
		if got := c.msg.For(sub); got != c.want {
			t.Errorf("%s=%q: got %v, want %v", c.msg.Target, c.msg.TargetValue, got, c.want)
		}
	}
	late := sub
	late.Overdue = true
	if !(Message{Target: TargetState, TargetValue: BillOverdue}).For(late) {
		t.Error("an overdue subscriber should get the messages for moroso")
	}
}

func TestMessageHours(t *testing.T) {
	day := func(h, m int) time.Time { return time.Date(2026, 12, 17, h, m, 0, 0, time.Local) }
	msg := Message{Active: true, From: "22:00", To: "06:00"}
	for _, c := range []struct {
		at   time.Time
		want bool
	}{{day(23, 0), true}, {day(5, 59), true}, {day(6, 0), false}, {day(12, 0), false}} {
		if got := msg.LiveAt(c.at); got != c.want {
			t.Errorf("over midnight at %s: got %v", c.at.Format("15:04"), got)
		}
	}
	ev := Message{Active: true, Kind: MsgEvent, EventAt: day(20, 0).Unix()}
	if !ev.LiveAt(day(20, 30)) || ev.LiveAt(day(21, 1)) {
		t.Error("a live event shows until an hour after it begins")
	}
	if (Message{Active: false}).LiveAt(day(12, 0)) {
		t.Error("a paused message is not shown")
	}
}

func TestPutMessageAndCounts(t *testing.T) {
	m, _ := newModule(t)
	if _, err := m.store.PutMessage(Message{Kind: MsgEvent, Title: "Final"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an event without channel should be refused, got %v", err)
	}
	if _, err := m.store.PutMessage(Message{Kind: MsgBanner, Title: "x", From: "8:00", To: "10:00"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("hours are HH:MM, got %v", err)
	}
	msg, err := m.store.PutMessage(Message{Kind: MsgBanner, Title: "Mantenimiento el lunes", Active: true, Channel: "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Target != TargetAll || msg.Channel != "" {
		t.Fatalf("defaults: %+v", msg)
	}
	for _, a := range []string{"visto", "visto", "cerrado", "ver"} {
		if err := m.store.CountMessage(msg.ID, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.store.CountMessage(msg.ID, "otra"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown action: %v", err)
	}
	msg.Title = "Mantenimiento el martes"
	got, err := m.store.PutMessage(msg)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != msg.Title || got.Shown != 2 || got.Closed != 1 || got.Watched != 1 {
		t.Fatalf("an edit keeps the counts: %+v", got)
	}
	if err := m.store.DeleteMessage(msg.ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := m.store.Messages(); len(all) != 0 {
		t.Fatalf("deleted: %+v", all)
	}
}

func TestMessageImage(t *testing.T) {
	m, _ := newModule(t)
	msg, err := m.store.PutMessage(Message{Kind: MsgNotice, Title: "Promoción", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.SetMessageImage(msg.ID, []byte("not a picture at all")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("text is not a picture, got %v", err)
	}
	small := testPNG(t, 8, 6, false)
	hash, err := m.store.SetMessageImage(msg.ID, small)
	if err != nil || len(hash) != 32 {
		t.Fatalf("hash %q, err %v", hash, err)
	}
	got, _ := m.store.Message(msg.ID)
	if got.Image != hash {
		t.Fatalf("the message should carry its picture's hash: %+v", got)
	}
	if mime, data, err := m.store.messageImage(0, hash); err != nil || mime != "image/png" || !bytes.Equal(data, small) {
		t.Fatalf("by hash: %s %d %v", mime, len(data), err)
	}
	if _, err := m.store.SetMessageImage(msg.ID, make([]byte, maxMessageImage+1)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("too big, got %v", err)
	}
	if err := m.store.DeleteMessage(msg.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.store.messageImage(0, hash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the picture goes with its message, got %v", err)
	}
}

// testPNG draws a w x h PNG: flat, or noise that does not compress (a heavy file).
func testPNG(t *testing.T, w, h int, noise bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewSource(1))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{0x30, 0x60, 0x90, 0xff}
			if noise {
				c = color.NRGBA{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(128 + r.Intn(128))}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMessageImageShrinks(t *testing.T) {
	m, _ := newModule(t)
	msg, err := m.store.PutMessage(Message{Kind: MsgNotice, Title: "Foto pesada", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	heavy := testPNG(t, 2000, 1000, true)
	if len(heavy) <= messageImageBytes || len(heavy) > maxMessageImage {
		t.Fatalf("the test picture should be heavy but accepted: %d bytes", len(heavy))
	}
	hash, err := m.store.SetMessageImage(msg.ID, heavy)
	if err != nil {
		t.Fatal(err)
	}
	mime, data, err := m.store.messageImage(0, hash)
	if err != nil || mime != "image/jpeg" || len(data) > messageImageBytes {
		t.Fatalf("stored %s of %d bytes, %v", mime, len(data), err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != messageImageWidth || cfg.Height != 640 {
		t.Fatalf("stored %dx%d, %v", cfg.Width, cfg.Height, err)
	}
	// A picture that cannot be decoded is refused rather than sent to the TVs.
	broken := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	if _, err := m.store.SetMessageImage(msg.ID, broken); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a broken PNG should be refused, got %v", err)
	}
}

func TestMessagePlaceAndSeconds(t *testing.T) {
	m, _ := newModule(t)
	for _, bad := range []Message{
		{Kind: MsgBanner, Title: "x", Seconds: 2},
		{Kind: MsgBanner, Title: "x", Seconds: MsgSecondsMax + 1},
		{Kind: MsgBanner, Title: "x", Position: "esquina"},
	} {
		if _, err := m.store.PutMessage(bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v should be refused, got %v", bad, err)
		}
	}
	b, err := m.store.PutMessage(Message{Kind: MsgBanner, Title: "Corte programado", Seconds: 30, Position: "arriba-derecha", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := m.store.Message(b.ID); got.Seconds != 30 || got.Position != "arriba-derecha" {
		t.Fatalf("a banner keeps its seconds and place: %+v", got)
	}
	r, err := m.store.PutMessage(Message{Kind: MsgReminder, Title: "Pago", Seconds: 30, Position: "abajo", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := m.store.Message(r.ID); got.Seconds != 0 || got.Position != "abajo" {
		t.Fatalf("a reminder keeps its place, never closes by itself: %+v", got)
	}
	n, err := m.store.PutMessage(Message{Kind: MsgNotice, Title: "Bienvenido", Position: "abajo", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := m.store.Message(n.ID); got.Position != "" {
		t.Fatalf("a switch-on notice is full screen: %+v", got)
	}
}

func TestMessageIDsAreNeverReused(t *testing.T) {
	m, _ := newModule(t)
	a, err := m.store.PutMessage(Message{Kind: MsgBanner, Title: "uno", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.store.DeleteMessage(a.ID); err != nil {
		t.Fatal(err)
	}
	b, err := m.store.PutMessage(Message{Kind: MsgBanner, Title: "dos", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if b.ID == a.ID {
		t.Fatalf("a new message took the id %d of a deleted one: the TVs would count it as already seen", a.ID)
	}
}
