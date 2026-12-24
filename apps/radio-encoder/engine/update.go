package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Release is the booth program's installer a Nodo Radio server offers.
type Release struct {
	Version string `json:"version"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
}

// LatestRelease asks an output's server for the installer it offers; an empty version when it offers none or is not
// Nodo Radio.
func LatestRelease(ctx context.Context, o Output) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	res, err := askCabina(ctx, o, "")
	var r Release
	if err != nil || res == nil {
		return r, err
	}
	defer res.Body.Close()
	err = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&r)
	return r, err
}

// DownloadRelease writes the installer to w.
func DownloadRelease(ctx context.Context, o Output, w io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	res, err := askCabina(ctx, o, "/setup.exe")
	if err != nil {
		return err
	}
	if res == nil {
		return errors.New("the server no longer offers the installer")
	}
	defer res.Body.Close()
	_, err = io.Copy(w, res.Body)
	return err
}

// askCabina asks the server's radio port, with the output's password as for a title. A nil answer: it has nothing.
func askCabina(ctx context.Context, o Output, file string) (*http.Response, error) {
	t, err := parseTarget(o.URL)
	if err != nil {
		return nil, err
	}
	t, ok := titleTarget(t)
	if !ok {
		return nil, nil
	}
	scheme := "http"
	if t.tls {
		scheme = "https"
	}
	u := scheme + "://" + t.host + "/nodo/cabina" + file + "?mount=" + url.QueryEscape(strings.TrimPrefix(t.mount, "/"))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(t.user, t.password)
	req.Header.Set("User-Agent", "Nodo Radio Encoder")
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusOK && res.Header.Get("Server") == "Nodo Radio" {
		return res, nil
	}
	res.Body.Close()
	if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusNotFound {
		return nil, nil // another kind of server, or an older Nodo Radio
	}
	return nil, fmt.Errorf("the server answered %s", res.Status)
}
