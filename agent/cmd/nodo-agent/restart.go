package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"nodo/agent/internal/initcmd"
)

// runRestart restarts the systemd service and checks that it stays up. Data and running settings are kept: the agent
// reads them again when it starts.
func runRestart(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("restart", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.Usage = func() {
		fmt.Fprintln(out, "Usage: nodo-agent restart [name]\n\nRestarts the systemd service (default name \"nodo\") and checks that it stays up.\nChannels stop for a few seconds while it starts again; accounts, channels and settings are kept.")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 1 {
		return fmt.Errorf("too many arguments")
	}
	name := initcmd.DefaultName
	if fs.NArg() == 1 {
		name = fs.Arg(0)
	}
	if err := (initcmd.Options{Name: name, Port: initcmd.DefaultPort, Exe: "/usr/bin/nodo-agent"}).Validate(); err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		return fmt.Errorf("run it as root: sudo nodo-agent restart %s", name)
	}
	if msg, err := exec.Command("systemctl", "restart", name).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl restart %s: %v: %s", name, err, strings.TrimSpace(string(msg)))
	}
	fmt.Fprintf(out, "Service %s restarted. Checking that it stays up…\n", name)
	if !healthy(name, 20*time.Second) {
		return fmt.Errorf("the service does not stay running; see: journalctl -u %s -n 50", name)
	}
	fmt.Fprintln(out, "OK.")
	return nil
}
