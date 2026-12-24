package radio

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	srt "github.com/datarhei/gosrt"
)

func TestCheck(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	addr, _ := s.addrs()
	post := func(mount, pass string, body []byte) (*http.Response, checkAnswer) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/nodo/check?mount="+mount, bytes.NewReader(body))
		req.SetBasicAuth("source", pass)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var a checkAnswer
		_ = json.NewDecoder(res.Body).Decode(&a)
		return res, a
	}
	res, a := post("/live", st.Inputs[0].Password, nil)
	if res.StatusCode != 200 || !a.OK || a.Input == "" || a.Bytes != 0 {
		t.Fatalf("password check: %d %+v", res.StatusCode, a)
	}
	body := bytes.Repeat([]byte("x"), 3<<20)
	if res, a = post("live", st.Inputs[0].Password, body); res.StatusCode != 200 || a.Bytes != int64(len(body)) {
		t.Fatalf("speed test: %d %+v", res.StatusCode, a)
	}
	if res, _ = post("live", "wrong-password", nil); res.StatusCode != 401 {
		t.Fatalf("wrong password: %d", res.StatusCode)
	}
	if res, _ = post("nothere", "x", nil); res.StatusCode != 404 {
		t.Fatalf("no station: %d", res.StatusCode)
	}
	// It does not go on the air.
	if s.live("live").OnAir {
		t.Fatal("the check put the station on the air")
	}
	// It says how the station sounds, so that a booth can sound the same, and who is on the air.
	if a.Air.Mine || a.Air.Name != "" || a.Air.Codec != "" || a.Air.Listen != listenPath(st) {
		t.Fatalf("off the air: %+v", a.Air)
	}
	defer startSource(t, addr, "live", st.Inputs[0].Password, 1).close()
	waitFor(t, "the station on the air", func() bool { return s.live("live").OnAir })
	if d, less := burstFor(&http.Request{URL: &url.URL{RawQuery: "burst=300"}}, 2000), burstFor(&http.Request{URL: &url.URL{RawQuery: "burst=9000"}}, 2000); d != 300*time.Millisecond || less != 2*time.Second {
		t.Fatalf("a listener may ask for less delay, not for more: %v %v", d, less)
	}
	if _, a = post("live", st.Inputs[0].Password, nil); !a.Air.Mine || a.Air.Codec != "mp3" || a.Air.Kbps == 0 || a.Air.Rate == 0 {
		t.Fatalf("on the air: %+v", a.Air)
	}
	r, err := http.Post("http://"+addr+"/other", "text/plain", strings.NewReader("x"))
	if err != nil || r.StatusCode != 404 {
		t.Fatalf("other POST: %v %v", r, err)
	}
	r.Body.Close()
}

// TestCheckSRT: "check:" checks the password over SRT and counts what the booth sends, without going on the air.
func TestCheckSRT(t *testing.T) {
	s := newSuite(t)
	st := s.station("live", Input{ID: "base", Priority: 0})
	s.m.mu.Lock()
	addr := s.m.srv.srtAddr()
	s.m.mu.Unlock()
	dial := func(id string) (srt.Conn, error) {
		c := srt.DefaultConfig()
		c.StreamId, c.ConnectionTimeout = id, 2*time.Second
		return srt.Dial("srt", addr, c)
	}
	if c, err := dial("check:live:wrong-password"); err == nil {
		c.Close()
		t.Fatal("a wrong password was let in")
	}
	c, err := dial("check:live:" + st.Inputs[0].Password)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	junk := make([]byte, 1316)
	go func() {
		for i := 0; i < 400; i++ {
			if _, err := c.Write(junk); err != nil {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	r := bufio.NewReader(c)
	var got int64
	deadline := time.Now().Add(5 * time.Second)
	for got < 200*1316 && time.Now().Before(deadline) {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		got, _ = strconv.ParseInt(strings.TrimSpace(line), 10, 64)
	}
	if got < 200*1316 {
		t.Fatalf("the server counted %d bytes", got)
	}
	if s.live("live").OnAir {
		t.Fatal("the check put the station on the air")
	}
}
