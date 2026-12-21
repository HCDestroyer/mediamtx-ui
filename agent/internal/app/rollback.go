package app

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the databases are saved with VACUUM INTO
)

const keepBackups = 3

var dataFlag = regexp.MustCompile(`(?m)^ExecStart=.*\s-data\s+(\S+)`)

// dataDirOf reads the data directory from the service's unit file ("" if it cannot be found).
func dataDirOf(name string) string {
	b, err := os.ReadFile("/etc/systemd/system/" + name + ".service")
	if err != nil {
		return ""
	}
	if m := dataFlag.FindSubmatch(b); m != nil {
		return strings.Trim(string(m[1]), `"'`)
	}
	return ""
}

// maxPlainCopy is the largest ordinary state file backupData copies; SQLite databases have no limit (see below).
const maxPlainCopy = 8 << 20

// isDatabase tells the SQLite databases of the data directory (nodo.db, iptv.db).
func isDatabase(name string) bool { return strings.HasSuffix(name, ".db") }

// notBackedUp lists what a backup leaves out: the write-ahead log and shared memory of a database (the snapshot of
// the database already holds what they hold), the copies a migration or a restore left next to it, and temporary files.
func notBackedUp(name string) bool {
	for _, suffix := range []string{".db-wal", ".db-shm", ".before-restore", ".tmp"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return strings.Contains(name, ".db.bak-v")
}

// backupData copies the state files of the data directory (services, receivers, card servers, users, token,
// settings: every regular file at the top level) to <data>/backups/<stamp>-<version>/ and keeps the newest few. A
// SQLite database is saved as a consistent snapshot whatever its size and while the service is using it; any other
// file over 8 MiB is left out. It returns the backup directory.
func backupData(dataDir, ver string) (string, error) {
	dir := filepath.Join(dataDir, "backups", time.Now().Format("20060102-150405")+"-"+ver)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || notBackedUp(e.Name()) {
			continue
		}
		src, dst := filepath.Join(dataDir, e.Name()), filepath.Join(dir, e.Name())
		if isDatabase(e.Name()) {
			if err := snapshotDB(src, dst); err == nil {
				continue
			}
			// Not a database SQLite can read (damaged, or empty): keep the bytes as they are, so that at least they
			// can be looked at.
		}
		if info.Size() > maxPlainCopy {
			continue
		}
		if err := copyFile(src, dst, 0o600); err != nil {
			return "", err
		}
	}
	old, _ := filepath.Glob(filepath.Join(dataDir, "backups", "*"))
	sort.Strings(old)
	for len(old) > keepBackups {
		os.RemoveAll(old[0])
		old = old[1:]
	}
	return dir, nil
}

// snapshotDB writes a consistent copy of the SQLite database src to dst (mode 0600). VACUUM INTO reads the
// write-ahead log too, so it is right while the service writes; copying the files one by one is not.
func snapshotDB(src, dst string) error {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(src)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	tmp := dst + ".tmp"
	_ = os.Remove(tmp)
	if _, err := db.Exec(`VACUUM INTO '` + strings.ReplaceAll(tmp, "'", "''") + `'`); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// restoreData puts the files of a backup back. The write-ahead log and shared memory of a restored database belong to
// the database it replaces and are removed, or SQLite would apply them to the restored one.
func restoreData(dir, dataDir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		dst := filepath.Join(dataDir, e.Name())
		if isDatabase(e.Name()) {
			for _, suffix := range []string{"-wal", "-shm"} {
				if err := os.Remove(dst + suffix); err != nil && !os.IsNotExist(err) {
					return err
				}
			}
		}
		if err := copyFile(filepath.Join(dir, e.Name()), dst, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func latestBackup(dataDir string) string {
	all, _ := filepath.Glob(filepath.Join(dataDir, "backups", "*"))
	sort.Strings(all)
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1]
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// healthy restarts nothing: it waits until the service has stayed active for a few seconds (a crash loop shows up as
// "activating" or "failed"). A service that cannot be checked counts as healthy only if systemctl is missing.
func healthy(name string, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	stable := 0
	for time.Now().Before(deadline) {
		out, _ := exec.Command("systemctl", "is-active", name).Output()
		if strings.TrimSpace(string(out)) == "active" {
			stable++
			if stable >= 4 {
				return true
			}
		} else {
			stable = 0
		}
		time.Sleep(2 * time.Second)
	}
	return false
}

// rollback puts the previous binary (and the last data backup) back and restarts the service.
func rollback(exe, name string, out io.Writer) error {
	prev := exe + ".prev"
	if _, err := os.Stat(prev); err != nil {
		return fmt.Errorf("there is no previous version saved (%s)", prev)
	}
	if err := replaceFile(exe, prev); err != nil {
		return fmt.Errorf("restore %s: %w", exe, err)
	}
	fmt.Fprintln(out, "Previous binary restored.")
	if d := dataDirOf(name); d != "" {
		if b := latestBackup(d); b != "" {
			if err := restoreData(b, d); err != nil {
				fmt.Fprintf(out, "Could not restore the data backup %s: %v\n", b, err)
			} else {
				fmt.Fprintf(out, "Data restored from %s.\n", b)
			}
		}
	}
	if os.Geteuid() == 0 {
		if err := exec.Command("systemctl", "restart", name).Run(); err != nil {
			fmt.Fprintf(out, "The service did not restart (%v). Run: sudo systemctl restart %s\n", err, name)
			return nil
		}
		fmt.Fprintf(out, "Service %s restarted.\n", name)
	} else {
		fmt.Fprintf(out, "Restart the service: sudo systemctl restart %s\n", name)
	}
	return nil
}

// runRollback implements `nodo-agent rollback [name]`.
func runRollback(args []string, out io.Writer) error {
	name := "nodo"
	if len(args) > 0 {
		name = args[0]
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	return rollback(exe, name, out)
}
