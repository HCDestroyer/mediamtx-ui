package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"nodo/agent/internal/binaries"
)

// runMediaMTX implements `nodo-agent mediamtx <install|use|list|enable|disable> ...`, the offline counterpart of the
// binaries screen: it works on the data directory directly, so it can be used by the installer before the service
// starts. Run it while the service is running and restart the service afterwards.
func runMediaMTX(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("mediamtx", flag.ContinueOnError)
	fs.SetOutput(out)
	service := fs.String("service", "nodo", "service name given to init")
	data := fs.String("data", "", "data directory (default /etc/nodo/<service>)")
	mirror := fs.String("release-url", "", "base URL of a MediaMTX release mirror (default: the official GitHub project)")
	fs.Usage = func() {
		fmt.Fprintln(out, `Usage: nodo-agent mediamtx [flags] <command> [version]

Commands:
  install [version]   download and verify an official build ("latest" or v1.21.4); selects it if none is selected
  use <version>       select an installed version
  list                show installed versions and the selected one
  enable              have the agent run MediaMTX (starts with the service)
  disable             stop having the agent run it

Flags:`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		fs.Usage()
		return fmt.Errorf("a command is required")
	}
	dir := *data
	if dir == "" {
		dir = "/etc/nodo/" + *service
	}
	bins := binaries.New(filepath.Join(dir, "bin", "mediamtx"), binaries.Options{BaseURL: *mirror})

	switch cmd := fs.Arg(0); cmd {
	case "install":
		version := "latest"
		if fs.NArg() > 1 {
			version = fs.Arg(1)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		fmt.Fprintf(out, "Downloading MediaMTX %s and verifying it…\n", version)
		tag, err := bins.Install(ctx, version)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Installed %s.\n", tag)
		if bins.Current() == "" {
			if err := bins.Use(tag); err != nil {
				return err
			}
			fmt.Fprintf(out, "Selected %s.\n", tag)
		}
	case "use":
		if fs.NArg() != 2 {
			return fmt.Errorf("usage: nodo-agent mediamtx use <version>")
		}
		if err := bins.Use(fs.Arg(1)); err != nil {
			return err
		}
		fmt.Fprintf(out, "Selected %s. Restart the service to run it.\n", fs.Arg(1))
	case "list":
		installed := bins.Installed()
		if len(installed) == 0 {
			fmt.Fprintln(out, "No MediaMTX version installed.")
		}
		for _, v := range installed {
			mark := " "
			if v == bins.Current() {
				mark = "*"
			}
			fmt.Fprintf(out, "%s %s\n", mark, v)
		}
	case "enable", "disable":
		if err := os.MkdirAll(filepath.Join(dir, "mediamtx"), 0o700); err != nil {
			return err
		}
		state, _ := json.Marshal(map[string]bool{"enabled": cmd == "enable"})
		if err := os.WriteFile(filepath.Join(dir, "mediamtx", "supervisor.json"), state, 0o600); err != nil {
			return err
		}
		if cmd == "enable" && bins.CurrentBinary() == "" {
			fmt.Fprintln(out, "Enabled, but no version is selected yet: run `nodo-agent mediamtx install`.")
		} else {
			fmt.Fprintf(out, "%sd. It takes effect the next time the service starts.\n", cmd)
		}
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
	return nil
}
