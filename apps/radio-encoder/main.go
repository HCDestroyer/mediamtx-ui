// Command nodo-radio-encoder is the Nodo Radio booth encoder: it takes the booth's sound (a sound card input, or
// what an output plays) and sends it to Nodo Radio or any Icecast or SRT server, through FFmpeg (a separate LGPL
// program). Without arguments on Windows it opens its window; serve gives the same interface in a browser (the
// cloud booth); run sends from the command line.
//
//	nodo-radio-encoder
//	nodo-radio-encoder serve -listen 127.0.0.1:8095 -settings cabina.json
//
//	nodo-radio-encoder devices
//	nodo-radio-encoder run -in loopback -out "icecast://source:<password>@radio.example:8000/live" -codec mp3 -kbps 128
//	nodo-radio-encoder run -in loopback -out "srt://radio.example:8890?streamid=live:<password>" -codec aac -title-file C:\ZaraRadio\tema.txt
//	nodo-radio-encoder run -config booth.json
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"nodo/radioenc/capture"
	"nodo/radioenc/engine"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		window(nil)
		return
	}
	attachConsole()
	switch os.Args[1] {
	case "window":
		window(os.Args[2:])
	case "serve":
		serve(os.Args[2:])
	case "password":
		password(os.Args[2:])
	case "devices":
		devices()
	case "run":
		run(os.Args[2:])
	case "version":
		fmt.Println(version)
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  nodo-radio-encoder [window [-min]]         open the booth's window (Windows); -min: in the notification area
  nodo-radio-encoder serve [options]         the cloud booth: the same interface in a browser, with a password
  nodo-radio-encoder password [-settings f]  set the cloud booth's password (read from the standard input)
  nodo-radio-encoder devices                 list the inputs (recording devices, and outputs to take with loopback)
  nodo-radio-encoder run [options]           send the booth's sound
  nodo-radio-encoder version`)
	os.Exit(2)
}

func devices() {
	ds, err := capture.Devices()
	if err != nil {
		fail(err)
	}
	fmt.Printf("%-8s  %-9s  %s\n", "", "", "id")
	fmt.Printf("%-8s  %-9s  %s\n", "default", "input", "the default recording device ("+capture.DefaultInput+")")
	fmt.Printf("%-8s  %-9s  %s\n", "default", "loopback", "what the default output plays ("+capture.DefaultLoopback+")")
	for _, d := range ds {
		kind, def := "input", ""
		if d.Loopback {
			kind = "loopback"
		}
		if d.Default {
			def = "default"
		}
		fmt.Printf("%-8s  %-9s  %s\n          %s\n", def, kind, d.Name, d.ID)
	}
}

func run(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	config := fs.String("config", "", "a JSON file with input, station and outputs (instead of -in/-out)")
	in := fs.String("in", capture.DefaultInput, "input: default, loopback, tone, tone:<hz> or a device id")
	out := fs.String("out", "", "where to send: icecast://source:<password>@host:8000/<mount> or srt://host:8890?streamid=<mount>:<password>")
	codec := fs.String("codec", "mp3", "opus, aac or mp3")
	kbps := fs.Int("kbps", 0, "bitrate (default 128, 64 for opus)")
	mono := fs.Bool("mono", false, "send mono")
	name := fs.String("name", "", "the station's name, for the server")
	title := fs.String("title", "", "«now playing»")
	titleFile := fs.String("title-file", "", "a text file where the playout program writes the song it plays (ZaraRadio, RadioBOSS…)")
	ffmpeg := fs.String("ffmpeg", "", "FFmpeg program (default: next to this program, else on the PATH)")
	every := fs.Duration("every", 2*time.Second, "status interval")
	_ = fs.Parse(args)

	var cfg engine.Config
	if *config != "" {
		b, err := os.ReadFile(*config)
		if err != nil {
			fail(err)
		}
		if err := json.Unmarshal(b, &cfg); err != nil {
			fail(fmt.Errorf("%s: %w", *config, err))
		}
	} else {
		if *out == "" {
			fail(fmt.Errorf("-out is missing"))
		}
		cfg = engine.Config{Input: *in, Station: engine.Station{Name: *name},
			Outputs: []engine.Output{{ID: "out1", URL: *out, Codec: *codec, Kbps: *kbps, Mono: *mono}}}
	}
	e, err := engine.New(cfg, findFFmpeg(*ffmpeg), version)
	if err != nil {
		fail(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	e.Start(ctx)
	e.SetOnAir(true)
	if *title != "" {
		e.SetTitle(ctx, *title)
	}
	if *titleFile != "" {
		go e.WatchTitleFile(ctx, *titleFile)
	}
	t := time.NewTicker(*every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			e.Stop()
			return
		case <-t.C:
			fmt.Println(statusLine(e.Status()))
		}
	}
}

func statusLine(s engine.Status) string {
	var b strings.Builder
	in := s.Input
	if in.Running {
		fmt.Fprintf(&b, "%s %d Hz %d ch", in.Name, in.Format.Rate, in.Format.Channels)
		for i, l := range in.Levels {
			if i < 2 {
				fmt.Fprintf(&b, "  %s %5.1f/%5.1f dB", []string{"L", "R"}[i], l.Peak, l.RMS)
			}
		}
		if in.Clip {
			b.WriteString("  CLIP")
		}
	} else {
		fmt.Fprintf(&b, "input: %s", in.Error)
	}
	for _, o := range s.Outputs {
		fmt.Fprintf(&b, "  |  %s %s %d k: %s, %d KiB", o.ID, o.Codec, o.Kbps, o.State, o.Bytes>>10)
		if o.Error != "" {
			fmt.Fprintf(&b, " (%s)", o.Error)
		}
	}
	return b.String()
}

// findFFmpeg is the -ffmpeg flag, else ffmpeg next to this program, else the one on the PATH.
func findFFmpeg(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if exe, err := os.Executable(); err == nil {
		for _, n := range []string{"ffmpeg.exe", "ffmpeg"} {
			p := filepath.Join(filepath.Dir(exe), n)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return "ffmpeg"
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "nodo-radio-encoder:", err)
	os.Exit(1)
}
