// Command nodo-enlace sends the stream of a program on this computer (OBS, vMix…) to a Nodo by all the networks the
// computer has at once: Wi-Fi, a cable, a phone's data, a satellite antenna.
//
//	nodo-enlace                    open its window (Windows), or its page in a browser
//	nodo-enlace serve              only its page, for a browser of this computer
//	nodo-enlace run -to srtla://…  without a page: for a small computer that is always sending
//	nodo-enlace networks           list the networks
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"nodo/agent/uplink"
	"nodo/enlace/link"
	"nodo/enlace/web"
)

var version = "dev"

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		window()
		return
	}
	attachConsole()
	switch args[0] {
	case "window":
		window()
	case "serve":
		serve(args[1:])
	case "run":
		run(args[1:])
	case "networks":
		networks()
	case "version":
		fmt.Println(version)
	default:
		fmt.Fprintln(os.Stderr, "usage: nodo-enlace [window | serve | run -to srtla://… | networks | version]")
		os.Exit(2)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "nodo-enlace:", err)
	os.Exit(1)
}

func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "NodoEnlace", "enlace.json")
}

func serve(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	settings := fs.String("settings", settingsPath(), "the settings file")
	at := fs.String("listen", "127.0.0.1:0", "address of the page (only this computer can open it)")
	_ = fs.Parse(args)
	a, err := link.Open(*settings, version)
	if err != nil {
		fail(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	ln, err := net.Listen("tcp", *at)
	if err != nil {
		fail(err)
	}
	a.Start(ctx)
	defer a.Close()
	s := link.NewServer(a, web.UI())
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	defer context.AfterFunc(ctx, func() { srv.Close() })()
	fmt.Println(s.Enter(ln.Addr().String()))
	_ = srv.Serve(ln)
}

func networks() {
	all, err := uplink.Interfaces()
	if err != nil {
		fail(err)
	}
	for _, i := range all {
		note := ""
		if i.Virtual {
			note = "virtual"
		} else if !i.Gateway {
			note = "no way out"
		}
		fmt.Printf("%-24s %-7s %-16s %s\n", i.ID, i.Kind, i.IP, note)
	}
}

func run(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	to := fs.String("to", "", "the address of the reception: srtla://host:port?…")
	at := fs.String("listen", "127.0.0.1:9710", "where the program sends its SRT")
	by := fs.String("by", "", "the networks to use, separated by commas (default: every one with a way out)")
	mirror := fs.Bool("mirror", false, "send everything by every network")
	_ = fs.Parse(args)
	t, err := link.ParseAddress(*to)
	if err != nil {
		fail(err)
	}
	s, err := uplink.Listen(uplink.Config{Server: t.Server, Listen: *at, Mirror: *mirror, Latency: time.Duration(t.Latency) * time.Millisecond})
	if err != nil {
		fail(err)
	}
	refresh := func() {
		all, err := uplink.Interfaces()
		if err != nil {
			return
		}
		var out []uplink.Path
		for _, i := range all {
			if *by == "" && i.Gateway && !i.Virtual || strings.Contains(","+*by+",", ","+i.ID+",") {
				out = append(out, i.Path(uplink.UseNormal))
			}
		}
		s.SetPaths(out)
	}
	refresh()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			time.Sleep(2 * time.Second)
			refresh()
			st := s.Status()
			line := fmt.Sprintf("%.1f Mbit/s", st.Mbps)
			for _, l := range st.Links {
				line += fmt.Sprintf(" | %s %s %.1f Mbit/s %.0f ms %.1f%%", l.Name, l.State, l.Mbps, l.RTTMs, l.LossPct)
			}
			fmt.Println(time.Now().Format("05.0"), line)
		}
	}()
	if err := s.Run(ctx); err != nil {
		fail(err)
	}
}
