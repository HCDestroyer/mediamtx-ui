package restream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// facebook publishes on Facebook pages with the Live Video API.
type facebook struct {
	*web
	app App
}

func (facebook) every() time.Duration { return 15 * time.Second }

// lasts: a stream address takes video for eight hours at most. A little before, another live video goes on.
func (facebook) lasts() time.Duration { return 7*time.Hour + 45*time.Minute }

// What is asked of whoever connects a page: its name and token, and to open, change and close a live video on it.
// Showing the video on other pages takes more, and is only asked when the administrator wants it: Meta reviews every
// permission apart, and turns down those that are not used.
const (
	facebookScope = "pages_show_list,pages_read_engagement,pages_manage_posts"
	facebookCross = ",pages_read_user_content,pages_manage_engagement,publish_video"
)

func (f facebook) scope() string {
	if f.app.Crosspost {
		return facebookScope + facebookCross
	}
	return facebookScope
}

func (f facebook) connect(ctx context.Context) (flow, error) {
	if f.app.ID == "" || f.app.Secret == "" {
		return flow{}, invalid("write the application's id and client token first")
	}
	var a struct {
		Secret  string `json:"code"`
		Code    string `json:"user_code"`
		URL     string `json:"verification_uri"`
		Expires int    `json:"expires_in"`
		Every   int    `json:"interval"`
	}
	if err := f.call(ctx, "POST", "/device/login", f.app.ID+"|"+f.app.Secret, url.Values{"scope": {f.scope()}}, &a); err != nil {
		return flow{}, err
	}
	return flow{platform: platformFacebook, secret: a.Secret, Code: a.Code, URL: a.URL, Until: time.Now().Add(time.Duration(a.Expires) * time.Second),
		Every: time.Duration(max(a.Every, 5)) * time.Second}, nil
}

func (f facebook) poll(ctx context.Context, fl flow) ([]Account, error) {
	var a struct {
		Access string `json:"access_token"`
	}
	if err := f.call(ctx, "POST", "/device/login_status", f.app.ID+"|"+f.app.Secret, url.Values{"code": {fl.secret}}, &a); err != nil {
		return nil, err
	}
	var pages struct {
		Data []struct {
			ID, Name string
			Token    string `json:"access_token"`
		}
	}
	if err := f.call(ctx, "GET", "/me/accounts", a.Access, url.Values{"fields": {"id,name,access_token"}, "limit": {"100"}}, &pages); err != nil {
		return nil, err
	}
	var out []Account
	for _, p := range pages.Data {
		if p.Token != "" && pageRe.MatchString(p.ID) {
			out = append(out, Account{Platform: platformFacebook, Name: p.Name, Ref: p.ID, Token: p.Token})
		}
	}
	if len(out) == 0 {
		return nil, fault{code: codeAPI, detail: "no page was allowed"}
	}
	return out, nil
}

// page connects one page with a token made by hand.
func (f facebook) page(ctx context.Context, token string) (Account, error) {
	var p struct{ ID, Name, Category string }
	if err := f.call(ctx, "GET", "/me", token, url.Values{"fields": {"id,name,category"}}, &p); err != nil {
		return Account{}, err
	}
	if p.Category == "" || !pageRe.MatchString(p.ID) {
		return Account{}, invalid("that token is not of a page")
	}
	return Account{Platform: platformFacebook, Name: p.Name, Ref: p.ID, Token: token}, nil
}

// call makes a request to Facebook.
func (f facebook) call(ctx context.Context, method, path, token string, v url.Values, out any) error {
	if v == nil {
		v = url.Values{}
	}
	v.Set("access_token", token)
	var status int
	var raw []byte
	var err error
	if method == http.MethodGet {
		req, rerr := http.NewRequestWithContext(ctx, method, f.graph+path+"?"+v.Encode(), nil)
		if rerr != nil {
			return fault{code: codeAPI, detail: "the request could not be made"}
		}
		status, raw, err = f.do(req, out)
	} else {
		status, raw, err = f.form(ctx, f.graph+path, v, out)
	}
	if err != nil {
		return err
	}
	if status/100 == 2 {
		return nil
	}
	var a struct {
		Error struct {
			Message string
			Code    int
			Subcode int    `json:"error_subcode"`
			User    string `json:"error_user_msg"`
		}
	}
	_ = json.Unmarshal(raw, &a)
	said := fault{code: codeAPI, detail: short(strings.TrimSpace(a.Error.Message))}
	if a.Error.User != "" {
		said.detail = short(a.Error.User)
	}
	if said.detail == "" {
		said.detail = fmt.Sprintf("no reason was given (%d)", status)
	}
	switch {
	case a.Error.Subcode == 1349174 || a.Error.Subcode == 1349172: // not yet, or asked too soon
		return errPending
	case a.Error.Code == 190:
		said.code = codeAccount
	case a.Error.Code == 10 || a.Error.Code/100 == 2: // it takes a permission that was not given
		return denied{said}
	case a.Error.Code == 4 || a.Error.Code == 17 || a.Error.Code == 32 || a.Error.Code == 613:
		said.code = codeQuota
	case a.Error.Code == 100 && a.Error.Subcode == 33: // it does not exist
		return gone{said}
	}
	return said
}

