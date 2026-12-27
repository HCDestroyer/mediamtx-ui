package restream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Platforms that can be connected.
const (
	platformYouTube  = "youtube"
	platformFacebook = "facebook"
)

// Apps are the operator's own applications at Google and Meta: accounts are connected through them, without anybody
// in between.
type Apps struct {
	YouTube  App `json:"youtube"`
	Facebook App `json:"facebook"`
}

// App is an application: its public id, and Google's client secret or Meta's client token.
type App struct {
	ID     string `json:"id,omitempty"`
	Secret string `json:"secret,omitempty"`
	// Crosspost asks Facebook also for what it takes to show a live video on several pages.
	Crosspost bool `json:"crosspost,omitempty"`
}

func (a Apps) of(platform string) App {
	if platform == platformFacebook {
		return a.Facebook
	}
	return a.YouTube
}

// Account is a YouTube channel or a Facebook page that Nodo publishes with.
type Account struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
	Name     string `json:"name"`
	// Owner is the person of the panel who connected it, the only one who publishes with it.
	Owner string `json:"owner,omitempty"`
	// Ref is the channel's or the page's id at the platform.
	Ref string `json:"ref"`
	// Token is Google's refresh token or the page's token.
	Token string `json:"token"`
	// Broken says the platform no longer takes it: it must be connected again.
	Broken bool `json:"broken,omitempty"`
}

// Post is a live video opened at a platform, kept to go on with it after a restart.
type Post struct {
	Broadcast string    `json:"broadcast"`
	Dest      string    `json:"dest"`
	Account   string    `json:"account"`
	ID        string    `json:"id"`
	Watch     string    `json:"watch"` // where people see it
	URL       string    `json:"url"`
	Key       string    `json:"key"`
	At        time.Time `json:"at"`
	// Title and Description are what the platform has.
	Title       string `json:"title"`
	Description string `json:"description"`
	// Start is the time it was announced for: YouTube wants it again with every change.
	Start time.Time `json:"start"`
}

// words of a live video, for a platform.
type words struct {
	title, description, privacy string
}

// Look is what a platform says of a live video.
type Look struct {
	Watch   string `json:"watch,omitempty"`
	Viewers int    `json:"viewers,omitempty"`
	// Health is what the platform thinks of the video it gets: good, ok, bad or "" when it does not say. Issues are its
	// reasons, with the platform's own codes.
	Health string   `json:"health,omitempty"`
	Issues []string `json:"issues,omitempty"`
	// Crossed are the pages where the crosspost is.
	Crossed []string `json:"crossed,omitempty"`
	Error   string   `json:"error,omitempty"`
	over    bool     // it ended at the platform
}

// platform is what Nodo asks of YouTube and Facebook.
type platform interface {
	// open makes a live video and says where to send it.
	open(ctx context.Context, a Account, d *Destination, w words) (Post, error)
	edit(ctx context.Context, a Account, p Post, w words) error
	end(ctx context.Context, a Account, p Post) error
	look(ctx context.Context, a Account, d Destination, p Post) (Look, error)
	// connect starts the connection of an account with a code; poll asks whether the person has said yes.
	connect(ctx context.Context) (flow, error)
	poll(ctx context.Context, f flow) ([]Account, error)
	// every is the time between looks; lasts, how long a live video may be (0 without a limit).
	every() time.Duration
	lasts() time.Duration
}

// flow is a connection in progress.
type flow struct {
	platform string
	who      string // the person of the panel who asked for it
	secret   string // the code that only the server knows
	Code     string // what the person writes
	URL      string // where
	Until    time.Time
	Every    time.Duration
	last     time.Time
}

var errPending = errors.New("the person has not answered yet")

// web makes the requests to the platforms.
type web struct {
	client *http.Client
	google string // https://oauth2.googleapis.com
	tube   string // https://www.googleapis.com/youtube/v3
	graph  string // https://graph.facebook.com/v27.0

	mu     sync.Mutex
	tokens map[string]googleToken // by refresh token
}

type googleToken struct {
	value string
	until time.Time
}

func newWeb() *web {
	return &web{
		client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		google: "https://oauth2.googleapis.com", tube: "https://www.googleapis.com/youtube/v3", graph: "https://graph.facebook.com/v27.0",
		tokens: map[string]googleToken{},
	}
}

