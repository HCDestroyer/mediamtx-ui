package app

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// dbCopyName matches the copies a database leaves before it migrates: <database>.bak-v<schema version>.
var dbCopyName = regexp.MustCompile(`^(.+)\.bak-v(\d+)$`)

const sqliteHeader = "SQLite format 3\x00"

// serviceActive tells whether systemd runs the service; a machine without systemctl has nothing to stop.
// It is a variable so that the tests do not need systemd.
var serviceActive = func(name string) bool {
	out, err := exec.Command("systemctl", "is-active", name).Output()
	return err == nil && strings.TrimSpace(string(out)) == "active"
}

type dbCopy struct {
	file    string // base name, e.g. iptv.db.bak-v20
	target  string // the database it belongs to, e.g. iptv.db
	version int    // the schema version the copy was taken at
	size    int64
	mod     string
}

// dbCopies lists the pre-migration copies in the data directory, newest schema version first.
func dbCopies(dir string) ([]dbCopy, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []dbCopy
	for _, e := range entries {
		m := dbCopyName.FindStringSubmatch(e.Name())
		info, err := e.Info()
		if m == nil || err != nil || !info.Mode().IsRegular() {
			continue
		}
		v, _ := strconv.Atoi(m[2])
		out = append(out, dbCopy{e.Name(), m[1], v, info.Size(), info.ModTime().Format("2006-01-02 15:04")})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].target != out[j].target {
			return out[i].target < out[j].target
		}
		return out[i].version > out[j].version
	})
	return out, nil
}

// runRestoreDB implements `nodo-agent restore-db [-service name | -data dir] [-force] [copy]`. Without a copy it lists
// the ones a migration left; with one it puts that copy back in place of its database. The service must be stopped,
// the database it replaces is kept as <database>.before-restore, and the next start migrates the copy forward again.
func runRestoreDB(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("restore-db", flag.ContinueOnError)
	fs.SetOutput(out)
	service := fs.String("service", "nodo", "service name given to init")
	data := fs.String("data", "", "data directory (default /etc/nodo/<service>)")
	force := fs.Bool("force", false, "restore even if the service is running (the database may be damaged)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 1 {
		return fmt.Errorf("usage: nodo-agent restore-db [-service name | -data dir] [-force] [copy]")
	}
	dir := *data
	if dir == "" {
		dir = "/etc/nodo/" + *service
	}
	copies, err := dbCopies(dir)
	if err != nil {
		return err
	}
	if fs.NArg() == 0 {
		if len(copies) == 0 {
			fmt.Fprintf(out, "No database copies in %s (they are made when an update changes the database).\n", dir)
			return nil
		}
		fmt.Fprintf(out, "Copies in %s (taken just before a migration, at the schema version in the name):\n", dir)
		for _, c := range copies {
			fmt.Fprintf(out, "  %-28s version %-3d %9d bytes  %s\n", c.file, c.version, c.size, c.mod)
		}
		fmt.Fprintf(out, "\nStop the service, then: nodo-agent restore-db %s\n", copies[0].file)
		return nil
	}
	name := fs.Arg(0)
	if name != filepath.Base(name) {
		return fmt.Errorf("give the name of a copy inside the data directory, not a path")
	}
	var chosen *dbCopy
	for i := range copies {
		if copies[i].file == name {
			chosen = &copies[i]
		}
	}
	if chosen == nil {
		return fmt.Errorf("%s is not a database copy in %s (run restore-db without arguments to list them)", name, dir)
	}
	src := filepath.Join(dir, chosen.file)
	head := make([]byte, len(sqliteHeader))
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	_, err = io.ReadFull(f, head)
	_ = f.Close()
	if err != nil || !bytes.Equal(head, []byte(sqliteHeader)) {
		return fmt.Errorf("%s is not a SQLite database: nothing was changed", chosen.file)
	}
	if !*force && serviceActive(*service) {
		return fmt.Errorf("the service %q is running: stop it first (sudo systemctl stop %s), or use -force", *service, *service)
	}
	dst := filepath.Join(dir, chosen.target)
	if _, err := os.Stat(dst); err == nil {
		if err := copyFile(dst, dst+".before-restore", 0o600); err != nil {
			return fmt.Errorf("could not keep the current database: %w", err)
		}
		fmt.Fprintf(out, "The current database is kept as %s.before-restore\n", chosen.target)
	}
	// Leftovers of the write-ahead log belong to the database being replaced and would corrupt the copy.
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(dst + suffix); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := copyFile(src, dst, 0o600); err != nil {
		return err
	}
	fmt.Fprintf(out, "Restored %s from %s (schema version %d).\nStart the service: sudo systemctl start %s\nIt migrates the database forward again on start, and takes a new copy first.\n",
		chosen.target, chosen.file, chosen.version, *service)
	return nil
}
