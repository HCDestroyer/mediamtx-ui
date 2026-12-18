package iptv

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"nodo/agent/internal/httpx"
)

// A message may carry one picture: the poster of a match, a promotion, a photo for the announcement at switch-on. The
// panel uploads it apart from the message; the TVs fetch it by the hash of its bytes, so it can be cached forever and
// a new picture is a new address.

const messageImagesTable = `CREATE TABLE message_images (
	message_id INTEGER PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
	mime TEXT NOT NULL,
	hash TEXT NOT NULL,
	data BLOB NOT NULL
);
CREATE INDEX message_images_hash ON message_images(hash);`

// maxMessageImage is the largest picture accepted: plenty for a 1920x1080 JPEG, small for a TV over a weak link.
const maxMessageImage = 1 << 20

// messageImageTypes are the pictures every TV decodes.
var messageImageTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}

// SetMessageImage stores the picture of a message, replacing the one it had. The type is read from the bytes.
func (s *Store) SetMessageImage(id int64, data []byte) (string, error) {
	if len(data) == 0 || len(data) > maxMessageImage {
		return "", fmt.Errorf("%w: the picture is up to %d KB", ErrInvalid, maxMessageImage>>10)
	}
	mime := http.DetectContentType(data)
	if !messageImageTypes[mime] {
		return "", fmt.Errorf("%w: the picture is a JPEG, PNG or WebP", ErrInvalid)
	}
	if _, err := s.Message(id); err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:16])
	_, err := s.db.Exec(`INSERT INTO message_images(message_id, mime, hash, data) VALUES (?, ?, ?, ?)
		ON CONFLICT(message_id) DO UPDATE SET mime = excluded.mime, hash = excluded.hash, data = excluded.data`, id, mime, hash, data)
	if err == nil {
		_, err = s.db.Exec(`UPDATE messages SET updated = ? WHERE id = ?`, s.now().Unix(), id)
	}
	return hash, err
}

// DeleteMessageImage takes the picture off a message.
func (s *Store) DeleteMessageImage(id int64) error {
	_, err := s.db.Exec(`DELETE FROM message_images WHERE message_id = ?`, id)
	return err
}

// messageImage reads a picture by message (id > 0) or by hash.
func (s *Store) messageImage(id int64, hash string) (mime string, data []byte, err error) {
	q, arg := `SELECT mime, data FROM message_images WHERE message_id = ?`, any(id)
	if id == 0 {
		q, arg = `SELECT mime, data FROM message_images WHERE hash = ? LIMIT 1`, hash
	}
	err = s.db.QueryRow(q, arg).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return mime, data, err
}

// imagePath is where a TV fetches a picture, on the same server it asks for messages.
func imagePath(hash string) string {
	if hash == "" {
		return ""
	}
	return deviceAPI + "/imagenes/" + hash
}

// putMessageImage takes PUT /api/v1/iptv/messages/{id}/image with {"data": base64 or a data: URL}, like the panel's
// other pictures.
func (m *Module) putMessageImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Data string `json:"data"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, maxMessageImage*4/3+1024) {
		return
	}
	b64 := in.Data
	if i := strings.Index(b64, ";base64,"); strings.HasPrefix(b64, "data:") && i > 0 {
		b64 = b64[i+len(";base64,"):]
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		fail(w, fmt.Errorf("%w: the picture is not base64", ErrInvalid))
		return
	}
	hash, err := m.store.SetMessageImage(id, data)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"image": hash})
}

func (m *Module) deleteMessageImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := m.store.DeleteMessageImage(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// getMessageImage answers GET /api/v1/iptv/messages/{id}/image with {"image": data: URL}, for the panel's preview.
func (m *Module) getMessageImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	mime, data, err := m.store.messageImage(id, "")
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"image": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)})
}

// deviceMessageImage answers GET /nodo/v1/imagenes/{hash}: a message's picture for the TVs. The address is the hash of
// the bytes, so it never changes meaning and is cached for good; it needs no token, an <img> on the TV sends none.
func (m *Module) deviceMessageImage(w http.ResponseWriter, r *http.Request) {
	hash := r.PathValue("hash")
	if len(hash) != 32 || strings.Trim(hash, "0123456789abcdef") != "" {
		http.NotFound(w, r)
		return
	}
	mime, data, err := m.store.messageImage(0, hash)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(data)
}
