package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"

	"nodo/agent/internal/auth"
)

// MediaMTX runs the commands of a path's hooks (runOnReady, runOnDemand...) as the user it runs as, normally root.
// Editing channels is an operator's job; running commands on the machine is not. So whoever is not an administrator
// may only set the one command the panel builds itself (a lower resolution of the channel), and may not touch the
// global configuration nor the defaults every path inherits.

// safeName is a path name that fits a command and an RTSP address without quoting (the panel's SAFE_NAME).
const safeName = `[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*`

// transcodeCommand is what src/core/transcode.ts builds, word for word: FFmpeg reads a channel of this MediaMTX and
// publishes a smaller copy to it. No other address, file or option fits.
var transcodeCommand = regexp.MustCompile(`^ffmpeg -hide_banner -loglevel error -rtsp_transport tcp` +
	` -i rtsp://127\.0\.0\.1:\d{1,5}/` + safeName +
	` -map 0:v:0 -map 0:a:0\? -vf scale=-2:\d{3,4}` +
	` (?:-c:v libx264 -preset veryfast -tune zerolatency|-c:v h264_nvenc -preset p4 -tune ll)` +
	` -b:v \d{1,6}k -maxrate \d{1,6}k -bufsize \d{1,6}k -g 60 -c:a copy` +
	` -f rtsp -rtsp_transport tcp rtsp://127\.0\.0\.1:\d{1,5}/` + safeName + `$`)

const adminHook = "solo un administrador puede poner un comando propio en un canal"

// pathConfProblem says why someone who is not an administrator may not save this path configuration ("" = fine).
func pathConfProblem(conf map[string]any) string {
	for key, v := range conf {
		k := strings.ToLower(key)
		switch {
		case strings.HasPrefix(k, "runon") && !strings.HasSuffix(k, "restart"):
			if v == nil || v == "" {
				continue
			}
			if cmd, ok := v.(string); !ok || !transcodeCommand.MatchString(cmd) {
				return adminHook
			}
		case k == "source":
			// A unix socket is a file: MediaMTX replaces whatever is at that path.
			if src, _ := v.(string); strings.HasPrefix(strings.ToLower(strings.TrimSpace(src)), "unix") {
				return "solo un administrador puede usar un socket del sistema como fuente"
			}
		}
	}
	return ""
}

// managesHost reports whether a role may run commands on the machine and change its global configuration.
func managesHost(role string) bool { return role == auth.RoleAdmin }

// gatewayWriteProblem looks at a change sent to MediaMTX's API by someone who is not an administrator. It returns the
// body to forward, or a message and status when the change is not theirs to make.
func gatewayWriteProblem(w http.ResponseWriter, r *http.Request, path string) (status int, msg string) {
	if !strings.HasPrefix(path, "/v3/config/") {
		return 0, "" // live actions: closing a connection, deleting a recording
	}
	op, _, _ := strings.Cut(strings.TrimPrefix(path, "/v3/config/paths/"), "/")
	switch {
	case !strings.HasPrefix(path, "/v3/config/paths/"):
		return http.StatusForbidden, "solo un administrador puede cambiar la configuración general de MediaMTX"
	case op == "delete":
		return 0, ""
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		return http.StatusBadRequest, "no se pudo leer el cambio"
	}
	var conf map[string]any
	if err := json.Unmarshal(data, &conf); err != nil {
		return http.StatusBadRequest, "el cambio no es un JSON válido"
	}
	if msg := pathConfProblem(conf); msg != "" {
		return http.StatusForbidden, msg
	}
	// What was checked is what is sent: a document with a repeated key could be read one way here and another there.
	clean, _ := json.Marshal(conf)
	r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(clean)), int64(len(clean))
	r.Header.Del("Transfer-Encoding")
	return 0, ""
}
