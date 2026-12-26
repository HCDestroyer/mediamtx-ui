package media

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/bond"
)

// Config holds what inputs and outputs need to know about the host.
type Config struct {
	// FFmpeg is the binary used as protocol adapter.
	FFmpeg string
	// UserAgent is sent to HTTP(S) sources that do not set #ua=; empty uses a browser-like default.
	UserAgent string
	// MediaMTXRTSP is the RTSP base URL of the local MediaMTX, e.g. rtsp://127.0.0.1:8554.
	MediaMTXRTSP string
	// MediaMTXSRTPort is MediaMTX's SRT port (default 8890). The agent publishes into MediaMTX over SRT: FFmpeg cannot
	// publish AAC taken from MPEG-TS over RTSP ("AAC with no global headers"), while SRT carries the transport stream as is.
	MediaMTXSRTPort int
	// MediaMTXUser and MediaMTXPass authenticate against MediaMTX when it asks for credentials.
	MediaMTXUser, MediaMTXPass string
	// DVB gives access to satellite receivers (dvb://); nil when the agent has none.
	DVB DVBSource
	// Descramble makes the descramblers of services that ask for it; nil when the edition has no descramble module.
	Descramble DescramblerFactory
	// Bonding limits how many inputs may come in by several links at once (srtla://); nil is no limit.
	Bonding *bond.Gate
	// Notify receives what happens to each service (input lost, switched, ...) for the history; may be nil.
	Notify func(service, level, msg string)
}

// Input produces transport-stream chunks until the context ends or it fails.
// emit receives chunks that are multiples of 188 bytes; the slice is only valid during the call.
type Input interface {
	Run(ctx context.Context, emit func([]byte)) error
}

// cardInput carries nothing: the service's waiting screen is what its outputs play, always. It is how the operator
// builds a channel of its own (news of the service, how to pay) without a source.
type cardInput struct{}

func (cardInput) Run(ctx context.Context, _ func([]byte)) error {
	<-ctx.Done()
	return nil
}

// Output consumes transport-stream batches until the context ends, the channel closes or it fails.
type Output interface {
	Run(ctx context.Context, in <-chan []byte) error
}

// mediaMTXURL turns mediamtx://path into the RTSP URL of the local MediaMTX.
func (c Config) mediaMTXURL(path string) (string, error) {
	if c.MediaMTXRTSP == "" {
		return "", fmt.Errorf("mediamtx:// needs the agent to know where MediaMTX listens (-mediamtx-rtsp)")
	}
	u, err := url.Parse(c.MediaMTXRTSP)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid MediaMTX RTSP address %q", c.MediaMTXRTSP)
	}
	if c.MediaMTXUser != "" {
		u.User = url.UserPassword(c.MediaMTXUser, c.MediaMTXPass)
	}
	u.Path = "/" + strings.TrimPrefix(path, "/")
	return u.String(), nil
}

// mediaMTXPublishURL turns mediamtx://path into the SRT URL that publishes into the local MediaMTX.
func (c Config) mediaMTXPublishURL(path string) (string, error) {
	if c.MediaMTXRTSP == "" {
		return "", fmt.Errorf("mediamtx:// needs the agent to know where MediaMTX listens (-mediamtx-rtsp)")
	}
	u, err := url.Parse(c.MediaMTXRTSP)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("invalid MediaMTX RTSP address %q", c.MediaMTXRTSP)
	}
	port := c.MediaMTXSRTPort
	if port == 0 {
		port = 8890
	}
	streamID := "publish:" + strings.TrimPrefix(path, "/")
	if c.MediaMTXUser != "" {
		streamID += ":" + c.MediaMTXUser + ":" + c.MediaMTXPass
	}
	// FFmpeg hands the query value to the SRT library as is: it does not decode percent escapes, so the stream id
	// must be written raw, and characters that would end the value cannot be used in it.
	if strings.ContainsAny(streamID, "&#?% \t\r\n") {
		return "", fmt.Errorf("the MediaMTX path or credentials contain characters that cannot go in an SRT stream id (& # ? %% or spaces)")
	}
	// pkt_size is 7 transport-stream packets: the size of the batches the agent produces.
	return fmt.Sprintf("srt://%s?pkt_size=1316&streamid=%s", net.JoinHostPort(u.Hostname(), strconv.Itoa(port)), streamID), nil
}

