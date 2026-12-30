// Package app is the nodo-agent program shared by every edition: it runs transport-stream services on a host
// (inputs with backup, a stabilizer that keeps PIDs and tables fixed, and outputs) and serves the API the Nodo panel
// drives. An edition (agent/cmd/...) is a main package that imports the modules it carries and calls Main.
package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"nodo/agent/internal/api"
	"nodo/agent/internal/audit"
	"nodo/agent/internal/auth"
	"nodo/agent/internal/binaries"
	"nodo/agent/internal/host"
	"nodo/agent/internal/media"
	"nodo/agent/internal/module"
	"nodo/agent/internal/mtxconf"
	"nodo/agent/internal/play"
	"nodo/agent/internal/preview"
	"nodo/agent/internal/service"
	"nodo/agent/internal/slate"
	"nodo/agent/internal/store"
	"nodo/agent/internal/supervisor"
	"nodo/agent/internal/ts"
	"nodo/agent/internal/tunnel"
	"nodo/agent/internal/videos"
	"nodo/agent/internal/web"
)

// mtxSeed is the additional MediaMTX configuration of a fresh install.
const mtxSeed = `# Managed by Nodo: edit it from the panel (Configuración). Your own mediamtx.yml is optional.
api: yes
apiAddress: 127.0.0.1:9997

# Like MediaMTX's own default: any path name may be published to or read from.
paths:
  all_others:
`

// Edition names a build of the agent.
type Edition struct {
	// Name is "full", "site"...: /api/v1/info reports it and updates download the same edition.
	Name string
	// Version is set at build time in the edition's main package (-ldflags "-X main.version=1.2.3").
	Version string
	// NoMediaMTX is an edition that runs without MediaMTX (the «Servicio» one): no RTSP base and no gateway by
	// default, and the installer does not download it.
	NoMediaMTX bool
}

var (
	version = "0.1.0-dev"
	edition = Edition{Name: "full"}
)

// assetPrefix is the name of this edition's release tarballs: nodo-agent for the full edition, nodo-agent-<name>
// for the others. The binary inside is always called nodo-agent.
func assetPrefix() string {
	if edition.Name == "" || edition.Name == "full" {
		return "nodo-agent"
	}
	return "nodo-agent-" + edition.Name
}