func (f facebook) open(ctx context.Context, a Account, d *Destination, w words) (Post, error) {
	v := url.Values{"status": {"LIVE_NOW"}, "title": {w.title}, "description": {w.description}}
	if w.privacy == privacyPrivate || w.privacy == privacyUnlisted { // a page has no such thing: it waits, unpublished
		v.Set("status", "UNPUBLISHED")
	}
	var live struct {
		ID     string
		Secure string `json:"secure_stream_url"`
	}
	if err := f.call(ctx, "POST", "/"+a.Ref+"/live_videos", a.Token, v, &live); err != nil {
		return Post{}, err
	}
	// The whole address comes in one piece; what follows the application is the key.
	i := strings.LastIndex(live.Secure, "/")
	if i < 0 || !pageRe.MatchString(live.ID) {
		return Post{}, fault{code: codeAPI, detail: "the platform gave an address that cannot be used"}
	}
	p := Post{ID: live.ID, URL: live.Secure[:i+1], Key: live.Secure[i+1:], Watch: "https://www.facebook.com/" + a.Ref + "/live_videos"}
	var link struct {
		Path string `json:"permalink_url"`
	}
	if f.call(ctx, "GET", "/"+live.ID, a.Token, url.Values{"fields": {"permalink_url"}}, &link) == nil && strings.HasPrefix(link.Path, "/") {
		p.Watch = "https://www.facebook.com" + link.Path
	}
	if len(d.Crosspost) > 0 {
		// A page that does not take it is told in the look: Facebook gives no error for it.
		_ = f.cross(ctx, a, p, d.Crosspost)
	}
	return p, checkIngest(p)
}

// cross offers the live video to other pages.
func (f facebook) cross(ctx context.Context, a Account, p Post, pages []CrossPage) error {
	type action struct {
		Page   string `json:"page_id"`
		Action string `json:"action"`
	}
	var list []action
	for _, c := range pages {
		do := "enable_crossposting"
		if c.Post {
			do = "enable_crossposting_and_create_post"
		}
		list = append(list, action{c.ID, do})
	}
	data, _ := json.Marshal(list)
	return f.call(ctx, "POST", "/"+p.ID, a.Token, url.Values{"crossposting_actions": {string(data)}}, nil)
}

// partners are the pages that agreed to show this one's videos.
func (f facebook) partners(ctx context.Context, a Account) ([]CrossPage, error) {
	var list struct {
		Data []struct {
			ID, Name string
			Live     bool `json:"allows_live_crossposts"`
		}
	}
	if err := f.call(ctx, "GET", "/"+a.Ref+"/crosspost_whitelisted_pages", a.Token, url.Values{"fields": {"id,name,allows_live_crossposts"}, "limit": {"100"}}, &list); err != nil {
		return nil, err
	}
	out := []CrossPage{}
	for _, p := range list.Data {
		out = append(out, CrossPage{ID: p.ID, Name: p.Name, Post: p.Live})
	}
	return out, nil
}

func (f facebook) edit(ctx context.Context, a Account, p Post, w words) error {
	return f.call(ctx, "POST", "/"+p.ID, a.Token, url.Values{"title": {w.title}, "description": {w.description}}, nil)
}

func (f facebook) end(ctx context.Context, a Account, p Post) error {
	return f.call(ctx, "POST", "/"+p.ID, a.Token, url.Values{"end_live_video": {"true"}}, nil)
}

func (f facebook) look(ctx context.Context, a Account, d Destination, p Post) (Look, error) {
	fields := "status,live_views"
	if len(d.Crosspost) > 0 {
		fields += ",crossposted_broadcasts{status,from{id,name}}"
	}
	var v struct {
		Status string
		Views  int `json:"live_views"`
		Cross  struct {
			Data []struct {
				Status string
				From   struct{ ID, Name string }
			}
		} `json:"crossposted_broadcasts"`
	}
	if err := f.call(ctx, "GET", "/"+p.ID, a.Token, url.Values{"fields": {fields}}, &v); errors.As(err, new(denied)) {
		return Look{Error: err.Error()}, nil // it goes on without knowing who watches
	} else if err != nil {
		return Look{}, err
	}
	l := Look{Viewers: v.Views}
	switch v.Status {
	case "VOD", "LIVE_STOPPED", "PROCESSING":
		l.over = true
	}
	for _, c := range v.Cross.Data {
		if c.Status == "LIVE" {
			l.Crossed = append(l.Crossed, c.From.Name)
		}
	}
	return l, nil
}
