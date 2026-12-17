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
	if len(os.Args) > 1 && os.Args[1] == "version" { // not a flag, but the first thing people type
		fmt.Println(version)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "init" {
		if err := runInit(os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "init:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "uninstall" {
		if err := runUninstall(os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "uninstall:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "update" {
		if err := runUpdate(os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "update:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "rollback" {
		if err := runRollback(os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "rollback:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "mediamtx" {
		if err := runMediaMTX(os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "mediamtx:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "passwd" {
		if err := runPasswd(os.Args[2:], os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "passwd:", err)
			os.Exit(1)
		}
		return
	}
	var (
		listen    = flag.String("listen", "127.0.0.1:9980", "address of the web panel and API; bind to a LAN or VPN address only behind a firewall")
		dataDir   = flag.String("data", "./data", "directory for services.json and the token")
		ffmpeg    = flag.String("ffmpeg", "ffmpeg", "FFmpeg binary used as protocol adapter")
		userAgent = flag.String("user-agent", os.Getenv("NODO_USER_AGENT"), "User-Agent sent to HTTP(S)/HLS sources (a #ua= address option wins; empty = browser-like default)")
		rtsp      = flag.String("mediamtx-rtsp", "rtsp://127.0.0.1:8554", "RTSP base URL of the local MediaMTX; mediamtx:// addresses of services read and publish through it (empty disables them)")
		mtxSRT    = flag.Int("mediamtx-srt-port", 8890, "MediaMTX's SRT port: services publish into MediaMTX over SRT")
		mtxUser   = flag.String("mediamtx-user", "", "MediaMTX user with publish and read permissions")
		origins   = flag.String("allow-origin", "*", "comma-separated origins allowed by CORS")
		certFile  = flag.String("tls-cert", "", "TLS certificate for the API (with -tls-key)")
		keyFile   = flag.String("tls-key", "", "TLS key for the API")
		mtxConf   = flag.String("mediamtx-conf", "", "path of your own mediamtx.yml (optional, read only); the agent merges its additional file on top of it")
		mtxBin    = flag.String("mediamtx-bin", "", "mediamtx binary used to validate configurations before applying them (--validate-conf)")
		mtxAPI    = flag.String("mediamtx-api", "http://127.0.0.1:9997", "where MediaMTX's Control API listens; the agent forwards /mediamtx/v3/... to it for the panel (empty disables the gateway)")
		mtxMirror = flag.String("mediamtx-release-url", "", "base URL that serves MediaMTX releases (default: the official GitHub project); for a mirror or an offline network")
		showVer   = flag.Bool("version", false, "print the version and exit")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage:\n  nodo-agent [flags]            run the agent\n  nodo-agent init [port] [name] register it as a systemd service (see init -h)\n  nodo-agent passwd <user>      create a panel account or reset its password (-no2fa: turn two-factor off)\n  nodo-agent mediamtx ...       install and select MediaMTX versions (see mediamtx -h)\n  nodo-agent version            print the version\n  nodo-agent update [-check]    update to the latest release and restart the service\n  nodo-agent uninstall [name]   remove the systemd service (keeps your data)\n\nFlags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVer {
		fmt.Println(version)
		return
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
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
	if err := mtx.Seed(mtxSeed); err != nil {
		return err
	}
	if err := mtx.Regenerate(); err != nil {
		// A broken base must not stop the agent: the previous generated file stays in place.
		log.Warn("could not regenerate the MediaMTX configuration", "error", err)
	} else {
		log.Info("MediaMTX configuration generated", "file", mtx.OutPath())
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

	// The edition's modules plug into the host before the services are built (dvb:// inputs, descrambling).
	mods := module.All()
	host := &module.Host{Ctx: ctx, Log: log, DataDir: dataDir, Media: &cfg}
	for _, m := range mods {
		if err := m.Setup(host); err != nil {
			return fmt.Errorf("module %s: %w", m.Name(), err)
		}
		if c, ok := m.(module.Closer); ok {
			defer c.Close()
		}
	}
	log.Info("edition", "name", edition.Name, "modules", strings.Join(module.Names(mods), ","))

	history, err := audit.Open(dataDir)
	if err != nil {
		return err
	}
	defer history.Close()
	history.Add(audit.Entry{Kind: audit.KindSystem, Action: "agent.start", Message: "agent started, version " + version})
	cfg.Notify = func(id, level, msg string) {
		history.Add(audit.Entry{Kind: audit.KindService, Level: level, Service: id, Message: msg})
	}
	mgr := service.NewManager(ctx, cfg, log, st)
	slates, err := slate.Open(dataDir, ffmpeg)
	if err != nil {
		return err
	}
	mgr.SetSlates(slates)
	playHandler := play.NewHandler(playStore, mgr)
	previewMgr := preview.New(ffmpeg, preview.FromManager(mgr), filepath.Join(dataDir, "preview"), preview.Options{})
	defer previewMgr.Close()
	saved, err := st.Load()
	if err != nil {
		return err
	}
	mgr.Restore(saved)
	log.Info("services loaded", "count", len(saved))

	info := api.Info{Version: version, FFmpeg: ffmpegVersion(ffmpeg), MediaMTX: rtsp != "", StartedAt: time.Now().Unix(), Edition: edition.Name}
	if info.FFmpeg == "" {
		log.Warn("FFmpeg not found: only udp://, rtp://, http:// MPEG-TS and file:// addresses will work", "ffmpeg", ffmpeg)
	}
	srv := &http.Server{
		Addr: listen,
		Handler: api.New(api.Config{Token: token, AllowOrigins: splitList(origins), Info: info, Panel: web.Handler(), Accounts: accounts, MediaMTX: mtx, Binaries: bins, Supervisor: sup, FFmpeg: ffmpeg, Host: monitor, Play: playHandler, PlayStore: playStore, Preview: previewMgr, Modules: mods, Audit: history, DataDir: dataDir, Slate: slates,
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