// Main runs the agent with the modules the edition's main package imported.
func Main(ed Edition) {
	if ed.Version != "" {
		version = ed.Version
	}
	if ed.Name != "" {
		edition = ed
	}
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		os.Exit(runCommand(os.Args[1], os.Args[2:]))
	}
	mtxRTSPDefault, mtxAPIDefault := "rtsp://127.0.0.1:8554", "http://127.0.0.1:9997"
	if edition.NoMediaMTX {
		mtxRTSPDefault, mtxAPIDefault = "", ""
	}
	var (
		listen    = flag.String("listen", "127.0.0.1:9980", "address of the web panel and API; bind to a LAN or VPN address only behind a firewall")
		dataDir   = flag.String("data", "./data", "directory for services.json and the token")
		ffmpeg    = flag.String("ffmpeg", "ffmpeg", "FFmpeg binary used as protocol adapter")
		userAgent = flag.String("user-agent", os.Getenv("NODO_USER_AGENT"), "User-Agent sent to HTTP(S)/HLS sources (a #ua= address option wins; empty = browser-like default)")
		rtsp      = flag.String("mediamtx-rtsp", mtxRTSPDefault, "RTSP base URL of the local MediaMTX; mediamtx:// addresses of services read and publish through it (empty disables them)")
		mtxSRT    = flag.Int("mediamtx-srt-port", 8890, "MediaMTX's SRT port: services publish into MediaMTX over SRT")
		mtxUser   = flag.String("mediamtx-user", "", "MediaMTX user with publish and read permissions")
		origins   = flag.String("allow-origin", "*", "comma-separated origins allowed by CORS")
		certFile  = flag.String("tls-cert", "", "TLS certificate for the API (with -tls-key)")
		keyFile   = flag.String("tls-key", "", "TLS key for the API")
		mtxConf   = flag.String("mediamtx-conf", "", "path of your own mediamtx.yml (optional, read only); the agent merges its additional file on top of it")
		mtxBin    = flag.String("mediamtx-bin", "", "mediamtx binary used to validate configurations before applying them (--validate-conf)")
		mtxAPI    = flag.String("mediamtx-api", mtxAPIDefault, "where MediaMTX's Control API listens; the agent forwards /mediamtx/v3/... to it for the panel (empty disables the gateway)")
		mtxMirror = flag.String("mediamtx-release-url", "", "base URL that serves MediaMTX releases (default: the official GitHub project); for a mirror or an offline network")
		showVer   = flag.Bool("version", false, "print the version and exit")
	)
	flag.Usage = func() {
		usage(os.Stderr)
		fmt.Fprintln(os.Stderr, "\nFlags (to run the agent):")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 0 { // "nodo-agent -data x foo": a stray word must not start the agent silently
		fmt.Fprintf(os.Stderr, "unknown argument %q\n\n", flag.Arg(0))
		usage(os.Stderr)
		os.Exit(2)
	}
	if *showVer {
		fmt.Println(version)
		return
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if dir, err := filepath.Abs(*dataDir); err == nil {
		*dataDir = dir // FFmpeg works in other folders, and is given files of this one
	}
	if err := media.ValidateUserAgent(*userAgent); err != nil {
		log.Error("invalid -user-agent", "error", err)
		os.Exit(2)
	}
	if err := run(log, runOptions{listen: *listen, dataDir: *dataDir, ffmpeg: *ffmpeg, userAgent: *userAgent, rtsp: *rtsp, mtxUser: *mtxUser, origins: *origins, certFile: *certFile, keyFile: *keyFile, mtxConf: *mtxConf, mtxBin: *mtxBin, mtxMirror: *mtxMirror, mtxAPI: *mtxAPI, mtxSRT: *mtxSRT}); err != nil {
		log.Error("agent stopped", "error", err)
		os.Exit(1)
	}
}

type runOptions struct {
	listen, dataDir, ffmpeg, rtsp, mtxUser, origins, certFile, keyFile, userAgent string
	mtxConf, mtxBin, mtxMirror, mtxAPI                                            string
	mtxSRT                                                                        int
}

func run(log *slog.Logger, o runOptions) error {
	listen, dataDir, ffmpeg, rtsp, mtxUser, origins, certFile, keyFile := o.listen, o.dataDir, o.ffmpeg, o.rtsp, o.mtxUser, o.origins, o.certFile, o.keyFile
	st, err := store.Open(dataDir)
	if err != nil {
		return err
	}
	token, err := loadToken(dataDir, log)
	if err != nil {
		return err
	}
	accounts, err := auth.Open(dataDir)
	if err != nil {
		return err
	}
	if !accounts.HasAccounts() {
		log.Warn("no panel account yet: open the panel and create it with the API token, or run: nodo-agent passwd <user>", "data", dataDir)
	}

	// MediaMTX versions managed by the agent.
	bins := binaries.New(filepath.Join(dataDir, "bin", "mediamtx"), binaries.Options{BaseURL: o.mtxMirror})

	// The additional MediaMTX configuration is always on: the operator's own mediamtx.yml is optional. Changes are
	// validated with `mediamtx --validate-conf` when a binary is known (the -mediamtx-bin flag, else the installed one).
	validatorBin := func() string {
		if o.mtxBin != "" {
			return o.mtxBin
		}
		return bins.CurrentBinary()
	}
	mtx, err := mtxconf.New(mtxconf.Paths{
		Base:    o.mtxConf,
		Overlay: filepath.Join(dataDir, "mediamtx", "overlay.yml"),
		Out:     filepath.Join(dataDir, "mediamtx", "mediamtx.yml"),
	}, func(path string) error {
		bin := validatorBin()
		if bin == "" {
			return nil // nothing to validate with yet: the structural checks already ran
		}
		return mtxconf.MediaMTXValidator(bin)(path)
	})
	if err != nil {
		return err
	}
	mtx.SetAvailability(func() bool { return validatorBin() != "" })
	defer mtx.Flush() // a change still waiting for its turn must not be lost on shutdown
	// A fresh install gets an API that only listens on localhost: the agent's gateway is how the panel reaches it.
	// An edition without MediaMTX writes no configuration for it.
	if !edition.NoMediaMTX {
		if err := mtx.Seed(mtxSeed); err != nil {
			return err
		}
		if err := mtx.Regenerate(); err != nil {
			// A broken base must not stop the agent: the previous generated file stays in place.
			log.Warn("could not regenerate the MediaMTX configuration", "error", err)
		} else {
			log.Info("MediaMTX configuration generated", "file", mtx.OutPath())
		}
	}

	supCtx, stopSup := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSup()
	sup := supervisor.New(supCtx, supervisor.Config{
		Binary:    bins.CurrentBinary,
		Args:      func() []string { return []string{mtx.OutPath()} },
		Dir:       filepath.Join(dataDir, "mediamtx"),
		StatePath: filepath.Join(dataDir, "mediamtx", "supervisor.json"),
		Log:       log,
	})
	sup.Restore()
	defer sup.Close()

	gatewayURL, err := api.NewGatewayURL(o.mtxAPI)
	if err != nil {
		return fmt.Errorf("-mediamtx-api: %w", err)
	}
	playStore, err := play.OpenStore(dataDir)
	if err != nil {
		return err
	}

	// Host monitor: tool detection spawns processes, so it is cached; encoders are listed once, in the background.
	var (
		toolMu    sync.Mutex
		toolAt    time.Time
		toolCache []host.ToolPresence
		encoders  []string
		encMu     sync.Mutex
	)
	// System settings chosen in the panel (CPU governor, rp_filter, UDP buffers) go back to their defaults on reboot.
	for id, err := range host.Reapply("/", dataDir) {
		log.Warn("could not apply a system setting chosen in the panel", "setting", id, "error", err)
	}
	monitor := host.NewMonitor("/", 2*time.Second, func() []host.ToolPresence {
		toolMu.Lock()
		defer toolMu.Unlock()
		if time.Since(toolAt) > 30*time.Second {
			toolCache = toolCache[:0]
			for _, t := range binaries.Tools(ffmpeg) {
				toolCache = append(toolCache, host.ToolPresence{ID: t.ID, Found: t.Found})
			}
			toolAt = time.Now()
		}
		return append([]host.ToolPresence(nil), toolCache...)
	}, func() []string {
		encMu.Lock()
		defer encMu.Unlock()
		return encoders
	})
	go func() {
		list := host.Encoders(ffmpeg)
		encMu.Lock()
		encoders = list
		encMu.Unlock()
	}()
	monitor.WatchDisk(dataDir)
	go monitor.Run(supCtx)

	cfg := media.Config{FFmpeg: ffmpeg, UserAgent: o.userAgent, MediaMTXRTSP: rtsp, MediaMTXSRTPort: o.mtxSRT, MediaMTXUser: mtxUser, MediaMTXPass: os.Getenv("NODO_MEDIAMTX_PASS")}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	history, err := audit.Open(dataDir)
	if err != nil {
		return err
	}
	defer history.Close() // after the modules close: they may write to it while closing

	// The edition's modules plug into the host before the services are built (dvb:// inputs, descrambling).
	mods := module.All()
	slates, err := slate.Open(dataDir, ffmpeg)
	if err != nil {
		return err
	}
	host := &module.Host{Ctx: ctx, Log: log, DataDir: dataDir, Media: &cfg, Audit: history, Edition: edition.Name, Slates: slates, People: accounts}
	for _, m := range mods {
		if err := m.Setup(host); err != nil {
			return fmt.Errorf("module %s: %w", m.Name(), err)
		}
		if c, ok := m.(module.Closer); ok {
			defer c.Close()
		}
	}
	loops, err := videos.Open(ctx, dataDir, ffmpeg, log)
	if err != nil {
		return err
	}
	defer loops.Close()
	log.Info("edition", "name", edition.Name, "modules", strings.Join(module.Names(mods), ","))

	history.Add(audit.Entry{Kind: audit.KindSystem, Action: "agent.start", Message: "agent started, version " + version})
	cfg.Notify = func(id, level, msg string) {
		history.Add(audit.Entry{Kind: audit.KindService, Level: level, Service: id, Message: msg})
	}
	mgr := service.NewManager(ctx, cfg, log, st)
	mgr.SetSlates(slates)
	tunnelDB, err := tunnel.OpenDB(dataDir)
	if err != nil {
		return err
	}
	defer tunnelDB.Close()
	tunnels, err := tunnel.New(tunnelDB, tunnel.System{})
	if err != nil {
		return err
	}
	defer tunnels.Close()
	if err := tunnels.Restore(); err != nil {
		log.Warn("WireGuard tunnel not restored (see Túneles in the panel)", "error", err)
	}
	// Consumption charts: a tunnel server records itself and its sites, a joined node reports to its server.
	go tunnels.RunMetrics(supCtx, func() tunnel.HostReport {
		v := monitor.View()
		rx, tx := v.PhysicalRates()
		return tunnel.HostReport{CPU: min(100, max(0, v.CPUUsage)), MemTotalKB: v.Memory.TotalKB, MemUsedKB: max(0, v.Memory.TotalKB-v.Memory.AvailableKB),
			RxBps: rx, TxBps: tx, Version: version}
	})
	playHandler := play.NewHandler(playStore, mgr)
	previewMgr := preview.New(ffmpeg, preview.FromManager(mgr), filepath.Join(dataDir, "preview"), preview.Options{})
	defer previewMgr.Close()
	saved, err := st.Load()
	if err != nil {
		return err
	}
	mgr.Restore(saved)
	log.Info("services loaded", "count", len(saved))
	streams := moduleStreams{mgr: mgr, play: playHandler}
	for _, m := range mods {
		if s, ok := m.(module.Starter); ok {
			if err := s.Start(streams); err != nil {
				return fmt.Errorf("module %s: %w", m.Name(), err)
			}
		}
	}

	info := api.Info{Version: version, FFmpeg: ffmpegVersion(ffmpeg), MediaMTX: rtsp != "", StartedAt: time.Now().Unix(), Edition: edition.Name}
	if info.FFmpeg == "" {
		log.Warn("FFmpeg not found: only udp://, rtp://, http:// MPEG-TS and file:// addresses will work", "ffmpeg", ffmpeg)
	}
	srv := &http.Server{
		Addr: listen,
		Handler: api.New(api.Config{Token: token, AllowOrigins: splitList(origins), Info: info, Panel: web.Handler(edition.Name), Accounts: accounts, MediaMTX: mtx, Binaries: bins, Supervisor: sup, FFmpeg: ffmpeg, Host: monitor, Play: playHandler, PlayStore: playStore, Preview: previewMgr, Modules: mods, Audit: history, DataDir: dataDir, Slate: slates, Videos: loops, Tunnels: tunnels,
			MediaMTXAPI: gatewayURL, MediaMTXAPIUser: os.Getenv("NODO_MEDIAMTX_API_USER"), MediaMTXAPIPass: os.Getenv("NODO_MEDIAMTX_API_PASS")}, mgr),
		ReadHeaderTimeout: 10 * time.Second,
		// No WriteTimeout: /play streams for hours (it sets a deadline per write instead).
		IdleTimeout:    2 * time.Minute,
		MaxHeaderBytes: 1 << 16,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("API listening", "address", listen, "tls", certFile != "")
		if certFile != "" {
			errc <- srv.ListenAndServeTLS(certFile, keyFile)
		} else {
			errc <- srv.ListenAndServe()
		}
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	mgr.StopAll()
	return nil
}

// loadToken reads the API token from NODO_TOKEN or <data>/token, creating a random one on first run.
// The value is never logged: only the file that holds it.
func loadToken(dir string, log *slog.Logger) (string, error) {
	if t := strings.TrimSpace(os.Getenv("NODO_TOKEN")); t != "" {
		return t, nil
	}
	path := filepath.Join(dir, "token")
	if data, err := os.ReadFile(path); err == nil {
		if t := strings.TrimSpace(string(data)); t != "" {
			return t, nil
		}
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw)
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		return "", err
	}
	log.Info("created an API token", "file", path)
	return token, nil
}

func ffmpegVersion(bin string) string {
	out, err := exec.Command(bin, "-version").Output()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(line)
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// moduleStreams hands the services and the HTTP streaming to the modules that serve viewers.
type moduleStreams struct {
	mgr  *service.Manager
	play *play.Handler
}

func (s moduleStreams) Channels() []module.Channel {
	entries := s.mgr.PlayEntries()
	out := make([]module.Channel, 0, len(entries))
	for _, e := range entries {
		out = append(out, module.Channel{ID: e.ID, Name: e.Name, Number: e.Number, Running: e.Running, Hidden: e.Hidden, Audio: e.Audio, Subtitles: e.Subtitles})
	}
	return out
}

func (s moduleStreams) NowNext(id string) (now, next *module.Programme) {
	g := s.mgr.Guide(id)
	conv := func(e *ts.Event) *module.Programme {
		if e == nil || e.Name == "" {
			return nil
		}
		return &module.Programme{Title: e.Name, Description: e.Text, Lang: e.Lang, Start: e.Start, Duration: e.Duration}
	}
	return conv(g.Now), conv(g.Next)
}

func (s moduleStreams) Signals() map[string]bool {
	out := map[string]bool{}
	for _, v := range s.mgr.List() {
		if v.Status.State != "running" {
			continue
		}
		up := false
		for _, in := range v.Status.Inputs {
			up = up || in.Up
		}
		out[v.Service.ID] = up
	}
	return out
}

func (s moduleStreams) Schedule(id string) []module.Programme {
	evs := s.mgr.Schedule(id)
	out := make([]module.Programme, 0, len(evs))
	for _, e := range evs {
		out = append(out, module.Programme{Title: e.Name, Description: e.Text, Lang: e.Lang, Start: e.Start, Duration: e.Duration})
	}
	return out
}

func (s moduleStreams) OpenTS(id string) (<-chan []byte, func(), error) {
	sub, err := s.mgr.Subscribe(id)
	if err != nil {
		return nil, nil, err
	}
	return sub.Data, sub.Close, nil
}

func (s moduleStreams) ServeTS(w http.ResponseWriter, r *http.Request, id, user string) {
	s.play.ServeTS(w, r, id, user)
}

func (s moduleStreams) ServeHLS(w http.ResponseWriter, r *http.Request, name, user, query string) {
	s.play.ServeHLS(w, r, name, user, query)
}

func (s moduleStreams) Outputs(id string) ([]string, error) {
	v, err := s.mgr.Get(id)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(v.Service.Outputs))
	for _, o := range v.Service.Outputs {
		out = append(out, o.URL)
	}
	return out, nil
}

func (s moduleStreams) Inputs(id string) []string {
	v, err := s.mgr.Get(id)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(v.Service.Inputs))
	for _, in := range v.Service.Inputs {
		out = append(out, in.URL)
	}
	return out
}

func (s moduleStreams) SetOutputs(id string, urls []string, lcn int) error {
	v, err := s.mgr.Get(id)
	if err != nil {
		return err
	}
	svc := v.Service
	svc.Outputs = make([]service.Output, 0, len(urls))
	for _, u := range urls {
		svc.Outputs = append(svc.Outputs, service.Output{URL: u})
	}
	if lcn >= 0 {
		svc.Profile.LCN = uint16(lcn)
	}
	_, err = s.mgr.Update(svc)
	return err
}

func (s moduleStreams) LCN(id string) int {
	v, err := s.mgr.Get(id)
	if err != nil {
		return 0
	}
	return int(v.Service.Profile.LCN)
}

func (s moduleStreams) ServiceID(id string) int {
	v, err := s.mgr.Get(id)
	if err != nil {
		return 0
	}
	return int(v.Service.Profile.ServiceID)
}
