package iptv

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"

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

// maxMessageImage is the largest picture accepted from the panel: a phone photo fits. What the TVs get is much smaller,
// see shrinkMessageImage.
const maxMessageImage = 8 << 20

// Every TV switched on fetches a message's picture within a few seconds of it being sent, over the same links as the
// channels: the picture is kept small so that burst never cuts a channel. Wider than messageImageWidth it is scaled
// down; heavier than messageImageBytes it is saved again as a JPEG.
const (
	messageImageWidth  = 1280
	messageImageBytes  = 300 << 10
	messageImagePixels = 50_000_000 // a larger picture is refused before it is decoded
)

// messageImageTypes are the pictures every TV decodes.
var messageImageTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}

// SetMessageImage stores the picture of a message, replacing the one it had. The type is read from the bytes.
func (s *Store) SetMessageImage(id int64, data []byte) (string, error) {
	if len(data) == 0 || len(data) > maxMessageImage {
		return "", fmt.Errorf("%w: the picture is up to %d MB", ErrInvalid, maxMessageImage>>20)
	}
	mime := http.DetectContentType(data)
	if !messageImageTypes[mime] {
		return "", fmt.Errorf("%w: the picture is a JPEG, PNG or WebP", ErrInvalid)
	}
	if _, err := s.Message(id); err != nil {
		return "", err
	}
	data, mime, err := shrinkMessageImage(data, mime)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:16])
	_, err = s.exec(`INSERT INTO message_images(message_id, mime, hash, data) VALUES (?, ?, ?, ?)
		ON CONFLICT(message_id) DO UPDATE SET mime = excluded.mime, hash = excluded.hash, data = excluded.data`, id, mime, hash, data)
	if err == nil {
		_, err = s.exec(`UPDATE messages SET updated = ? WHERE id = ?`, s.now().Unix(), id)
	}
	return hash, err
}

// shrinkMessageImage returns the picture as the TVs will get it: as it came when it is already narrow and light,
// otherwise at most messageImageWidth wide and saved as a JPEG of at most about messageImageBytes. Transparent parts
// turn the dark of the message card.
func shrinkMessageImage(data []byte, mime string) ([]byte, string, error) {
	unreadable := fmt.Errorf("%w: the picture cannot be read; save it again as a JPEG", ErrInvalid)
	decode := func(r *bytes.Reader) (image.Image, error) {
		switch mime {
		case "image/png":
			return png.Decode(r)
		case "image/webp":
			return webp.Decode(r)
		default:
			return jpeg.Decode(r)
		}
	}
	var cfg image.Config
	var err error
	switch mime {
	case "image/png":
		cfg, err = png.DecodeConfig(bytes.NewReader(data))
	case "image/webp":
		cfg, err = webp.DecodeConfig(bytes.NewReader(data))
	default:
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(data))
	}
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, "", unreadable
	}
	if cfg.Width*cfg.Height > messageImagePixels {
		return nil, "", fmt.Errorf("%w: the picture is too large (%dx%d); make it smaller", ErrInvalid, cfg.Width, cfg.Height)
	}
	if cfg.Width <= messageImageWidth && len(data) <= messageImageBytes {
		return data, mime, nil
	}
	src, err := decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", unreadable
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > messageImageWidth {
		h = max(1, h*messageImageWidth/w)
		w = messageImageWidth
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.RGBA{0x14, 0x16, 0x1b, 0xff}}, image.Point{}, xdraw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)
	var out bytes.Buffer
	for _, q := range []int{85, 75, 65, 55} {
		out.Reset()
		if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: q}); err != nil {
			return nil, "", err
		}
		if out.Len() <= messageImageBytes {
			break
		}
	}
	return out.Bytes(), "image/jpeg", nil
}

// DeleteMessageImage takes the picture off a message.
func (s *Store) DeleteMessageImage(id int64) error {
	_, err := s.exec(`DELETE FROM message_images WHERE message_id = ?`, id)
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
