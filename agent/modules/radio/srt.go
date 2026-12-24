package radio

import (
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	srt "github.com/datarhei/gosrt"
)

// SRT takes booths that send an MPEG transport stream over SRT (OBS, vMix, FFmpeg, hardware encoders): its first AAC
// or MPEG audio track goes to the station like an Icecast source, with SRT's retransmissions over a lossy link. The
// stream id names the station and the input:
//
//	<mount>:<password>           also publish:<mount>:<password>, encrypted or not (then the passphrase is the password)
//	<mount>                      encrypted, with the input's password as the passphrase (10 to 79 characters)

// srtNoAudio is how long an SRT source may send no audio track this server reads before it is dropped.
const srtNoAudio = 10 * time.Second

// srtConfig is the listener's configuration: the latency is the sender's when it asks for more.
func srtConfig() srt.Config {
	c := srt.DefaultConfig()
	c.Latency = 200 * time.Millisecond
	c.PeerIdleTimeout = sourceTimeout
	c.PayloadSize = 1316
	return c
}

// parseStreamID splits an SRT stream id into the mount point and the password (empty when it has none).
func parseStreamID(id string) (mount, pass string) {
	id = strings.TrimSpace(id)
	id = strings.TrimPrefix(id, checkPrefix)
	id = strings.TrimPrefix(id, "publish:")
	id = strings.TrimPrefix(id, "/")
	mount, pass, _ = strings.Cut(id, ":")
	return mount, pass
}

// acceptSRT answers the SRT listener's requests until it closes.
func (s *server) acceptSRT(ln srt.Listener) {
	defer s.wg.Done()
	for {
		req, err := ln.Accept2()
		if err != nil {
			if errors.Is(err, srt.ErrListenerClosed) || !s.isSRT(ln) {
				return
			}
			continue
		}
		go s.handleSRT(req)
	}
}

// isSRT says whether ln is still the SRT port.
func (s *server) isSRT(ln srt.Listener) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closed && s.srt == ln
}

// srtLogin finds the station and input an SRT request is for, and sets the passphrase of an encrypted one.
func (s *server) srtLogin(req srt.ConnRequest) (Station, Input, *mount, srt.RejectionReason) {
	id, pass := parseStreamID(req.StreamId())
	if pass != "" {
		st, in, mt, ok := s.m.byPassword(id, pass)
		if ok && (!req.IsEncrypted() || req.SetPassphrase(pass) == nil) {
			return st, in, mt, 0
		}
	} else if req.IsEncrypted() {
		if st, mt, ok := s.m.lookup(id); ok {
			for _, in := range st.Inputs {
				if len(in.Password) >= 10 && len(in.Password) <= 79 && req.SetPassphrase(in.Password) == nil {
					return st, in, mt, 0
				}
			}
		}
	}
	if _, _, exists := s.m.lookup(id); !exists && (id != "" || pass == "") {
		return Station{}, Input{}, nil, srt.REJ_PEER
	}
	return Station{}, Input{}, nil, srt.REJ_BADSECRET
}

func (s *server) handleSRT(req srt.ConnRequest) {
	ip := req.RemoteAddr().String()
	if h, _, err := net.SplitHostPort(ip); err == nil {
		ip = h
	}
	if s.m.banned(ip) {
		req.Reject(srt.REJ_BADSECRET)
		return
	}
	check := strings.HasPrefix(strings.TrimSpace(req.StreamId()), checkPrefix)
	st, in, mt, reason := s.srtLogin(req)
	if reason != 0 {
		if reason == srt.REJ_BADSECRET {
			s.m.failed(ip)
		}
		s.m.log.Info("SRT source refused", "ip", ip, "reason", reason)
		req.Reject(reason)
		return
	}
	if check {
		if conn, err := req.Accept(); err == nil {
			s.checkSRT(conn)
		}
		return
	}
	if mt.inputBusy(in.ID) {
		req.Reject(srt.REJ_RESOURCE)
		return
	}
	conn, err := req.Accept()
	if err != nil {
		return
	}
	if !s.trackSRT(conn, true) {
		conn.Close()
		return
	}
	defer s.trackSRT(conn, false)
	var once sync.Once
	kick := func() { once.Do(func() { conn.Close() }) }
	defer kick()
	// gosrt has no read deadlines: a clock closes a source that is connected and sends nothing.
	quiet := time.AfterFunc(sourceTimeout, kick)
	defer quiet.Stop()

	var d tsAudio
	buf := make([]byte, 1500)
	start := time.Now()
	s.m.feedFrom(st, in, mt, ip, "SRT", "", nil, kick, func() ([]byte, error) {
		n, err := conn.Read(buf)
		if err != nil {
			return nil, err
		}
		quiet.Reset(sourceTimeout)
		if d.pid == 0 && time.Since(start) > srtNoAudio {
			s.m.log.Warn("SRT source without AAC or MP3 audio", "station", st.ID, "input", in.Name, "other", d.other)
			return nil, errNoAudio
		}
		return d.write(buf[:n]), nil
	})
}

var errNoAudio = errors.New("no AAC or MPEG audio track")

func (s *server) trackSRT(c srt.Conn, add bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if add {
		if s.closed {
			return false
		}
		s.srtConns[c] = struct{}{}
	} else {
		delete(s.srtConns, c)
	}
	return true
}
