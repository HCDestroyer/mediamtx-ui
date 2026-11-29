package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"

	"nodo/agent/internal/initcmd"
)

// runUninstall implements `nodo-agent uninstall [name] [-purge]`: stops and removes the systemd service. Accounts,
// services and downloaded MediaMTX versions stay in /etc/nodo/<name> unless -purge is given.
func runUninstall(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(out)
	purge := fs.Bool("purge", false, "also delete the data directory: accounts, services, tokens and downloaded MediaMTX versions")
	root := fs.String("root", "/", "installation root (for packaging and tests)")
	fs.Usage = func() {
		fmt.Fprintln(out, "Usage: nodo-agent uninstall [flags] [name]\n\nStops and removes the systemd service (default name \"nodo\"). Your data is kept unless -purge is given.\n\nFlags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	name := initcmd.DefaultName
	if fs.NArg() > 1 {
		return fmt.Errorf("too many arguments")
	}
	if fs.NArg() == 1 {
		name = fs.Arg(0)
	}
	opts := initcmd.Options{Name: name, Port: initcmd.DefaultPort, Exe: "/usr/bin/nodo-agent"}
	if err := opts.Validate(); err != nil {
		return err
	}
	real := *root == "/"
	if real && os.Geteuid() != 0 {
		return fmt.Errorf("run it as root")
	}
	if real {
		// Best effort: the service may not exist or not be running.
		_ = exec.Command("systemctl", "disable", "--now", name).Run()
	}
	removed, err := initcmd.Uninstall(opts, *root, *purge)
	if err != nil {
		return err
	}
	if real {
		_ = exec.Command("systemctl", "daemon-reload").Run()
	}
	for _, p := range removed {
		fmt.Fprintln(out, "removed", p)
	}
	if len(removed) == 0 {
		fmt.Fprintln(out, "nothing to remove")
	}
	if !*purge {
		fmt.Fprintf(out, "Your data is kept in %s. Use -purge to delete it too.\n", opts.DataDir())
	}
	fmt.Fprintln(out, "The binary stays where it is; delete /usr/bin/nodo-agent when no instance uses it.")
	return nil
}
