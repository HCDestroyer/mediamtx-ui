package api

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net/http"

	"nodo/agent/internal/module"
	"nodo/agent/internal/slate"
)

// The waiting screen: the agent-wide default and the pictures services can use. Reading is open to every signed-in
// role; changing the default is an administrator's job (it reaches every channel that follows it), uploading or
// deleting a picture is an operator's.

type slateView struct {
	Default slate.Settings `json:"default"`
	Images  []string       `json:"images"`
	// Available is false when the clips cannot be built here (no FFmpeg, no libx264); Error says why.
	Available bool   `json:"available"`
	Error     string `json:"error,omitempty"`
	MaxBytes  int    `json:"maxBytes"`
	MaxWidth  int    `json:"maxWidth"`
	MaxHeight int    `json:"maxHeight"`
	// MaxVideoBytes and MaxVideoSec bound an uploaded video (a longer one is cut); absent on agents without videos.
	MaxVideoBytes int `json:"maxVideoBytes"`
	MaxVideoSec   int `json:"maxVideoSec"`
}

func (s *Server) slateView() slateView {
	st := s.cfg.Slate
	v := slateView{Default: st.Default(), Images: st.Images(), Available: true, MaxBytes: slate.MaxImageBytes, MaxWidth: slate.MaxWidth, MaxHeight: slate.MaxHeight, MaxVideoBytes: slate.MaxVideoBytes, MaxVideoSec: slate.MaxVideoSec}
	if err := st.Available(); err != nil {
		v.Available, v.Error = false, err.Error()
	}
	return v
}

func (s *Server) slateGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.slateView())
}

func (s *Server) slatePut(w http.ResponseWriter, r *http.Request) {
	var d slate.Settings
	if !decodeBodyMax(w, r, &d, 1<<12) {
		return
	}
	if err := s.cfg.Slate.SetDefault(d); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	s.mgr.ReloadSlates()
	writeJSON(w, http.StatusOK, s.slateView())
}

// slateUpload takes the picture or the video as base64 in a JSON body ({"data": "..."}): the panel's transports (the
// browser and the Android app) only speak JSON, and no multipart parser then sits in front of an untrusted file. The
// type is decided by the file's own bytes, never by anything the client says; a video is checked with FFmpeg.
func (s *Server) slateUpload(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data  string `json:"data"`
		Video string `json:"video"` // instead: one of the converted videos
	}
	if !decodeBodyMax(w, r, &body, slate.MaxVideoBytes*4/3+1024) {
		return
	}
	if body.Video != "" {
		s.slateFromVideo(w, body.Video)
		return
	}
	data, err := base64.StdEncoding.DecodeString(body.Data)
	if err != nil {
		writeError(w, http.StatusBadRequest, "the picture is not valid base64")
		return
	}
	id, err := s.cfg.Slate.SaveMedia(data)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

// slateImage returns a picture (for a video, its poster) as {contentType, data (base64)} for the panel's thumbnail.
func (s *Server) slateImage(w http.ResponseWriter, r *http.Request) {
	data, ct, err := s.cfg.Slate.ReadImage(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no such picture")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	writeJSON(w, http.StatusOK, map[string]string{"contentType": ct, "data": base64.StdEncoding.EncodeToString(data)})
}

func (s *Server) slateDeleteImage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !slate.IsImageID(id) {
		writeError(w, http.StatusBadRequest, "the picture id is not valid")
		return
	}
	for _, m := range module.All() {
		if u, ok := m.(module.SlateUser); ok && u.UsesSlate(id) {
			writeError(w, http.StatusConflict, "a restream uses this picture; change its backup first")
			return
		}
	}
	if s.mgr.SlateInUse(id) {
		writeError(w, http.StatusConflict, "a service uses this picture; change its waiting screen first")
		return
	}
	if err := s.cfg.Slate.DeleteImage(id); err != nil {
		if errors.Is(err, slate.ErrInUse) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not delete the picture")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// slatePreview draws the card a channel would show ({"title", "text", "background", "image", "hideText"}), small, for
// the panel. Empty background and image mean the agent's default (its picture included). Nothing is stored and FFmpeg
// is not involved: the agent draws the card itself.
func (s *Server) slatePreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title      string `json:"title"`
		Text       string `json:"text"`
		Background string `json:"background"`
		Image      string `json:"image"`
		HideText   bool   `json:"hideText"`
	}
	if !decodeBodyMax(w, r, &body, 1<<12) {
		return
	}
	c := slate.Channel{Mode: slate.On, Title: body.Title, Text: body.Text, Background: body.Background, Image: body.Image, HideText: body.HideText}
	if err := c.Validate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	sp, _ := slate.Resolve(&c, s.cfg.Slate.Default(), "") // the panel sends the channel's name as title when it has none
	if sp.Image != "" {
		if _, err := s.cfg.Slate.ImagePath(sp.Image); err != nil {
			writeError(w, http.StatusNotFound, "no such picture")
			return
		}
	}
	var buf bytes.Buffer
	if err := s.cfg.Slate.WritePreview(&buf, sp); err != nil {
		writeError(w, http.StatusInternalServerError, "the preview could not be drawn")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"contentType": "image/png", "data": base64.StdEncoding.EncodeToString(buf.Bytes())})
}
