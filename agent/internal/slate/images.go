package slate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// MaxImageBytes is the largest picture accepted.
	MaxImageBytes = 2 << 20
	MaxWidth      = 1920
	MaxHeight     = 1080
	minSide       = 16
	// maxImages bounds the disk the uploads can take.
	maxImages = 24
)

var (
	pngMagic = []byte("\x89PNG\r\n\x1a\n")
	jpgMagic = []byte("\xff\xd8\xff")
)

// CheckImage validates a picture and returns the extension it is stored with ("png" or "jpg"). It checks the magic
// bytes (not the name the client gave), the size and the dimensions before anything is written or handed to FFmpeg.
func CheckImage(data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("%w: empty file", ErrImage)
	}
	if len(data) > MaxImageBytes {
		return "", fmt.Errorf("%w: larger than %d MB", ErrImage, MaxImageBytes>>20)
	}
	var (
		cfg image.Config
		ext string
		err error
	)
	switch {
	case bytes.HasPrefix(data, pngMagic):
		ext = "png"
		cfg, err = png.DecodeConfig(bytes.NewReader(data))
	case bytes.HasPrefix(data, jpgMagic):
		ext = "jpg"
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(data))
	default:
		return "", fmt.Errorf("%w: only PNG and JPEG are accepted", ErrImage)
	}
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrImage, err)
	}
	if cfg.Width < minSide || cfg.Height < minSide {
		return "", fmt.Errorf("%w: smaller than %dx%d", ErrImage, minSide, minSide)
	}
	if cfg.Width > MaxWidth || cfg.Height > MaxHeight {
		return "", fmt.Errorf("%w: larger than %dx%d", ErrImage, MaxWidth, MaxHeight)
	}
	return ext, nil
}

// SaveMedia stores an uploaded picture or video, told apart by the file's own bytes.
func (s *Store) SaveMedia(data []byte) (string, error) {
	if ext := sniffVideo(data); ext != "" {
		return s.saveVideo(data, ext)
	}
	return s.SaveImage(data)
}

// SaveImage stores a validated picture under an id derived from its content (the same file twice is one file).
func (s *Store) SaveImage(data []byte) (string, error) {
	ext, err := CheckImage(data)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:])[:16] + "." + ext
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, id)
	if _, err := os.Stat(path); err == nil {
		return id, nil
	}
	if len(s.imagesLocked()) >= maxImages {
		return "", fmt.Errorf("there are already %d slate pictures; delete one first", maxImages)
	}
	if err := writeAtomic(path, data, 0o600); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) imagesLocked() []string {
	entries, _ := os.ReadDir(s.dir)
	var ids []string
	for _, e := range entries {
		if IsImageID(e.Name()) {
			ids = append(ids, e.Name())
		}
	}
	sort.Strings(ids)
	return ids
}

// Images lists the ids of the uploaded pictures and videos.
func (s *Store) Images() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := s.imagesLocked()
	if ids == nil {
		ids = []string{}
	}
	return ids
}

// ImagePath is the file of an uploaded picture; the id is checked so it can never point elsewhere.
func (s *Store) ImagePath(id string) (string, error) {
	if !IsImageID(id) {
		return "", fmt.Errorf("the slate image id is not valid")
	}
	p := filepath.Join(s.dir, id)
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("the slate image %s does not exist", id)
	}
	return p, nil
}

// Frame draws what a spec shows, 1280x720: the card, or the uploaded picture with the title and the text over it
// (unless the spec hides them).
func (s *Store) Frame(sp Spec) (*image.RGBA, error) {
	if sp.Image == "" {
		return RenderCard(sp)
	}
	pic, err := s.decodeImage(sp.Image)
	if err != nil {
		return nil, err
	}
	return RenderPicture(sp, pic)
}

// WritePreview writes a small PNG of Frame, for the panel.
func (s *Store) WritePreview(w io.Writer, sp Spec) error {
	img, err := s.Frame(sp)
	if err != nil {
		return err
	}
	return writePreview(w, img)
}

// decodeImage reads an uploaded picture, or a video's poster. It was checked when it was saved (type, size,
// dimensions).
func (s *Store) decodeImage(id string) (image.Image, error) {
	data, _, err := s.ReadImage(id)
	if err != nil {
		return nil, err
	}
	if _, err := CheckImage(data); err != nil {
		return nil, err
	}
	pic, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrImage, err)
	}
	return pic, nil
}

// ReadImage returns the picture and its content type; for a video, its poster.
func (s *Store) ReadImage(id string) ([]byte, string, error) {
	p, err := s.ImagePath(id)
	if err != nil {
		return nil, "", err
	}
	if IsVideoID(id) {
		b, err := os.ReadFile(filepath.Join(s.dir, posterName(id)))
		if err != nil {
			return nil, "", fmt.Errorf("the slate video %s has no poster", id)
		}
		return b, "image/jpeg", nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, "", err
	}
	ct := "image/png"
	if strings.HasSuffix(id, ".jpg") {
		ct = "image/jpeg"
	}
	return b, ct, nil
}

// DeleteImage removes a picture. Whoever calls it decides whether it is still in use.
func (s *Store) DeleteImage(id string) error {
	if !IsImageID(id) {
		return fmt.Errorf("the slate image id is not valid")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.def.Image == id {
		return ErrInUse
	}
	if IsVideoID(id) {
		_ = os.Remove(filepath.Join(s.dir, posterName(id)))
	}
	if err := os.Remove(filepath.Join(s.dir, id)); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return nil
}
