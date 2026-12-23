package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Delivery is one way the server offers a channel, as the lineup gives it.
type Delivery struct {
	Type     string   `json:"type"`
	URL      string   `json:"url"`
	Networks []string `json:"networks,omitempty"`
}

// OpenRequest is what Nodo TV asks for: the channel's deliveries, the audio language chosen for it and whether the
// window decodes HEVC.
type OpenRequest struct {
	Deliveries []Delivery `json:"deliveries"`
	Audio      string     `json:"audio"`
	HEVC       bool       `json:"hevc"`
}

// Player runs one FFmpeg at a time: it takes the channel from the server as it comes (all its audios), keeps the
// picture, turns the sound into AAC and writes a short live HLS that the window plays from /play/<id>/.
type Player struct {
	ffmpeg string
	root   string
	log    *log.Logger
	// upstream turns an address of one of the app's local proxies into the server's own, so FFmpeg asks the server
	// directly; ok is false for an address that is not the app's.
	upstream func(raw string) (string, bool)

	mu     sync.Mutex
	seq    int
	cur    *session
	encode map[string]bool // channels whose picture the window cannot decode as it comes
}

type session struct {
	id   int
	dir  string
	cmd  *exec.Cmd
	stop chan struct{}
	done chan struct{}
	tail []string // FFmpeg's last lines, for the log
}

// NewPlayer prepares the folder the channels are written to (emptied: leftovers of a crash).
func NewPlayer(ffmpeg, root string, lg *log.Logger, upstream func(string) (string, bool)) (*Player, error) {
	_ = os.RemoveAll(root)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return &Player{ffmpeg: ffmpeg, root: root, log: lg, upstream: upstream, encode: map[string]bool{}}, nil
}

// pickInput chooses what FFmpeg reads: the whole MPEG-TS when the server offers it (every audio, as it comes), else
// the server's HLS. Multicast is left to a later version: it needs the server's permit and a reachable group.
func (p *Player) pickInput(ds []Delivery) (string, error) {
	var hls string
	for _, d := range ds {
		u, ok := p.upstream(d.URL)
		if !ok {
			continue
		}
		switch d.Type {
		case "http-ts":
			return u, nil
		case "hls":
			hls = u
		}
	}
	if hls != "" {
		return hls, nil
	}
	return "", errors.New("the channel has no address this app can open")
}

// Open starts the channel and returns the playlist's path on the page's own address. It does not wait for FFmpeg:
// the playlist request waits until the first pieces are written.
func (p *Player) Open(req OpenRequest) (string, error) {
	in, err := p.pickInput(req.Deliveries)
	if err != nil {
		return "", err
	}
	p.mu.Lock()
	p.stopLocked()
	p.seq++
	s := &session{id: p.seq, dir: filepath.Join(p.root, strconv.Itoa(p.seq)), stop: make(chan struct{}), done: make(chan struct{})}
	p.cur = s
	encode := p.encode[channelKey(in)]
	p.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return "", err
	}
	go p.run(s, in, req, encode)
	return fmt.Sprintf("/play/%d/index.m3u8", s.id), nil
}

// Stop ends the channel playing, if any.
func (p *Player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopLocked()
}

func (p *Player) stopLocked() {
	s := p.cur
	p.cur = nil
	if s == nil {
		return
	}
	close(s.stop)
	go func() {
		select {
		case <-s.done:
		case <-time.After(5 * time.Second):
		}
		_ = os.RemoveAll(s.dir)
	}()
}

// channelKey is the channel's address without its ticket, so what was learnt about it survives a new ticket.
func channelKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	parts := strings.Split(u.Path, "/")
	if n := len(parts); n >= 2 {
		return u.Host + "/" + parts[n-1]
	}
	return u.Host + u.Path
}

// probe is what FFmpeg said about the channel's input streams.
type probe struct {
	video  string   // codec of the first picture, "" while unknown
	audios []string // language of each audio ("" when it has none)
}

var streamLine = regexp.MustCompile(`^\s*Stream #0:\d+(?:\[0x[0-9a-fA-F]+\])?(?:\(([a-zA-Z]{3})\))?: (Video|Audio): ([a-z0-9_]+)`)

// readProbe reads the "Input #0" block of FFmpeg's log until the stream mapping starts.
func readProbe(lines []string) (probe, bool) {
	var pr probe
	for _, l := range lines {
		if strings.HasPrefix(l, "Stream mapping:") || strings.HasPrefix(l, "Output #0") {
			return pr, true
		}
		m := streamLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		if m[2] == "Video" && pr.video == "" {
			pr.video = m[3]
		} else if m[2] == "Audio" {
			pr.audios = append(pr.audios, strings.ToLower(m[1]))
		}
	}
	return pr, false
}

// needsEncode tells whether the window cannot show the picture as it comes: it decodes H.264, and HEVC only on some
// computers. MPEG-2 (old SD channels) is encoded to H.264 with Windows' own encoder.
func needsEncode(video string, hevc bool) bool {
	return video != "" && video != "h264" && !(video == "hevc" && hevc)
}

func hasLang(audios []string, lang string) bool {
	for _, a := range audios {
		if a == lang {
			return true
		}
	}
	return false
}

