package restream

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// youtube publishes on YouTube channels with its Live Streaming API.
type youtube struct {
	*web
	app App
}

func (youtube) every() time.Duration { return time.Minute } // each look spends from the application's daily quota
func (youtube) lasts() time.Duration { return 0 }

const youtubeScope = "https://www.googleapis.com/auth/youtube"

func (y youtube) connect(ctx context.Context) (flow, error) {
	if y.app.ID == "" || y.app.Secret == "" {
		return flow{}, invalid("write the application's id and secret first")
	}
	var a struct {
		Device  string `json:"device_code"`
		Code    string `json:"user_code"`
		URL     string `json:"verification_url"`
		Expires int    `json:"expires_in"`
		Every   int    `json:"interval"`
	}
	status, raw, err := y.form(ctx, y.google+"/device/code", url.Values{"client_id": {y.app.ID}, "scope": {youtubeScope}}, &a)
	if err != nil {
		return flow{}, err
	}
	if status != 200 || a.Device == "" {
		return flow{}, fault{code: codeAPI, detail: googleSaid(raw)}
	}
	return flow{platform: platformYouTube, secret: a.Device, Code: a.Code, URL: a.URL, Until: time.Now().Add(time.Duration(a.Expires) * time.Second),
		Every: time.Duration(max(a.Every, 5)) * time.Second}, nil
}

func (y youtube) poll(ctx context.Context, f flow) ([]Account, error) {
	var a struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int    `json:"expires_in"`
	}
	status, raw, err := y.form(ctx, y.google+"/token", url.Values{"client_id": {y.app.ID}, "client_secret": {y.app.Secret}, "device_code": {f.secret},
		"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}, &a)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		switch said := googleSaid(raw); {
		case strings.Contains(said, "authorization_pending"), strings.Contains(said, "slow_down"):
			return nil, errPending
		default:
			return nil, fault{code: codeAPI, detail: said}
		}
	}
	if a.Refresh == "" {
		return nil, fault{code: codeAPI, detail: "Google gave no lasting permission"}
	}
	y.keep(a.Refresh, a.Access, a.Expires)
	acc := Account{Platform: platformYouTube, Token: a.Refresh}
	var list struct {
		Items []struct {
			ID      string
			Snippet struct{ Title string }
		}
	}
	if err := y.call(ctx, acc, "GET", "/channels", url.Values{"part": {"snippet"}, "mine": {"true"}}, nil, &list); err != nil {
		return nil, err
	}
	if len(list.Items) == 0 {
		return nil, fault{code: codeAPI, detail: "that Google account has no YouTube channel"}
	}
	acc.Ref, acc.Name = list.Items[0].ID, list.Items[0].Snippet.Title
	return []Account{acc}, nil
}

func (y youtube) keep(refresh, access string, seconds int) {
	y.mu.Lock()
	y.tokens[refresh] = googleToken{access, time.Now().Add(time.Duration(seconds-60) * time.Second)}
	y.mu.Unlock()
}