// do makes a request and reads its answer. The errors never carry the address: it may have a token in it.
func (w *web) do(req *http.Request, out any) (status int, raw []byte, err error) {
	res, err := w.client.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return 0, nil, fault{code: codeUnreachable, detail: fmt.Sprintf("%s: %v", req.URL.Host, err)}
	}
	defer res.Body.Close()
	raw, err = io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return res.StatusCode, nil, fault{code: codeUnreachable, detail: req.URL.Host + " cut its answer"}
	}
	if res.StatusCode/100 == 2 && out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return res.StatusCode, raw, fault{code: codeAPI, detail: req.URL.Host + " gave an answer that is not understood"}
		}
	}
	return res.StatusCode, raw, nil
}

func (w *web) form(ctx context.Context, address string, v url.Values, out any) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(v.Encode()))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return w.do(req, out)
}

// platform gives the client of a platform with the operator's application.
func (m *Module) platform(name string) platform {
	m.mu.Lock()
	app := m.st.Apps.of(name)
	m.mu.Unlock()
	if name == platformFacebook {
		return facebook{m.web, app}
	}
	return youtube{m.web, app}
}

func (st *state) account(id string) (Account, bool) {
	i := slices.IndexFunc(st.Accounts, func(a Account) bool { return a.ID == id })
	if i < 0 {
		return Account{}, false
	}
	return st.Accounts[i], true
}

func (st *state) post(broadcast, dest string) (Post, bool) {
	i := slices.IndexFunc(st.Posts, func(p Post) bool { return p.Broadcast == broadcast && p.Dest == dest })
	if i < 0 {
		return Post{}, false
	}
	return st.Posts[i], true
}

// ---- live videos ----

// quiet changes the state without looking again at what is on the air.
func (m *Module) quiet(edit func(st *state)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.st.clone()
	edit(&st)
	if err := m.saveLocked(st); err != nil {
		m.log.Warn("cannot save the restream file", "err", err)
	}
}

func (st *state) forgetPost(broadcast, dest string) {
	st.Posts = slices.DeleteFunc(st.Posts, func(p Post) bool { return p.Broadcast == broadcast && p.Dest == dest })
}

// address says where a destination sends to now. One with an account opens its live video, or goes on with the one it
// had open.
func (m *Module) address(ctx context.Context, broadcast, dest string) (Destination, error) {
	m.mu.Lock()
	i, err := m.st.destination(dest)
	if err != nil {
		m.mu.Unlock()
		return Destination{}, err
	}
	d := m.st.Destinations[i]
	if d.Account == "" {
		m.mu.Unlock()
		return d, nil
	}
	acc, ok := m.st.account(d.Account)
	post, open := m.st.post(broadcast, dest)
	var w words
	if j, err := m.st.broadcast(broadcast); err == nil {
		b := m.st.Broadcasts[j]
		w.title, w.description = b.words(dest)
		w.privacy = b.Privacy
	}
	m.mu.Unlock()
	if !ok || acc.Broken || acc.Owner != d.Owner {
		return d, fault{code: codeAccount}
	}
	p := m.platform(acc.Platform)
	if open && post.Account == acc.ID && (p.lasts() == 0 || time.Since(post.At) < p.lasts()) {
		look, err := p.look(ctx, acc, d, post)
		if err == nil && !look.over {
			d.URL, d.Key = post.URL, post.Key
			return d, nil
		}
		if err != nil && !errors.As(err, new(gone)) {
			return d, m.told(acc, err)
		}
	} else if open { // of another account, or too old to go on
		m.ended(broadcast, dest)
	}
	stream := d.Stream
	post, err = p.open(ctx, acc, &d, w)
	if err != nil {
		return d, m.told(acc, err)
	}
	post.Broadcast, post.Dest, post.Account, post.At = broadcast, dest, acc.ID, time.Now()
	post.Title, post.Description = w.title, w.description
	m.quiet(func(st *state) {
		st.forgetPost(broadcast, dest)
		st.Posts = append(st.Posts, post)
		if i, err := st.destination(dest); err == nil && d.Stream != stream {
			st.Destinations[i].Stream = d.Stream
		}
	})
	d.URL, d.Key = post.URL, post.Key
	return d, nil
}

// gone is the error of something that is no longer at the platform.
type gone struct{ error }

// denied is the error of something the account did not allow Nodo to do.
type denied struct{ error }

func (d denied) Unwrap() error { return d.error }

// told notes that an account no longer works, so the panel asks to connect it again.
func (m *Module) told(a Account, err error) error {
	var f fault
	if errors.As(err, &f) && f.code == codeAccount {
		m.quiet(func(st *state) {
			for i := range st.Accounts {
				if st.Accounts[i].ID == a.ID && st.Accounts[i].Token == a.Token {
					st.Accounts[i].Broken = true
				}
			}
		})
	}
	return err
}