// ffmpegArgs is the command for one channel. lang picks the audio by language ("" takes the first one).
func ffmpegArgs(in, dir, lang string, encode bool) []string {
	a := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "info",
		"-fflags", "+genpts+discardcorrupt", "-analyzeduration", "1500000", "-probesize", "2000000",
		"-protocol_whitelist", "http,https,tcp,tls,crypto"}
	if strings.HasSuffix(strings.ToLower(strings.SplitN(in, "?", 2)[0]), ".ts") {
		a = append(a, "-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "3", "-rw_timeout", "15000000")
	}
	a = append(a, "-i", in, "-map", "0:v:0?")
	if lang != "" {
		a = append(a, "-map", "0:a:m:language:"+lang+"?")
	} else {
		a = append(a, "-map", "0:a:0?")
	}
	a = append(a, "-sn", "-dn")
	if encode {
		// Old SD channels come interlaced: yadif keeps the motion smooth, and Windows' H.264 encoder does the rest.
		a = append(a, "-vf", "yadif=mode=0:deint=interlaced", "-c:v", "h264_mf", "-b:v", "4M", "-g", "50", "-pix_fmt", "nv12")
	} else {
		a = append(a, "-c:v", "copy")
	}
	a = append(a, "-c:a", "aac", "-b:a", "160k", "-ac", "2",
		"-f", "hls", "-hls_time", "1", "-hls_list_size", "8",
		"-hls_flags", "delete_segments+independent_segments+omit_endlist+temp_file",
		"-hls_segment_filename", filepath.Join(dir, "seg%d.ts"), filepath.Join(dir, "index.m3u8"))
	return a
}

// run plays the channel until it is stopped or FFmpeg ends. Once FFmpeg has said what the channel carries, it starts
// again with the right choices when the first guess was wrong (a picture to encode, an audio language not there).
func (p *Player) run(s *session, in string, req OpenRequest, encode bool) {
	defer close(s.done)
	lang := strings.ToLower(req.Audio)
	for try := 0; try < 3; try++ {
		redo, pr, err := p.once(s, in, lang, encode, req.HEVC)
		if err != nil || !redo {
			return
		}
		if needsEncode(pr.video, req.HEVC) && !encode {
			encode = true
			p.mu.Lock()
			p.encode[channelKey(in)] = true
			p.mu.Unlock()
		}
		if lang != "" && !hasLang(pr.audios, lang) {
			lang = ""
		}
		files, _ := os.ReadDir(s.dir)
		for _, f := range files {
			_ = os.Remove(filepath.Join(s.dir, f.Name()))
		}
	}
}

// once runs FFmpeg one time. redo is true when it was stopped because the command must change.
func (p *Player) once(s *session, in, lang string, encode, hevc bool) (redo bool, pr probe, err error) {
	cmd := exec.Command(p.ffmpeg, ffmpegArgs(in, s.dir, lang, encode)...)
	hideWindow(cmd)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return false, pr, err
	}
	if err := cmd.Start(); err != nil {
		p.log.Printf("ffmpeg did not start: %v", err)
		return false, pr, err
	}
	killWithApp(cmd)
	s.cmd = cmd
	lines := make(chan string, 64)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64<<10), 64<<10)
		for sc.Scan() {
			lines <- sc.Text()
		}
		_, _ = io.Copy(io.Discard, stderr)
	}()
	var head []string
	probed := false
	for {
		select {
		case <-s.stop:
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return false, pr, nil
		case l, ok := <-lines:
			if !ok {
				err := cmd.Wait()
				p.log.Printf("channel %d ended: %v; %s", s.id, err, strings.Join(s.tail, " | "))
				return false, pr, err
			}
			s.tail = append(s.tail, l)
			if len(s.tail) > 8 {
				s.tail = s.tail[len(s.tail)-8:]
			}
			if probed {
				continue
			}
			head = append(head, l)
			var done bool
			if pr, done = readProbe(head); done {
				probed = true
				wrongPicture := needsEncode(pr.video, hevc) && !encode
				wrongAudio := lang != "" && len(pr.audios) > 0 && !hasLang(pr.audios, lang)
				p.log.Printf("channel %d: video %s, audios %q, encode %v", s.id, pr.video, pr.audios, encode || wrongPicture)
				if pr.video == "" || len(pr.audios) == 0 {
					p.log.Printf("channel %d input: %s", s.id, strings.Join(head, " | "))
				}
				if wrongPicture || wrongAudio {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
					return true, pr, nil
				}
			}
		}
	}
}

// ServeHTTP answers /play/<id>/<file>: the playlist waits up to 12 s for FFmpeg's first pieces.
func (p *Player) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/play/")
	id, file, ok := strings.Cut(rest, "/")
	n, err := strconv.Atoi(id)
	if !ok || err != nil || file == "" || strings.ContainsAny(file, `/\:`) || strings.HasPrefix(file, ".") {
		http.NotFound(w, r)
		return
	}
	p.mu.Lock()
	s := p.cur
	p.mu.Unlock()
	if s == nil || s.id != n {
		http.Error(w, "channel closed", http.StatusGone)
		return
	}
	path := filepath.Join(s.dir, file)
	w.Header().Set("Cache-Control", "no-store")
	if strings.HasSuffix(file, ".m3u8") {
		deadline := time.Now().Add(12 * time.Second)
		for {
			if b, err := readShared(path); err == nil && strings.Contains(string(b), "#EXTINF") {
				w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
				_, _ = w.Write(b)
				return
			}
			select {
			case <-s.done:
				http.Error(w, "the channel did not start", http.StatusServiceUnavailable)
				return
			case <-r.Context().Done():
				return
			case <-time.After(150 * time.Millisecond):
			}
			if time.Now().After(deadline) {
				http.Error(w, "the channel did not start", http.StatusServiceUnavailable)
				return
			}
		}
	}
	b, err := readShared(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	_, _ = w.Write(b)
}
