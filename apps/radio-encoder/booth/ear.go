package booth

import (
	"nodo/radioenc/capture"
	"nodo/radioenc/playout"
)

// The announcer's own voice in the headphones: straight from the microphone, so it does not wait for the mix, and
// alone. When the monitor of the air already plays it (KeepOnMic) this one is quiet: twice, a little apart, sounds
// like an echo.

// earStatus is how that is going.
type earStatus struct {
	Name  string `json:"name,omitempty"`
	Error string `json:"error,omitempty"`
	// Air: it is heard in the monitor of the air.
	Air bool `json:"air,omitempty"`
}

type micView struct {
	playout.MicStatus
	Ear earStatus `json:"ear"`
}

func (b *Booth) micView(p *playout.Player) micView {
	v := micView{MicStatus: p.Mic()}
	if v.Listen {
		st := b.ear.status()
		v.Ear = earStatus{Name: st.Name, Error: st.Error, Air: b.airHasVoice(p)}
	}
	return v
}

func (b *Booth) airHasVoice(p *playout.Player) bool {
	st := b.mon.status()
	return st.On && st.KeepOnMic && b.hearsAuto.Load() && p.MicOn()
}

// listenMic takes the voice as it comes, and nil when the microphone closes.
func (b *Booth) listenMic(p *playout.Player) func([]float32) {
	return func(voice []float32) {
		s := p.MicSettings()
		on := voice != nil && s.Listen && !b.airHasVoice(p)
		b.ear.apply(MonitorSettings{On: on, Device: s.ListenDevice, KeepOnMic: true})
		if !on {
			return
		}
		out := make([]float32, len(voice))
		for i, v := range voice {
			out[i] = max(-1, min(1, v*float32(s.ListenVolume/100)))
		}
		b.ear.feed(out, capture.Format{Rate: playout.Rate, Channels: playout.Channels})
	}
}