// token is the short-lived permission for the requests.
func (y youtube) token(ctx context.Context, refresh string) (string, error) {
	y.mu.Lock()
	t := y.tokens[refresh]
	y.mu.Unlock()
	if time.Now().Before(t.until) {
		return t.value, nil
	}
	var a struct {
		Access  string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	status, raw, err := y.form(ctx, y.google+"/token", url.Values{"client_id": {y.app.ID}, "client_secret": {y.app.Secret}, "refresh_token": {refresh},
		"grant_type": {"refresh_token"}}, &a)
	if err != nil {
		return "", err
	}
	if status != 200 || a.Access == "" {
		said := googleSaid(raw)
		if strings.Contains(said, "invalid_grant") {
			return "", fault{code: codeAccount, detail: said}
		}
		return "", fault{code: codeAPI, detail: said}
	}
	y.keep(refresh, a.Access, a.Expires)
	return a.Access, nil
}

// call makes a request to YouTube.
func (y youtube) call(ctx context.Context, a Account, method, path string, q url.Values, body, out any) error {
	token, err := y.token(ctx, a.Token)
	if err != nil {
		return err
	}
	var data []byte
	if body != nil {
		if data, err = json.Marshal(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, y.tube+path+"?"+q.Encode(), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	status, raw, err := y.do(req, out)
	switch {
	case err != nil:
		return err
	case status/100 == 2:
		return nil
	}
	said := googleSaid(raw)
	f := fault{code: codeAPI, detail: said}
	switch {
	case status == http.StatusUnauthorized:
		y.mu.Lock()
		delete(y.tokens, a.Token)
		y.mu.Unlock()
		f.code = codeAccount
	case strings.Contains(said, "quotaExceeded"), strings.Contains(said, "rateLimitExceeded"), strings.Contains(said, "userRequestsExceedRateLimit"):
		f.code = codeQuota
	case status == http.StatusNotFound:
		return gone{f}
	}
	return f
}

// googleSaid is the reason of a refusal: Google writes it in two ways.
func googleSaid(raw []byte) string {
	var a struct {
		Error       json.RawMessage `json:"error"`
		Description string          `json:"error_description"`
	}
	_ = json.Unmarshal(raw, &a)
	var code string
	if json.Unmarshal(a.Error, &code) == nil {
		return strings.TrimSpace(code + " " + short(a.Description))
	}
	var e struct {
		Message string
		Errors  []struct{ Reason string }
	}
	if json.Unmarshal(a.Error, &e) == nil && e.Message != "" {
		if len(e.Errors) > 0 {
			return e.Errors[0].Reason + ": " + short(e.Message)
		}
		return short(e.Message)
	}
	return "no reason was given"
}

func short(s string) string {
	if len(s) > 300 {
		return strings.ToValidUTF8(s[:300], "") + "…"
	}
	return s
}

// clean takes out what YouTube does not accept in its texts.
func (youtube) clean(s string) string { return strings.NewReplacer("<", "", ">", "").Replace(s) }

type tubeStream struct {
	ID  string `json:"id"`
	CDN struct {
		Info struct {
			Name    string `json:"streamName"`
			Address string `json:"ingestionAddress"`
			Secure  string `json:"rtmpsIngestionAddress"`
		} `json:"ingestionInfo"`
	} `json:"cdn"`
	Status struct {
		Health struct {
			Status string `json:"status"`
			Issues []struct {
				Type     string `json:"type"`
				Severity string `json:"severity"`
			} `json:"configurationIssues"`
		} `json:"healthStatus"`
	} `json:"status"`
}

func (y youtube) stream(ctx context.Context, a Account, d *Destination) (tubeStream, error) {
	if d.Stream != "" {
		var list struct{ Items []tubeStream }
		if err := y.call(ctx, a, "GET", "/liveStreams", url.Values{"part": {"id,cdn"}, "id": {d.Stream}}, nil, &list); err != nil {
			return tubeStream{}, err
		}
		if len(list.Items) > 0 {
			return list.Items[0], nil
		}
	}
	var s tubeStream
	err := y.call(ctx, a, "POST", "/liveStreams", url.Values{"part": {"snippet,cdn,contentDetails"}}, map[string]any{
		"snippet":        map[string]any{"title": y.clean(d.Name)},
		"cdn":            map[string]any{"frameRate": "variable", "resolution": "variable", "ingestionType": "rtmp"},
		"contentDetails": map[string]any{"isReusable": true},
	}, &s)
	d.Stream = s.ID
	return s, err
}

func (y youtube) open(ctx context.Context, a Account, d *Destination, w words) (Post, error) {
	s, err := y.stream(ctx, a, d)
	if err != nil {
		return Post{}, err
	}
	p := Post{URL: s.CDN.Info.Secure, Key: s.CDN.Info.Name}
	if p.URL == "" {
		p.URL = s.CDN.Info.Address
	}
	if err := checkIngest(p); err != nil {
		return Post{}, err
	}
	privacy := w.privacy
	if privacy == "" {
		privacy = privacyPublic
	}
	var b struct{ ID string }
	start := time.Now().UTC().Truncate(time.Second)
	// YouTube puts it on the air as soon as it gets video, and does not end it when the video stops for a moment: Nodo
	// says when it is over.
	err = y.call(ctx, a, "POST", "/liveBroadcasts", url.Values{"part": {"snippet,status,contentDetails"}}, map[string]any{
		"snippet": map[string]any{"title": y.clean(w.title), "description": y.clean(w.description), "scheduledStartTime": start.Format(time.RFC3339)},
		"status":  map[string]any{"privacyStatus": privacy, "selfDeclaredMadeForKids": false},
		"contentDetails": map[string]any{"enableAutoStart": true, "enableAutoStop": false,
			"monitorStream": map[string]any{"enableMonitorStream": false}},
	}, &b)
	if err != nil {
		return Post{}, err
	}
	if err := y.call(ctx, a, "POST", "/liveBroadcasts/bind", url.Values{"part": {"id"}, "id": {b.ID}, "streamId": {s.ID}}, nil, nil); err != nil {
		_ = y.call(ctx, a, "DELETE", "/liveBroadcasts", url.Values{"id": {b.ID}}, nil, nil) // it would stay announced
		return Post{}, err
	}
	p.ID, p.Start, p.Watch = b.ID, start, "https://www.youtube.com/watch?v="+url.QueryEscape(b.ID)
	return p, nil
}

// checkIngest refuses an address that is not a video server's: it goes to FFmpeg.
func checkIngest(p Post) error {
	d := Destination{Name: "x", Platform: "x", URL: p.URL, Key: p.Key}
	if err := d.clean(); err != nil || !d.rtmp() {
		return fault{code: codeAPI, detail: "the platform gave an address that cannot be used"}
	}
	return nil
}

func (y youtube) edit(ctx context.Context, a Account, p Post, w words) error {
	return y.call(ctx, a, "PUT", "/liveBroadcasts", url.Values{"part": {"snippet"}}, map[string]any{
		"id":      p.ID,
		"snippet": map[string]any{"title": y.clean(w.title), "description": y.clean(w.description), "scheduledStartTime": p.Start.UTC().Format(time.RFC3339)},
	}, nil)
}

func (y youtube) end(ctx context.Context, a Account, p Post) error {
	return y.call(ctx, a, "POST", "/liveBroadcasts/transition", url.Values{"part": {"id"}, "id": {p.ID}, "broadcastStatus": {"complete"}}, nil, nil)
}

func (y youtube) look(ctx context.Context, a Account, d Destination, p Post) (Look, error) {
	var list struct {
		Items []struct {
			Status     struct{ LifeCycleStatus string }
			Statistics struct{ ConcurrentViewers string }
		}
	}
	if err := y.call(ctx, a, "GET", "/liveBroadcasts", url.Values{"part": {"status,statistics"}, "id": {p.ID}}, nil, &list); err != nil {
		return Look{}, err
	}
	if len(list.Items) == 0 {
		return Look{over: true}, nil
	}
	var l Look
	switch list.Items[0].Status.LifeCycleStatus {
	case "complete", "revoked":
		l.over = true
		return l, nil
	}
	l.Viewers, _ = strconv.Atoi(list.Items[0].Statistics.ConcurrentViewers)
	if d.Stream == "" {
		return l, nil
	}
	var streams struct{ Items []tubeStream }
	if err := y.call(ctx, a, "GET", "/liveStreams", url.Values{"part": {"status"}, "id": {d.Stream}}, nil, &streams); err != nil {
		return l, err
	}
	if len(streams.Items) > 0 {
		h := streams.Items[0].Status.Health
		if h.Status != "noData" {
			l.Health = h.Status
		}
		for _, i := range h.Issues {
			if i.Severity != "info" {
				l.Issues = append(l.Issues, i.Type)
			}
		}
	}
	return l, nil
}
