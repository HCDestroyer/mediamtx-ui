package api

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"nodo/agent/internal/slate"
	"nodo/agent/internal/videos"
)

// The videos that channels play in a loop. Like the pictures of the waiting screen, whoever manages channels manages
// them. A file comes in raw pieces, one after the other: a cut costs one piece, and no request is large.

type videosView struct {
	Videos []videos.Video `json:"videos"`
	// Available is false when nothing can be converted here (no FFmpeg, no libx264); Error says why.
	Available bool   `json:"available"`
	Error     string `json:"error,omitempty"`
	MaxBytes  int64  `json:"maxBytes"`
	// FreeMB is the room left on the disk; absent when the system does not say.
	FreeMB *uint64 `json:"freeMB,omitempty"`
}

func (s *Server) videoRoutes() {
	s.mux.HandleFunc("GET /api/v1/videos", s.auth(s.videosList))
	s.mux.HandleFunc("POST /api/v1/videos", s.auth(s.videosCreate))
	s.mux.HandleFunc("PUT /api/v1/videos/{id}/data", s.auth(s.videosWrite))
	s.mux.HandleFunc("GET /api/v1/videos/{id}/poster", s.auth(s.videosPoster))
	s.mux.HandleFunc("DELETE /api/v1/videos/{id}", s.auth(s.videosDelete))
}

func (s *Server) videosList(w http.ResponseWriter, _ *http.Request) {
	v := videosView{Videos: s.cfg.Videos.List(), Available: true, MaxBytes: videos.MaxBytes}
	if err := s.cfg.Videos.Available(); err != nil {
		v.Available, v.Error = false, err.Error()
	}
	if mb, ok := s.cfg.Videos.FreeMB(); ok {
		v.FreeMB = &mb
	}
	writeJSON(w, http.StatusOK, v)
}

func videoError(w http.ResponseWriter, err error) {
	status := http.StatusUnprocessableEntity
	switch {
	case errors.Is(err, videos.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, videos.ErrTooBig):
		status = http.StatusRequestEntityTooLarge
	case errors.Is(err, videos.ErrFormat):
		status = http.StatusUnsupportedMediaType
	case errors.Is(err, videos.ErrSpace):
		status = http.StatusInsufficientStorage
	case errors.Is(err, videos.ErrOffset), errors.Is(err, videos.ErrState), errors.Is(err, videos.ErrFull):
		status = http.StatusConflict
	}
	writeError(w, status, err.Error())
}

func (s *Server) videosCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string `json:"name"`
		Quality string `json:"quality"`
		Size    int64  `json:"size"`
		MaxSec  int    `json:"maxSec"`
	}
	if !decodeBodyMax(w, r, &body, 1<<12) {
		return
	}
	v, err := s.cfg.Videos.Create(body.Name, body.Quality, body.Size, body.MaxSec)
	if err != nil {
		videoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

// videosWrite takes a piece (?offset=) as it is. When it does not follow what is here, the panel asks for the list and
// goes on from what was received.
func (s *Server) videosWrite(w http.ResponseWriter, r *http.Request) {
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "the offset is not valid")
		return
	}
	body := &patientBody{r: http.MaxBytesReader(w, r.Body, videos.MaxPiece), c: http.NewResponseController(w)}
	v, err := s.cfg.Videos.Write(r.PathValue("id"), offset, body)
	_ = body.c.SetReadDeadline(time.Time{})
	if err != nil {
		videoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// patientBody waits for a slow network, not for one that is gone: until its connection ends nobody else could go on with
// the upload.
type patientBody struct {
	r io.Reader
	c *http.ResponseController
}

const pieceSilence = 15 * time.Second

func (b *patientBody) Read(p []byte) (int, error) {
	_ = b.c.SetReadDeadline(time.Now().Add(pieceSilence))
	return b.r.Read(p)
}

func (s *Server) videosPoster(w http.ResponseWriter, r *http.Request) {
	b, err := s.cfg.Videos.Poster(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no such picture")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	writeJSON(w, http.StatusOK, map[string]string{"contentType": "image/jpeg", "data": base64.StdEncoding.EncodeToString(b)})
}

func (s *Server) videosDelete(w http.ResponseWriter, r *http.Request) {
	v, err := s.cfg.Videos.Get(r.PathValue("id"))
	if err != nil {
		videoError(w, err)
		return
	}
	if name, used := s.mgr.FileInUse(s.cfg.Videos.Path(v.ID)); used {
		writeError(w, http.StatusConflict, "the channel "+name+" plays this video; change its input first")
		return
	}
	if err := s.cfg.Videos.Delete(v.ID); err != nil {
		videoError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// slateFromVideo makes a waiting screen of a converted video and takes that one away: what the waiting screen would not
// take as it was (too large, or of another kind) goes this way.
func (s *Server) slateFromVideo(w http.ResponseWriter, id string) {
	if s.cfg.Videos == nil {
		writeError(w, http.StatusNotFound, "no such video")
		return
	}
	v, err := s.cfg.Videos.Get(id)
	if err != nil {
		videoError(w, err)
		return
	}
	if v.State != videos.Ready || v.FinalSize > slate.MaxVideoBytes {
		videoError(w, videos.ErrState)
		return
	}
	if name, used := s.mgr.FileInUse(s.cfg.Videos.Path(id)); used {
		writeError(w, http.StatusConflict, "the channel "+name+" plays this video")
		return
	}
	data, err := os.ReadFile(s.cfg.Videos.Path(id))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the video")
		return
	}
	image, err := s.cfg.Slate.SaveMedia(data)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = s.cfg.Videos.Delete(id)
	writeJSON(w, http.StatusCreated, map[string]string{"id": image})
}
