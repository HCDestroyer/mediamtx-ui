package astra

import (
	"strings"
	"testing"

	"nodo/agent/internal/media"
)

const sample = `{
  "settings": {"http_port": 8000},
  "make_stream": [
    {"id": "a001", "name": "Deportes HD", "type": "spts", "enable": true,
     "input": ["udp://239.1.1.1:1234#pnr=100", "http://user:secret@10.0.0.5:8000/play/x"],
     "output": ["udp://239.2.2.2:1234#ttl=8&cbr=4.5"],
     "service_provider": "Mi Red", "set_pnr": 7, "map": ["video=300", "audio=301"],
     "backup_type": "active", "backup_return_delay": 20},
    {"id": "A002", "name": "Noticias", "type": "spts", "enable": false,
     "input": ["udp://239.1.1.2:1234"], "output": []},
    {"id": "m1", "name": "Paquete", "type": "mpts", "input": ["udp://239.9.9.9:1234"]},
    {"id": "d1", "name": "Satelite", "type": "spts", "input": ["dvb://card0"]},
    {"id": "a001", "name": "Deportes HD copia", "input": ["udp://239.1.1.3:1234"]}
  ]
}`

func TestConvert(t *testing.T) {
	res, err := Convert([]byte(sample), Options{Media: media.Config{}, Taken: func(id string) bool { return id == "noticias-x" }})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 5 {
		t.Fatalf("items = %d", len(res.Items))
	}
	a := res.Items[0]
	if a.Status != StatusOK || a.Service == nil {
		t.Fatalf("first item: %+v", a)
	}
	svc := a.Service
	if svc.ID != "a001" || svc.Enabled {
		t.Fatalf("id/enabled: %+v", svc)
	}
	if svc.Profile.ServiceID != 7 || svc.Profile.CBRKbps != 4500 || svc.Profile.Provider != "Mi Red" {
		t.Fatalf("profile: %+v", svc.Profile)
	}
	if len(svc.Profile.Streams) != 2 || svc.Profile.Streams[0].PID != 300 {
		t.Fatalf("streams: %+v", svc.Profile.Streams)
	}
	if strings.Contains(svc.Outputs[0].URL, "cbr") || svc.Backup.ReturnDelaySec != 20 {
		t.Fatalf("output/backup: %+v %+v", svc.Outputs, svc.Backup)
	}
	for _, w := range a.Warnings {
		if strings.Contains(w, "secret") {
			t.Fatalf("a password leaked into a warning: %q", w)
		}
	}
	if res.Items[1].Service == nil || res.Items[1].Service.Profile.ServiceID != 1 || len(res.Items[1].Service.Profile.Streams) != 2 {
		t.Fatalf("defaults: %+v", res.Items[1])
	}
	if res.Items[2].Status != StatusSkipped {
		t.Fatalf("mpts should be skipped: %+v", res.Items[2])
	}
	if res.Items[3].Status != StatusError {
		t.Fatalf("dvb input should fail: %+v", res.Items[3])
	}
	if res.Items[4].Service == nil || res.Items[4].Service.ID != "a001-2" {
		t.Fatalf("duplicate id: %+v", res.Items[4])
	}
	if n := len(res.Services()); n != 3 {
		t.Fatalf("creatable = %d", n)
	}
}

func TestEnableFlag(t *testing.T) {
	res, _ := Convert([]byte(sample), Options{Enable: true})
	if !res.Items[0].Service.Enabled || res.Items[1].Service.Enabled {
		t.Fatal("enable must follow the stream's own flag only when asked for")
	}
}

func TestFormats(t *testing.T) {
	for _, doc := range []string{
		`[{"id":"x","name":"X","input":["udp://239.1.1.1:1234"]}]`,
		`{"streams":{"x":{"name":"X","input":["udp://239.1.1.1:1234"]}}}`,
	} {
		res, err := Convert([]byte(doc), Options{})
		if err != nil || len(res.Services()) != 1 {
			t.Fatalf("%s: %v %+v", doc, err, res)
		}
	}
	if _, err := Convert([]byte(`{"settings":{}}`), Options{}); err == nil {
		t.Fatal("a file without streams must be rejected")
	}
	if _, err := Convert([]byte(`nope`), Options{}); err == nil {
		t.Fatal("invalid JSON must be rejected")
	}
}

func TestCamOptionBecomesTheServiceCardServer(t *testing.T) {
	js := `{"make_stream":[{"id":"c1","name":"Cifrado","type":"spts","enable":true,
	  "input":["udp://239.1.1.1:1234#pnr=99&cam=new","udp://239.1.1.2:1234#cam=other"],"output":[]}]}`
	res, err := Convert([]byte(js), Options{Media: media.Config{}})
	if err != nil {
		t.Fatal(err)
	}
	s := res.Items[0].Service
	if s == nil || !s.Descramble || s.Cam != "new" {
		t.Fatalf("service: %+v", s)
	}
	for _, in := range s.Inputs {
		if strings.Contains(in.URL, "cam=") {
			t.Fatalf("the cam option must leave the address: %s", in.URL)
		}
	}
	if !strings.Contains(strings.Join(res.Items[0].Warnings, "|"), "one card server") {
		t.Fatalf("warnings: %v", res.Items[0].Warnings)
	}
}

func TestMapWrittenAsOneStringAndLCN(t *testing.T) {
	js := `{"make_stream":[
	 {"id":"a","name":"A","type":"spts","lcn":"13","map":"pmt=1250, audio=1251, video=1259, pcr=1259","input":["udp://239.1.1.1:1234"],"output":[]},
	 {"id":"b","name":"B","type":"spts","lcn":"13","map":"257=2071, audio=257, 256=2079, video=256","input":["udp://239.1.1.2:1234"],"output":[]}]}`
	res, err := Convert([]byte(js), Options{Media: media.Config{}})
	if err != nil {
		t.Fatal(err)
	}
	a, b := res.Items[0].Service, res.Items[1].Service
	if a == nil || b == nil {
		t.Fatalf("%+v", res.Items)
	}
	if a.Profile.PMTPID != 1250 || len(a.Profile.Streams) != 2 || a.Profile.Streams[0].PID != 1251 && a.Profile.Streams[1].PID != 1251 {
		t.Fatalf("profile: %+v", a.Profile)
	}
	for _, w := range res.Items[0].Warnings {
		if strings.Contains(w, "map entry") {
			t.Fatalf("unexpected warning %q", w)
		}
	}
	if len(b.Profile.Streams) != 2 || b.Profile.PMTPID != 4096 {
		t.Fatalf("profile b: %+v", b.Profile)
	}
	if a.Number != 13 || b.Number != 0 {
		t.Fatalf("numbers a=%d b=%d (a repeated lcn must be dropped with a warning)", a.Number, b.Number)
	}
	if !strings.Contains(strings.Join(res.Items[1].Warnings, "|"), "lcn 13") {
		t.Fatalf("warnings: %v", res.Items[1].Warnings)
	}
}
