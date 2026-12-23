package app

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// command is a subcommand of nodo-agent; with none, the binary runs the agent.
type command struct {
	name, args, help string
	run              func(args []string) error
}

func commands() []command {
	return []command{
		{"edition", "", "print this build's edition (full, site, tv, service, radio)", func([]string) error {
			name := edition.Name
			if name == "" {
				name = "full"
			}
			fmt.Println(name)
			return nil
		}},
		{"init", "[port] [name]", "register the agent as a systemd service (see init -h)", func(a []string) error { return runInit(a, os.Stdout) }},
		{"restart", "[name]", "restart the systemd service and check that it stays up", func(a []string) error { return runRestart(a, os.Stdout) }},
		{"passwd", "<user>", "create a panel account or reset its password (-no2fa: turn two-factor off)", func(a []string) error { return runPasswd(a, os.Stdin, os.Stdout) }},
		{"mediamtx", "...", "install and select MediaMTX versions (see mediamtx -h)", func(a []string) error { return runMediaMTX(a, os.Stdout) }},
		{"restore-db", "[copy]", "list the database copies a migration left, or put one back (stop the service first)", func(a []string) error { return runRestoreDB(a, os.Stdout) }},
		{"update", "[-check] [name]", "update to the latest release and restart the service", func(a []string) error { return runUpdate(a, os.Stdout) }},
		{"rollback", "[name]", "go back to the version before the last update", func(a []string) error { return runRollback(a, os.Stdout) }},
		{"uninstall", "[name]", "remove the systemd service (keeps your data unless -purge)", func(a []string) error { return runUninstall(a, os.Stdout) }},
		{"version", "", "print the version", func([]string) error { fmt.Println(version); return nil }},
		{"help", "", "show this list", func([]string) error { usage(os.Stdout); return nil }},
	}
}

// usage prints every way to call nodo-agent.
func usage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintf(w, "  %-34s %s\n", "nodo-agent [flags]", "run the agent (nodo-agent -h lists the flags)")
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-34s %s\n", strings.TrimSpace("nodo-agent "+c.name+" "+c.args), c.help)
	}
	fmt.Fprintln(w, "\nThe service name defaults to \"nodo\"; pass it when init used another one.")
}

// runCommand runs a subcommand and returns the exit code; an unknown name prints the list.
func runCommand(name string, args []string) int {
	for _, c := range commands() {
		if c.name != name {
			continue
		}
		err := c.run(args)
		switch {
		case err == nil, errors.Is(err, flag.ErrHelp):
			return 0
		default:
			fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
			return 1
		}
	}
	fmt.Fprintf(os.Stderr, "unknown command %q\n\n", name)
	usage(os.Stderr)
	return 2
}
