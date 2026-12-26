package link

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"golang.org/x/net/websocket"
)

// OBSState is what OBS says of itself through its remote control (obs-websocket, version 5), which OBS brings since its
// version 28 and the programs made from it keep.
type OBSState struct {
	Connected bool   `json:"connected"`
	Version   string `json:"version,omitempty"`
	Streaming bool   `json:"streaming"`
	Ready     bool   `json:"ready"` // it sends to this program
	Dropped   int    `json:"dropped"`
	Frames    int    `json:"frames"`
	Error     string `json:"error,omitempty"`
}

// Errors of OBS the page has words for.
var (
	ErrOBSAway     = errors.New("OBS does not answer")
	ErrOBSPassword = errors.New("OBS did not take the password")
	ErrOBSBusy     = errors.New("OBS is streaming: stop it first")
)

type obsConn struct {
	ws *websocket.Conn
	n  int
}

type obsMessage struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d"`
}

// dialOBS opens the remote control and signs in.
func dialOBS(host, password string) (*obsConn, error) {
	cfg, err := websocket.NewConfig("ws://"+host, "http://localhost")
	if err != nil {
		return nil, err
	}
	cfg.Protocol = []string{"obswebsocket.json"}
	cfg.Dialer = &net.Dialer{Timeout: 2 * time.Second}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		return nil, ErrOBSAway
	}
	c := &obsConn{ws: ws}
	_ = ws.SetDeadline(time.Now().Add(5 * time.Second))
	var hello struct {
		Authentication *struct{ Challenge, Salt string } `json:"authentication"`
	}
	if err := c.expect(0, &hello); err != nil {
		ws.Close()
		return nil, ErrOBSAway
	}
	id := map[string]any{"rpcVersion": 1, "eventSubscriptions": 0}
	if a := hello.Authentication; a != nil {
		id["authentication"] = obsAnswer(password, a.Salt, a.Challenge)
	}
	if err := websocket.JSON.Send(ws, map[string]any{"op": 1, "d": id}); err == nil {
		err = c.expect(2, nil)
		if err == nil {
			return c, nil
		}
	}
	ws.Close()
	return nil, ErrOBSPassword // it closes the connection on a wrong one
}

func obsAnswer(password, salt, challenge string) string {
	h := sha256.Sum256([]byte(password + salt))
	h = sha256.Sum256([]byte(base64.StdEncoding.EncodeToString(h[:]) + challenge))
	return base64.StdEncoding.EncodeToString(h[:])
}

func (c *obsConn) expect(op int, into any) error {
	for {
		var m obsMessage
		if err := websocket.JSON.Receive(c.ws, &m); err != nil {
			return err
		}
		if m.Op != op {
			continue
		}
		if into == nil {
			return nil
		}
		return json.Unmarshal(m.D, into)
	}
}

func (c *obsConn) ask(kind string, data, into any) error {
	c.n++
	id := fmt.Sprint(c.n)
	d := map[string]any{"requestType": kind, "requestId": id}
	if data != nil {
		d["requestData"] = data
	}
	if err := websocket.JSON.Send(c.ws, map[string]any{"op": 6, "d": d}); err != nil {
		return err
	}
	for {
		var r struct {
			RequestID     string `json:"requestId"`
			RequestStatus struct {
				Result  bool   `json:"result"`
				Code    int    `json:"code"`
				Comment string `json:"comment"`
			} `json:"requestStatus"`
			ResponseData json.RawMessage `json:"responseData"`
		}
		if err := c.expect(7, &r); err != nil {
			return err
		}
		if r.RequestID != id {
			continue
		}
		if !r.RequestStatus.Result {
			return fmt.Errorf("OBS: %s (%d) %s", kind, r.RequestStatus.Code, r.RequestStatus.Comment)
		}
		if into == nil || len(r.ResponseData) == 0 {
			return nil
		}
		return json.Unmarshal(r.ResponseData, into)
	}
}

func (c *obsConn) close() { _ = c.ws.Close() }

func (c *obsConn) state(url string) (OBSState, error) {
	st := OBSState{Connected: true}
	var v struct {
		OBSVersion string `json:"obsVersion"`
	}
	if err := c.ask("GetVersion", nil, &v); err != nil {
		return st, err
	}
	st.Version = v.OBSVersion
	var s struct {
		OutputActive        bool
		OutputSkippedFrames int
		OutputTotalFrames   int
	}
	if err := c.ask("GetStreamStatus", nil, &s); err != nil {
		return st, err
	}
	st.Streaming, st.Dropped, st.Frames = s.OutputActive, s.OutputSkippedFrames, s.OutputTotalFrames
	var service struct {
		StreamServiceSettings struct {
			Server string `json:"server"`
		} `json:"streamServiceSettings"`
	}
	if err := c.ask("GetStreamServiceSettings", nil, &service); err != nil {
		return st, err
	}
	st.Ready = url != "" && service.StreamServiceSettings.Server == url
	return st, nil
}

// obsWork does something with OBS and keeps how it is after.
func (a *App) obsWork(do func(*obsConn, string) error) error {
	a.mu.Lock()
	host, pass, url := a.set.OBSHost, a.set.OBSPass, ""
	if t, err := ParseAddress(a.set.Address); err == nil {
		url = SourceURL(t, a.set.Port)
	}
	a.mu.Unlock()
	if host == "" {
		host = defaultOBS
	}
	var st OBSState
	c, err := dialOBS(host, pass)
	if err == nil {
		defer c.close()
		if do != nil {
			err = do(c, url)
		}
		if s, e := c.state(url); e == nil {
			st = s
		} else if err == nil {
			err = e
		}
	}
	if err != nil {
		st.Error = err.Error()
	}
	a.mu.Lock()
	a.obs = st
	a.mu.Unlock()
	return err
}

func (a *App) pollOBS() {
	a.mu.Lock()
	on := a.set.OBS
	if !on {
		a.obs = OBSState{}
	}
	a.mu.Unlock()
	if on {
		_ = a.obsWork(nil)
	}
}

// SetUpOBS makes OBS send here: it changes the server of its «Stream» settings.
func (a *App) SetUpOBS() error {
	return a.obsWork(func(c *obsConn, url string) error {
		if url == "" {
			return ErrNoAddress
		}
		st, err := c.state(url)
		if err != nil {
			return err
		}
		if st.Streaming {
			return ErrOBSBusy
		}
		return c.ask("SetStreamServiceSettings", map[string]any{"streamServiceType": "rtmp_custom",
			"streamServiceSettings": map[string]any{"server": url, "key": "", "use_auth": false}}, nil)
	})
}

// StreamOBS starts or stops OBS's stream.
func (a *App) StreamOBS(on bool) error {
	return a.obsWork(func(c *obsConn, _ string) error {
		if !on {
			return c.ask("StopStream", nil, nil)
		}
		err := c.ask("StartStream", nil, nil)
		if err != nil && strings.Contains(err.Error(), "(500)") { // it was already on
			return nil
		}
		return err
	})
}
