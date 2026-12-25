package app

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const defaultReleases = "https://github.com/HCDestroyer/mediamtx-ui/releases"

// runUpdate implements `nodo-agent update [-check] [-version vX.Y.Z] [name]`: downloads the release tarball, checks its
// SHA-256 against the release's SHA256SUMS, replaces this binary atomically and restarts the service. Data stays.
// The list comes from the same place as the tarball: it finds a damaged download, it does not prove who published it.
// That trust is the server's, reached over https, which is why a plain http mirror has to be asked for (checkMirror).
func runUpdate(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(out)
	check := fs.Bool("check", false, "only say whether a newer version exists")
	want := fs.String("version", "latest", "version to install, for example v0.3.0")
	base := fs.String("base", defaultReleases, "release mirror, https (default: the project's GitHub releases)")
	insecure := fs.Bool("insecure-base", false, "accept a -base over plain http: anyone on the network between it and this server can replace the update")
	noRestart := fs.Bool("no-restart", false, "replace the binary but do not restart the service")
	fs.Usage = func() {
		fmt.Fprintln(out, "Usage: nodo-agent update [flags] [name]\n\nUpdates this agent to the latest release (service name defaults to \"nodo\"). Accounts, services and data are kept.\n\nFlags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	name := "nodo"
	if fs.NArg() > 0 {
		name = fs.Arg(0)
	}
	// The «Servicio» edition is the operator's own and is not in the public releases.
	if edition.Name == "service" && *base == defaultReleases {
		return fmt.Errorf("the Servicio edition is not published with the releases: update it with its package (sudo ./install.sh <port> <name> keeps the data), or give -base with a mirror that has nodo-agent-service tarballs")
	}
	if err := checkMirror(*base, *insecure); err != nil {
		return err
	}
	client := updateClient(*insecure)
	target := *want
	if target == "latest" {
		v, err := latestVersion(client, *base)
		if err != nil {
			return err
		}
		target = v
	}
	if !strings.HasPrefix(target, "v") {
		return fmt.Errorf("the version must look like v0.3.0")
	}
	if target == version {
		fmt.Fprintf(out, "Already up to date (%s).\n", version)
		return nil
	}
	if *check {
		fmt.Fprintf(out, "Installed %s, available %s. Run: sudo nodo-agent update\n", version, target)
		return nil
	}
	if runtime.GOOS != "linux" {
		return fmt.Errorf("self-update works on Linux only")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	fmt.Fprintf(out, "Updating %s → %s…\n", version, target)
	bin, err := fetchBinary(client, *base, target, runtime.GOARCH)
	if err != nil {
		return err
	}
	defer os.Remove(bin)
	// Safety net: keep the running binary and a copy of the data so a bad release can be undone.
	if err := copyFile(exe, exe+".prev", 0o755); err != nil {
		return fmt.Errorf("could not save the current version (run it as root): %w", err)
	}
	if d := dataDirOf(name); d != "" {
		if dir, err := backupData(d, version); err != nil {
			fmt.Fprintf(out, "Warning: no data backup (%v).\n", err)
		} else {
			fmt.Fprintf(out, "Data backup: %s\n", dir)
		}
	}
	if err := replaceFile(exe, bin); err != nil {
		return fmt.Errorf("replace %s (run it as root): %w", exe, err)
	}
	fmt.Fprintf(out, "Installed %s.\n", target)
	if *noRestart || os.Geteuid() != 0 {
		fmt.Fprintf(out, "Restart the service to use it: sudo systemctl restart %s\n", name)
		return nil
	}
	if err := exec.Command("systemctl", "restart", name).Run(); err != nil {
		fmt.Fprintf(out, "The binary is updated but the service did not restart (%v). Run: sudo systemctl restart %s\n", err, name)
		return nil
	}
	fmt.Fprintf(out, "Service %s restarted. Checking that it stays up…\n", name)
	if !healthy(name, 30*time.Second) {
		fmt.Fprintf(out, "The new version does not stay running: going back to %s.\n", version)
		if err := rollback(exe, name, out); err != nil {
			return err
		}
		return fmt.Errorf("update to %s failed and was rolled back", target)
	}
	fmt.Fprintf(out, "OK. To undo: sudo nodo-agent rollback\n")
	return nil
}

// checkMirror refuses a mirror over plain http, except on this machine or when the operator accepts the risk: what comes
// from it runs as root, and over http whoever is on the way can change the tarball and its checksum alike.
func checkMirror(base string, insecure bool) error {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("-base must be an http(s) address, like %s", defaultReleases)
	}
	if u.Scheme == "https" || insecure || isLoopback(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("the mirror %s is plain http: anyone on the network could replace the update, which runs as root. Use https, or add -insecure-base to accept it: sudo nodo-agent update -base %s -insecure-base", u.Redacted(), u.Redacted())
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// updateClient is the client of the downloads. A redirect may not leave https either.
func updateClient(insecure bool) *http.Client {
	return &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		if err := checkMirror(req.URL.String(), insecure); err != nil {
			return fmt.Errorf("redirected: %w", err)
		}
		return nil
	}}
}

// latestVersion follows <base>/latest, which redirects to <base>/tag/<version>.
func latestVersion(client *http.Client, base string) (string, error) {
	resp, err := client.Get(strings.TrimRight(base, "/") + "/latest")
	if err != nil {
		return "", fmt.Errorf("could not reach the release page: %w", err)
	}
	defer resp.Body.Close()
	final := resp.Request.URL.Path
	if i := strings.LastIndex(final, "/tag/"); i >= 0 {
		return final[i+len("/tag/"):], nil
	}
	return "", errors.New("could not find the latest release")
}

// fetchBinary downloads and verifies the tarball and returns the path of the extracted binary (a temp file).
func fetchBinary(client *http.Client, base, ver, arch string) (string, error) {
	if arch != "amd64" && arch != "arm64" {
		return "", fmt.Errorf("unsupported architecture %s", arch)
	}
	file := fmt.Sprintf("%s_%s_linux_%s.tar.gz", assetPrefix(), ver, arch)
	root := strings.TrimRight(base, "/") + "/download/" + ver + "/"
	sums, err := httpBytes(client, root+"SHA256SUMS")
	if err != nil {
		return "", fmt.Errorf("download the checksum list: %w", err)
	}
	want, err := checksumFor(string(sums), file)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp("", "nodo-update-*.tar.gz")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	resp, err := client.Get(root + file)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: status %d (does release %s exist?)", file, resp.StatusCode, ver)
	}
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, sum), resp.Body); err != nil {
		return "", err
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != want {
		return "", fmt.Errorf("checksum mismatch: %s is not the file its SHA256SUMS lists (damaged or altered on the way, or a mirror whose files do not match); nothing was changed", file)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	return extractBinary(tmp)
}

func httpBytes(client *http.Client, addr string) ([]byte, error) {
	resp, err := client.Get(addr)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

// checksumFor finds the SHA-256 of file in `sha256sum` output.
func checksumFor(list, file string) (string, error) {
	sc := bufio.NewScanner(strings.NewReader(list))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.TrimPrefix(strings.TrimPrefix(fields[1], "*"), "./") == file {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("%s is not in the release's checksum list", file)
}

// extractBinary writes the nodo-agent file of the tarball to a temp file and returns its path.
func extractBinary(r io.Reader) (string, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return "", err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return "", errors.New("the archive has no nodo-agent binary")
		}
		if err != nil {
			return "", err
		}
		if h.Typeflag != tar.TypeReg || filepath.Base(h.Name) != "nodo-agent" {
			continue
		}
		f, err := os.CreateTemp("", "nodo-agent-new-*")
		if err != nil {
			return "", err
		}
		// Bounded: the static binary is well under 200 MB.
		if _, err := io.Copy(f, io.LimitReader(tr, 200<<20)); err != nil {
			f.Close()
			os.Remove(f.Name())
			return "", err
		}
		if err := f.Close(); err != nil {
			os.Remove(f.Name())
			return "", err
		}
		return f.Name(), nil
	}
}

// replaceFile swaps dst for src atomically (copy next to dst, then rename), keeping the executable bit.
func replaceFile(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	next := dst + ".new"
	out, err := os.OpenFile(next, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(next)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(next)
		return err
	}
	return os.Rename(next, dst)
}