// NewInput builds the input for an address. The scheme decides how it is read:
//
//	udp://, rtp://      sockets, handled natively
//	http://…, https://  MPEG-TS over HTTP, natively; an .m3u8 playlist through the agent's HLS reader (#native=0 for FFmpeg)
//	file://             a .ts file played in a loop at a given rate (tests and demos)
//	dvb://<receiver>    a satellite receiver configured under Satélite (the whole transponder; use #pnr= to pick a program)
//	mediamtx://<path>   a MediaMTX path, read over RTSP through FFmpeg: MediaMTX pulls any protocol
//	srt://             native SRT (caller or listener, encryption, latency); #engine=ffmpeg keeps the FFmpeg path
//	srtla://:port      native SRT that a sender spreads over several network links at once (see package bond)
//	rtmp://:port/app/key  native: an app or OBS publishes here, if it knows the key
//	rtsp://, rtmp://, rtsps://…  read through FFmpeg
//	card://<name>       no signal at all: a channel the operator builds from its waiting screen (card, picture or video)
func NewInput(a addr.Address, cfg Config) (Input, error) {
	switch a.Scheme {
	case "card":
		return cardInput{}, nil
	case "udp", "rtp":
		return newUDPInput(a)
	case "http", "https":
		if strings.Contains(strings.ToLower(a.Rest), ".m3u8") {
			in, err := newFFmpegInput(a.WithoutOptions(), cfg)
			if fi, ok := in.(*ffmpegInput); ok {
				if ua := a.Options["ua"]; ua != "" {
					fi.userAgent = ua
				}
				o, err := parseHTTPOpts(a)
				if err != nil {
					return nil, err
				}
				if err := ValidateVariant(a.Options["variant"]); err != nil {
					return nil, err
				}
				fi.opts, fi.variant = o, a.Options["variant"]
				native := a.Options["native"]
				if err := ValidateNative(native); err != nil {
					return nil, err
				}
				if native != "0" {
					return newNativeHLSInput(fi, native == "strict"), nil
				}
			}
			return in, err
		}
		return newHTTPInput(a)
	case "file":
		return newFileInput(a)
	case "dvb":
		return newDVBInput(a, cfg)
	case "mediamtx":
		u, err := cfg.mediaMTXURL(a.Rest)
		if err != nil {
			return nil, err
		}
		return newFFmpegInput(u, cfg)
	case "srt":
		if a.Options["engine"] == "ffmpeg" {
			return newFFmpegInput(a.WithoutOptions(), cfg)
		}
		return newSRTInput(a)
	case "srtla":
		return newBondedInput(a, cfg.Bonding)
	case "rtmp":
		if rtmpWaits(a) {
			return newRTMPInput(a)
		}
		return newFFmpegInput(a.WithoutOptions(), cfg)
	case "rtsp", "rtsps", "rtmps":
		return newFFmpegInput(a.WithoutOptions(), cfg)
	}
	return nil, fmt.Errorf("unsupported input type %q", a.Scheme)
}

// NewOutput builds the output for an address:
//
//	udp://, rtp://     sockets, handled natively (options: ttl, pkt)
//	http://ip:port/path serves the stream as video/mp2t to every GET (Astra-style HTTP output; no authentication)
//	file://            writes the stream to a file (diagnostics)
//	mediamtx://<path>  publishes into a MediaMTX path over SRT through FFmpeg; MediaMTX then offers it as
//	                   RTSP, RTMP, SRT, HLS and WebRTC, and can forward it to other servers
//	srt://             native SRT; as listener it serves any number of receivers
//	srtla://           native SRT that leaves by several of the server's interfaces at once (see package uplink)
//	rtmp://, rtmps://, rtsp://  published through FFmpeg
func NewOutput(a addr.Address, cfg Config) (Output, error) {
	switch a.Scheme {
	case "udp", "rtp":
		return newUDPOutput(a)
	case "http":
		return newHTTPOutput(a)
	case "file":
		return newFileOutput(a)
	case "mediamtx":
		u, err := cfg.mediaMTXPublishURL(a.Rest)
		if err != nil {
			return nil, err
		}
		return newFFmpegOutput(u, "mpegts", cfg)
	case "rtmp", "rtmps":
		return newFFmpegOutput(a.WithoutOptions(), "flv", cfg)
	case "srt":
		if a.Options["engine"] == "ffmpeg" {
			return newFFmpegOutput(a.WithoutOptions(), "mpegts", cfg)
		}
		return newSRTOutput(a)
	case "srtla":
		return newBondedOutput(a)
	case "rtsp", "rtsps":
		return newFFmpegOutput(a.WithoutOptions(), "rtsp", cfg)
	}
	return nil, fmt.Errorf("unsupported output type %q", a.Scheme)
}
