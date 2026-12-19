package iptv

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// whitelistURL is the operator's service that authorizes each Xtream server added to the relay (Config.XtreamRelay).
// It is set when a release is built (-X nodo/agent/modules/iptv.whitelistURL=…), so the address stays out of the
// source. A build without it cannot authorize servers: the relay list only keeps what it already had.
var whitelistURL = ""

// ErrWhitelist is a relay server the authorizing service refused, or could not be asked about.
var ErrWhitelist = errors.New("relay server not authorized")

const nodoIDFile = "nodo-id"

// nodoID is this Nodo's own random identifier, made the first time it is needed and kept in the data folder.
func (m *Module) nodoID() string {
	p := filepath.Join(m.dir, nodoIDFile)
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 16 {
		return strings.TrimSpace(string(b))
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	_ = os.WriteFile(p, []byte(id+"\n"), 0o600)
	return id
}

// whitelistRequest is what the service is told; whitelistAnswer is what it answers.
type whitelistRequest struct {
	Server string `json:"server"`
	Nodo   string `json:"nodo"`
}

type whitelistAnswer struct {
	Allowed bool   `json:"allowed"`
	Message string `json:"message"`
}

var whitelistClient = &http.Client{Timeout: 8 * time.Second}

// checkRelayAdds asks the authorizing service about every server of next that is not in current, before it is saved.
func (m *Module) checkRelayAdds(ctx context.Context, current, next []string) error {
	for _, server := range next {
		if slices.Contains(current, server) {
			continue
		}
		if err := m.whitelistCheck(ctx, server); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) whitelistCheck(ctx context.Context, server string) error {
	if whitelistURL == "" {
		return fmt.Errorf("%w: %s: this Nodo build cannot authorize relay servers", ErrWhitelist, server)
	}
	body, _ := json.Marshal(whitelistRequest{Server: server, Nodo: m.nodoID()})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, whitelistURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrWhitelist, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := whitelistClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s: the authorizing service did not answer", ErrWhitelist, server)
	}
	defer resp.Body.Close()
	var a whitelistAnswer
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&a) != nil {
		return fmt.Errorf("%w: %s: the authorizing service answered %d", ErrWhitelist, server, resp.StatusCode)
	}
	if !a.Allowed {
		msg := strings.TrimSpace(a.Message)
		if msg == "" {
			msg = "not allowed"
		}
		return fmt.Errorf("%w: %s: %s", ErrWhitelist, server, clean(msg, 200))
	}
	return nil
}
