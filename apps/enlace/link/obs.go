package link

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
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
	// Own: the profile in use is the one this program made, with the quality it chose.
	Own     bool    `json:"own"`
	Profile string  `json:"profile,omitempty"`
	CPU     float64 `json:"cpu"`
	FPS     float64 `json:"fps"`
	// Trouble is what this computer does not manage now: "render" (to draw the scene) or "encode" (to compress it).
	Trouble string `json:"trouble,omitempty"`
	Video   int    `json:"video,omitempty"` // kbit/s it is told to make now
}

// Errors of OBS the page has words for.
var (
	ErrOBSAway     = errors.New("OBS does not answer")
	ErrOBSPassword = errors.New("OBS did not take the password")
	ErrOBSBusy     = errors.New("OBS is streaming: stop it first")
	ErrOBSActive   = errors.New("OBS is recording or its virtual camera is on: stop it first")
	ErrOBSOff      = errors.New("OBS is here with its remote control off")
	ErrOBSMissing  = errors.New("there is no OBS on this computer")
	ErrOBSStart    = errors.New("OBS did not start streaming")
	errEncoder     = fmt.Errorf("%w: its encoder does not open", ErrOBSStart)
	ErrLightest    = errors.New("there is nothing lighter than this")
)

type obsConn struct {
	ws *websocket.Conn
	n  int
	// stopped: the stream ended, or failed to begin, since this was last cleared.
	stopped bool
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
	id := map[string]any{"rpcVersion": 1, "eventSubscriptions": 64} // of its outputs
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
		if m.Op == 5 {
			var e struct {
				EventType string `json:"eventType"`
				EventData struct {
					OutputState string `json:"outputState"`
				} `json:"eventData"`
			}
			if json.Unmarshal(m.D, &e) == nil && e.EventType == "StreamStateChanged" && e.EventData.OutputState == "OBS_WEBSOCKET_OUTPUT_STOPPED" {
				c.stopped = true
			}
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
	_ = c.ws.SetDeadline(time.Now().Add(15 * time.Second))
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