// ended closes the live video of a destination that is no longer on the air.
func (m *Module) ended(broadcast, dest string) {
	m.mu.Lock()
	post, open := m.st.post(broadcast, dest)
	acc, ok := m.st.account(post.Account)
	m.mu.Unlock()
	if !open {
		return
	}
	for try := range 3 {
		if !ok || acc.Broken {
			break
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := m.platform(acc.Platform).end(ctx, acc, post)
		cancel()
		if err == nil || errors.As(err, new(gone)) {
			break
		}
		m.log.Warn("the live video could not be closed at the platform", "platform", acc.Platform, "err", err)
		if try == 2 || !sleep(m.ctx, 3*time.Second) {
			break
		}
	}
	m.quiet(func(st *state) { st.forgetPost(broadcast, dest) })
}

// tidy closes the live videos of what is no longer on the air, after a restart.
func (m *Module) tidy() {
	m.mu.Lock()
	var old []Post
	for _, p := range m.st.Posts {
		r := m.runners[p.Broadcast]
		if r != nil {
			r.mu.Lock()
			on := r.pushers[p.Dest] != nil
			r.mu.Unlock()
			if on {
				continue
			}
		}
		old = append(old, p)
	}
	m.mu.Unlock()
	for _, p := range old {
		m.ended(p.Broadcast, p.Dest)
	}
}

// askNow makes the platforms of a broadcast be asked, and told of a new title, at once.
func (m *Module) askNow(broadcast string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.asked, func(k string, _ time.Time) bool { return strings.HasPrefix(k, broadcast+"/") })
}

// follow asks the platforms how the live videos are doing, and gives them a title that changed.
func (m *Module) follow() {
	type job struct {
		r    *runner
		d    Destination
		a    Account
		post Post
		w    words
	}
	m.mu.Lock()
	var jobs []job
	for id, r := range m.runners {
		bi, err := m.st.broadcast(id)
		if err != nil {
			continue
		}
		for _, d := range m.st.Destinations {
			post, open := m.st.post(id, d.ID)
			acc, ok := m.st.account(d.Account)
			key := id + "/" + d.ID
			if !open || !ok || acc.Broken || m.asked[key].After(time.Now()) {
				continue
			}
			w := words{privacy: m.st.Broadcasts[bi].Privacy}
			w.title, w.description = m.st.Broadcasts[bi].words(d.ID)
			m.asked[key] = time.Now().Add(time.Minute) // until it is known how often
			jobs = append(jobs, job{r, d, acc, post, w})
		}
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Go(func() {
			p := m.platform(j.a.Platform)
			m.mu.Lock()
			m.asked[j.post.Broadcast+"/"+j.d.ID] = time.Now().Add(p.every())
			m.mu.Unlock()
			ctx, cancel := context.WithTimeout(m.ctx, 25*time.Second)
			defer cancel()
			if j.w.title != j.post.Title || j.w.description != j.post.Description {
				if err := p.edit(ctx, j.a, j.post, j.w); err != nil {
					j.r.looked(j.d.ID, Look{Watch: j.post.Watch, Error: m.told(j.a, err).Error()})
					return
				}
				m.quiet(func(st *state) {
					for i := range st.Posts {
						if st.Posts[i].ID == j.post.ID {
							st.Posts[i].Title, st.Posts[i].Description = j.w.title, j.w.description
						}
					}
				})
			}
			look, err := p.look(ctx, j.a, j.d, j.post)
			look.Watch = j.post.Watch
			old := p.lasts() > 0 && time.Since(j.post.At) > p.lasts()
			if err != nil && !errors.As(err, new(gone)) {
				look.Error = m.told(j.a, err).Error()
			} else if err != nil || look.over || old {
				// It ended there, or it is about to: another is opened and the broadcast goes on in it.
				if old {
					_ = p.end(ctx, j.a, j.post)
				}
				m.quiet(func(st *state) { st.forgetPost(j.post.Broadcast, j.d.ID) })
				j.r.renew(j.d.ID)
				return
			}
			j.r.looked(j.d.ID, look)
		})
	}
	wg.Wait()
}

func (r *runner) looked(dest string, l Look) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pushers[dest] != nil {
		if l.Error != "" { // the last known viewers are better than none
			l.Viewers = r.looks[dest].Viewers
		}
		r.looks[dest] = l
	}
}

// renew makes a destination connect again.
func (r *runner) renew(dest string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.looks, dest)
	if p := r.pushers[dest]; p != nil {
		p.reconnect()
	}
}
