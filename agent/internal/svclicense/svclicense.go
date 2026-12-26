// Package svclicense asks the Nodo service (modules/nodosvc) about a license and believes only what it signs: Ed25519
// over the exact answer, which repeats the request's nonce and Nodo, with the clocks within ten minutes.
package svclicense

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// They are set when a release is built (-X nodo/agent/internal/svclicense.URL=…), so they stay out of the source. A
// build without them cannot check licenses.
var (
	URL     = ""
	Key     = "" // base64 of the service's Ed25519 public key
	Version = "dev"
)

const (
	idFile = "nodo-id" // one per Nodo, shared with modules/iptv and modules/radio
	skew   = 10 * time.Minute
)

var client = &http.Client{Timeout: 10 * time.Second}

// Ready says whether this build knows the Nodo service.
func Ready() bool {
	key, err := base64.StdEncoding.DecodeString(Key)
	return URL != "" && err == nil && len(key) == ed25519.PublicKeySize
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func nodoID(dir string) (string, error) {
	p := filepath.Join(dir, idFile)
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 16 {
		return strings.TrimSpace(string(b)), nil
	}
	id := randomHex(16)
	return id, os.WriteFile(p, []byte(id+"\n"), 0o600)
}

// Ask sends a check to path with the fields of extra, and reads the signed answer into out. dir is the agent's data.
func Ask(ctx context.Context, dir, path, license string, extra map[string]any, out any) error {
	if !Ready() {
		return errors.New("this Nodo build cannot ask the Nodo service")
	}
	pub, _ := base64.StdEncoding.DecodeString(Key)
	id, err := nodoID(dir)
	if err != nil {
		return err
	}
	nonce := randomHex(16)
	in := map[string]any{"nodo": id, "version": Version, "nonce": nonce, "time": time.Now().Unix()}
	for k, v := range extra {
		in[k] = v
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+license)
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("the Nodo service did not answer")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case err != nil:
		return errors.New("the Nodo service did not answer")
	case resp.StatusCode == http.StatusUnauthorized: // not signed, so it cannot take a plan away
		return errors.New("the Nodo service does not know this license")
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("the Nodo service answered %d", resp.StatusCode)
	}
	sig, err := base64.StdEncoding.DecodeString(resp.Header.Get("X-Nodo-Firma"))
	if err != nil || !ed25519.Verify(ed25519.PublicKey(pub), raw, sig) {
		return errors.New("the answer is not signed by the Nodo service")
	}
	var a struct {
		Nodo  string `json:"nodo"`
		Nonce string `json:"nonce"`
		Time  int64  `json:"time"`
	}
	if json.Unmarshal(raw, &a) != nil || a.Nodo != id || a.Nonce != nonce || json.Unmarshal(raw, out) != nil {
		return errors.New("the answer does not belong to this request")
	}
	if d := time.Since(time.Unix(a.Time, 0)); d > skew || d < -skew {
		return errors.New("the clocks of this Nodo and the service differ by more than 10 minutes")
	}
	return nil
}
