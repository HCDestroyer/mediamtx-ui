package restream

import (
	"context"
	"os/exec"
	"slices"
	"strconv"
	"sync"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/host"
	"nodo/agent/internal/media"
	"nodo/agent/internal/slate"
)

// openPath reads a MediaMTX path, which may come from any protocol.
func openPath(ctx context.Context, cfg media.Config, name string, emit func([]byte)) error {
	a, err := addr.Parse("mediamtx://" + name)
	if err != nil {
		return err
	}
	in, err := media.NewInput(a, cfg)
	if err != nil {
		return err
	}
	err = in.Run(ctx, func(b []byte) { emit(append([]byte(nil), b...)) })
	if err != nil {
		return fault{code: codeSignal, detail: lastLine(media.Redact(err.Error()))}
	}
	return err
}

// findGPU says whether FFmpeg has the NVIDIA encoder and there is a card that takes it.
func (m *Module) findGPU() bool {
	for _, e := range host.Encoders(m.ffmpeg()) {
		if e == "h264_nvenc" {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return exec.CommandContext(ctx, m.ffmpeg(), "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=black:s=640x360:r=25:d=0.2",
				"-c:v", "h264_nvenc", "-f", "null", "-").Run() == nil
		}
	}
	return false
}

func clipSpec(b Backup) slate.Spec {
	sp := slate.Spec{Name: "", Text: b.Text, Background: slate.BgDark}
	if b.Clip != clipCard {
		sp.Image, sp.HideText = b.Clip, true
	} else if sp.Text == "" {
		sp.Text = "Volvemos en un momento"
	}
	return sp
}

// readyClip makes the waiting screen before it is needed. What fails is told when it is played.
func (m *Module) readyClip(ctx context.Context, b Backup) {
	if m.slates != nil {
		_, _ = m.slates.Ensure(ctx, clipSpec(b))
	}
}

// openClip plays the waiting screen over and over: a card, a picture or a video.
func (m *Module) openClip(ctx context.Context, b Backup, emit func([]byte)) error {
	if m.slates == nil {
		return fault{code: codeEncoder, detail: "there is no waiting screen here"}
	}
	clip, err := m.slates.Ensure(ctx, clipSpec(b))
	if err != nil {
		return fault{code: codeEncoder, detail: err.Error()}
	}
	cmd := exec.CommandContext(ctx, m.ffmpeg(), "-hide_banner", "-loglevel", "error", "-re", "-stream_loop", "-1", "-f", "mpegts", "-i", clip.Path,
		"-map", "0", "-c", "copy", "-flush_packets", "1", "-muxdelay", "0", "-muxpreload", "0", "-f", "mpegts", "pipe:1")
	stderr := &tail{max: 4 << 10}
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fault{code: codeFFmpeg, detail: err.Error()}
	}
	var align media.Aligner
	buf := make([]byte, 32<<10)
	for {
		n, err := out.Read(buf)
		if n > 0 {
			align.Write(buf[:n], func(b []byte) { emit(append([]byte(nil), b...)) })
		}
		if err != nil {
			break
		}
	}
	_ = cmd.Wait()
	return fault{code: codeEncoder, detail: lastLine(stderr.String())}
}

// UsesSlate says whether a broadcast has a picture or video of the waiting screens as its backup.
func (m *Module) UsesSlate(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.ContainsFunc(m.st.Broadcasts, func(b Broadcast) bool { return b.Backup.Clip == id })
}

// Check is what a channel carries and how it would go out.
type Check struct {
	Media Media `json:"media"`
	Plan  Plan  `json:"plan"`
}

// check reads a few seconds of a channel.
func (m *Module) check(ctx context.Context, s Source, q Quality) (Check, error) {
	select {
	case m.checking <- struct{}{}:
		defer func() { <-m.checking }()
	case <-ctx.Done():
		return Check{}, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	t := &tap{read: func(ctx context.Context, emit func([]byte)) error { return m.open(ctx, s, emit) }}
	in := newQueue(encodeQueue)
	t.attach(func(b []byte) { in.push(b) })
	go t.run(ctx)
	_, med, err := identify(ctx, m.ffmpeg(), in, 0)
	if err != nil {
		if f, ok := err.(fault); ok && f.code == codeSignal {
			return Check{}, t.why()
		}
		return Check{}, err
	}
	return Check{Media: med, Plan: makePlan(med, q)}, nil
}

// frames keeps the last picture of each broadcast for a few seconds: several people may be looking at the same page.
type frames struct {
	mu   sync.Mutex
	list map[string]*frame
}

type frame struct {
	mu   sync.Mutex
	at   time.Time
	data []byte
}

const frameKept = 4 * time.Second

func (f *frames) of(id string) *frame {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.list == nil {
		f.list = map[string]*frame{}
	}
	if f.list[id] == nil {
		f.list[id] = &frame{}
	}
	return f.list[id]
}

func (f *frames) forget(id string) {
	f.mu.Lock()
	delete(f.list, id)
	f.mu.Unlock()
}

// picture is a small JPEG of what a broadcast sends now; nil when it sends nothing.
func (m *Module) picture(ctx context.Context, id string) []byte {
	m.mu.Lock()
	r := m.runners[id]
	m.mu.Unlock()
	if r == nil {
		return nil
	}
	f := m.frames.of(id)
	f.mu.Lock()
	defer f.mu.Unlock()
	if time.Since(f.at) < frameKept {
		return f.data
	}
	f.data = nil
	if best := r.best(); best != nil {
		f.data = grab(ctx, m.ffmpeg(), best)
	}
	f.at = time.Now()
	return f.data
}

// best is the output with the largest picture of those that are going out.
func (r *runner) best() *fan {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out *fan
	most := -1
	for _, rd := range r.quals {
		rd.mu.Lock()
		if rd.live() && rd.plan != nil && rd.plan.Video.Height > most {
			out, most = rd.fan, rd.plan.Video.Height
		}
		rd.mu.Unlock()
	}
	return out
}

// grab takes the next keyframe of what goes out.
func grab(ctx context.Context, ffmpeg string, from *fan) []byte {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-skip_frame", "nokey", "-probesize", strconv.Itoa(4<<20), "-f", "mpegts", "-i", "pipe:0",
		"-map", "0:v:0", "-frames:v", "1", "-vf", "scale='min(640,iw)':-2", "-q:v", "6", "-c:v", "mjpeg", "-f", "image2pipe", "pipe:1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil
	}
	sub := from.subscribe(nil)
	defer from.leave(sub)
	go func() {
		defer stdin.Close()
		for {
			b, ok := sub.q.pop(ctx)
			if !ok {
				return
			}
			if _, err := stdin.Write(b); err != nil {
				return
			}
		}
	}()
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return out
}
