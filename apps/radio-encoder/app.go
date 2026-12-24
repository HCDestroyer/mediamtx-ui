package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"nodo/radioenc/booth"
	"nodo/radioenc/web"
)

// windowSettings is where the window keeps its settings: %APPDATA%\NodoRadio\cabina.json.
func windowSettings() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "NodoRadio", "cabina.json")
}

// serve runs the cloud booth: the same interface in a browser, behind a password.
func serve(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:8095", "address to serve on (put HTTPS in front when it is not 127.0.0.1)")
	settings := fs.String("settings", "nodo-cabina.json", "the settings file")
	ffmpeg := fs.String("ffmpeg", "", "FFmpeg program (default: next to this program, else on the PATH)")
	remote := fs.Bool("remote", false, "also take the phones of the remote control, for a computer of the station without its window")
	_ = fs.Parse(args)
	b, err := booth.Open(*settings, findFFmpeg(*ffmpeg), version)
	if err != nil {
		fail(err)
	}
	if !b.HasPassword() {
		fail(errors.New("the cloud booth needs a password first: nodo-radio-encoder password -settings " + *settings))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) // SIGTERM: a service that stops
	defer cancel()
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		fail(err)
	}
	if *remote {
		b.ServeRemote(web.UI())
	}
	b.Start(ctx)
	defer b.Close()
	srv := &http.Server{Handler: booth.NewCloudServer(b, web.UI()), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, c := context.WithTimeout(context.Background(), 3*time.Second)
		defer c()
		_ = srv.Shutdown(sctx)
	}()
	fmt.Printf("Nodo Radio cloud booth on http://%s\n", ln.Addr())
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fail(err)
	}
}

// password sets the cloud booth's password, read from the standard input (never from the command line, which
// other users of the computer can see).
func password(args []string) {
	fs := flag.NewFlagSet("password", flag.ExitOnError)
	settings := fs.String("settings", "nodo-cabina.json", "the settings file")
	_ = fs.Parse(args)
	b, err := booth.Open(*settings, "", version)
	if err != nil {
		fail(err)
	}
	fmt.Fprint(os.Stderr, "New password for the cloud booth: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		fail(err)
	}
	if err := b.SetPassword(strings.TrimRight(line, "\r\n")); err != nil {
		fail(err)
	}
	fmt.Fprintln(os.Stderr, "saved")
}
