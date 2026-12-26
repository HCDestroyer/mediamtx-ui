package link

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// obsFolders are the names of the settings folder of OBS and of the programs made from it.
var obsFolders = []string{"obs-studio", "obs-studio-rust"}

var opened = running // the tests have none

// configDirs are the folders where an OBS of this computer may keep its settings, those of one that is open first.
func configDirs() []string {
	var out []string
	add := func(root string) {
		for _, n := range obsFolders {
			d := filepath.Join(root, n)
			if i, err := os.Stat(d); err == nil && i.IsDir() {
				out = append(out, d)
			}
		}
	}
	for _, exe := range opened("obs64.exe", "obs") {
		add(filepath.Join(filepath.Dir(exe), "..", "..", "config")) // it carries its settings with it
	}
	if d, err := os.UserConfigDir(); err == nil {
		add(d)
	}
	if h, err := os.UserHomeDir(); err == nil {
		for _, app := range []string{"com.obsproject.Studio", "io.github.obs_rust.OBSStudioRust"} { // Flatpak
			add(filepath.Join(h, ".var", "app", app, "config"))
		}
	}
	return out
}

// profilesOf is the folder of the profiles; the user may have put it somewhere else.
func profilesOf(config string) string {
	name := filepath.Base(config)
	for _, f := range []string{"user.ini", "global.ini"} {
		if v := iniValue(filepath.Join(config, f), "Locations", "Profiles"); v != "" {
			if d := filepath.Join(filepath.FromSlash(v), name, "basic", "profiles"); isDir(d) {
				return d
			}
		}
	}
	return filepath.Join(config, "basic", "profiles")
}

func isDir(p string) bool { i, err := os.Stat(p); return err == nil && i.IsDir() }

func iniValue(file, section, key string) string {
	b, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	in := ""
	for _, l := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") {
			in = l[1 : len(l)-1]
		} else if k, v, ok := strings.Cut(l, "="); ok && in == section && k == key {
			return v
		}
	}
	return ""
}

// FindOBS looks for an OBS open on this computer, and signs in with the password of its own settings: the user asked for
// it, and is the owner of both.
func (a *App) FindOBS() error {
	found := ErrOBSMissing
	for _, d := range configDirs() {
		b, err := os.ReadFile(filepath.Join(d, "plugin_config", "obs-websocket", "config.json"))
		if err != nil {
			continue
		}
		var c struct {
			Enabled  bool   `json:"server_enabled"`
			Port     int    `json:"server_port"`
			Auth     bool   `json:"auth_required"`
			Password string `json:"server_password"`
		}
		if json.Unmarshal(b, &c) != nil {
			continue
		}
		if !c.Enabled {
			if !errors.Is(found, ErrOBSAway) {
				found = ErrOBSOff
			}
			continue
		}
		if !c.Auth {
			c.Password = ""
		}
		host := net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Port))
		conn, err := dialOBS(host, c.Password)
		if err != nil {
			found = ErrOBSAway
			continue
		}
		conn.close()
		a.mu.Lock()
		a.set.OBS, a.set.OBSHost, a.set.OBSPass = true, host, c.Password
		err = save(a.path, a.set)
		a.mu.Unlock()
		if err != nil {
			return err
		}
		return a.withOBS(nil)
	}
	return found
}
