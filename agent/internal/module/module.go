// Package module is how optional parts of the agent plug into it. A module is a package under agent/modules that
// registers itself from init(); an edition of the agent (agent/cmd/...) decides which modules it carries by importing
// them. A module that is not imported is not in the binary: no code, no routes, no listeners.
//
// The core never imports a module. A module reaches the core only through what this package hands it: the Host when
// the agent starts and the Router when the API is built. Optional interfaces (Closer, AstraImporter and
// configbundle.Extension) add more.
package module

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/media"
	"nodo/agent/internal/slate"
)

// Host is what a module receives when the agent starts, before the services are restored.
type Host struct {
	Ctx     context.Context
	Log     *slog.Logger
	DataDir string
	// Media is what inputs and outputs know about the host. A module may plug an input source (DVB) or a
	// descrambler into it; the services are built with it afterwards.
	Media *media.Config
	// Audit is the agent's history; a module records there the changes made outside the panel (a nil log discards).
	Audit *audit.Log
	// Edition is the build the module runs in ("tv", "radio"...): a module that is the product of one edition and an
	// extra of another starts turned off in the second.
	Edition string
	// Slates makes the waiting screens (cards, uploaded pictures and videos); nil in a host without them.
	Slates *slate.Store
	// People are the accounts of the panel, for a module whose things belong to whoever made them; nil in a host
	// without accounts.
	People People
}

// People is what a module may know of the panel's accounts.
type People interface {
	// Has says whether an account exists, also a disabled one.
	Has(name string) bool
	// Chief is the oldest active administrator, or "" while there is none: what belonged to nobody becomes theirs.
	Chief() string
	// OnRemove runs f after an account is deleted: another one may get its name, and must not find its things.
	OnRemove(f func(name string))
}

// Router adds HTTP routes with the core API's access levels (and its history of changes): Auth lets any signed-in
// caller read and operators change things, Operator is for routes sensitive even to read, Admin requires an
// administrator.
type Router struct {
	Mux                   *http.ServeMux
	Auth, Operator, Admin func(http.HandlerFunc) http.HandlerFunc
	// Support lets the front desk in as well as operators: for subscribers and their devices. Nil means Operator.
	Support func(http.HandlerFunc) http.HandlerFunc
	// Tech lets the field technician in as well as the front desk and operators: for the TVs. Nil means Support.
	Tech func(http.HandlerFunc) http.HandlerFunc
	// Reseller lets in only accounts with the reseller role, for the routes of their own lines (the caller is
	// module.Actor). Nil: the host has no resellers.
	Reseller func(http.HandlerFunc) http.HandlerFunc
}

// Module is an optional part of the agent.
type Module interface {
	// Name is the module's id ("dvb", "descramble"): /api/v1/info lists it and the panel shows its pages.
	Name() string
	// Setup opens the module's files and plugs it into the host. An error stops the agent.
	Setup(h *Host) error
	// Routes adds the module's API.
	Routes(r Router)
}

// Channel is a service as a module that serves viewers sees it.
type Channel struct {
	ID      string
	Name    string
	Number  int // channel number, 0 when none
	Running bool
	Hidden  bool // hidden services are never offered to viewers
	// Audio and Subtitles are the languages the output announces (ISO 639-2), in PID order; empty when unknown.
	Audio, Subtitles []string
}

// Streams is what a module that serves viewers gets once the services exist: the channels, and the core's streaming
// for a viewer the module already let in (it applies its own rules and limits).
type Streams interface {
	// Channels lists the services: numbered ones first by number, then the rest by name.
	Channels() []Channel
	// ServeTS streams a channel as a continuous MPEG-TS until the viewer leaves.
	ServeTS(w http.ResponseWriter, r *http.Request, id, user string)
	// ServeHLS answers "<id>.m3u8", "<id>/index.m3u8" or "<id>/<n>.ts"; query is appended to segment links.
	ServeHLS(w http.ResponseWriter, r *http.Request, name, user, query string)
	// Outputs lists the output addresses of a service, for a module that manages some of them (the multicast plan).
	Outputs(id string) ([]string, error)
	// SetOutputs replaces the output addresses of a service and saves it; a running service restarts. lcn sets the
	// logical channel number its transport stream carries in a NIT at the same time: -1 leaves it, 0 removes it.
	SetOutputs(id string, urls []string, lcn int) error
	// LCN is the logical channel number the service's transport stream carries; 0 when none.
	LCN(id string) int
	// ServiceID is the program number (service_id) the service carries in its transport stream; 0 when unknown.
	ServiceID(id string) int
}

// Programme is an event of a channel's guide.
type Programme struct {
	Title, Description string
	Lang               string // ISO 639-2, when the broadcaster said
	Start              time.Time
	Duration           time.Duration
}

// GuideSource is a Streams that knows what each channel shows now and next (from the EIT of its source). A module
// type-asserts its Streams to find it.
type GuideSource interface {
	NowNext(id string) (now, next *Programme)
}

// RawStreams is a Streams that also hands a channel's MPEG-TS to a module that sends it somewhere else.
type RawStreams interface {
	// OpenTS subscribes to a running channel. The chunks are shared: they are only read. Whoever falls behind is cut,
	// so they must be taken at once; data is closed when the channel stops. stop ends the subscription.
	OpenTS(id string) (data <-chan []byte, stop func(), err error)
}

// InputSource is implemented by a Streams that tells the addresses a service reads, with their options and secrets.
type InputSource interface {
	Inputs(id string) []string
}

// SignalSource is a Streams that tells which running channels get their source: id → true when at least one input
// brings data. Channels stopped on purpose are left out.
type SignalSource interface {
	Signals() map[string]bool
}

// ScheduleSource is a Streams that also knows the days ahead of each channel (from the EIT schedule of its source).
type ScheduleSource interface {
	Schedule(id string) []Programme
}

// Group is a multicast group a channel is sent to.
type Group struct {
	Channel string // service id
	IP      string
	Port    int
	RTP     bool
}

// GroupSource is a module that knows the site's multicast groups (the multicast plan). Other modules (the
// multicast to HTTP gateway) find it among All() and ask it which groups exist.
type GroupSource interface {
	Groups() []Group
}

// SlateUser is a module that plays the waiting screens' pictures: one in use is not deleted.
type SlateUser interface {
	UsesSlate(id string) bool
}

// Starter is a module that needs the services: Start runs once they are restored and the streaming is ready,
// before the API listens. An error stops the agent.
type Starter interface {
	Start(s Streams) error
}

// Closer is a module that holds something to release when the agent stops.
type Closer interface {
	Close()
}

// Switcher is a module the administrator can turn off. /api/v1/info lists those that are, and the panel leaves out
// their pages except the one that turns them on.
type Switcher interface {
	Off() bool
}

// SwitchedOff lists the names of the modules that are turned off.
func SwitchedOff(list []Module) []string {
	var out []string
	for _, m := range list {
		if s, ok := m.(Switcher); ok && s.Off() {
			out = append(out, m.Name())
		}
	}
	return out
}

// AstraImporter is a module that takes its part of an Astra JSON export (POST /api/v1/import/astra-config).
type AstraImporter interface {
	// AstraKey names the part in the answer: the items go under the key and the number created under <key>Created.
	AstraKey() string
	// ImportAstraConfig creates what the file brings (nothing when dryRun) and reports every item.
	ImportAstraConfig(data []byte, dryRun bool) (created int, items any, err error)
	// PrepareAstraServices lets the services of the same file refer to what ImportAstraConfig would create.
	PrepareAstraServices(data []byte, cfg *media.Config)
}

var (
	mu       sync.Mutex
	registry = map[string]Module{}
)

// Register adds a module; modules call it from init(). Two modules with the same name are a programming error.
func Register(m Module) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := registry[m.Name()]; dup {
		panic(fmt.Sprintf("module %q registered twice", m.Name()))
	}
	registry[m.Name()] = m
}

// All lists the registered modules by name.
func All() []Module {
	mu.Lock()
	defer mu.Unlock()
	out := make([]Module, 0, len(registry))
	for _, m := range registry {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

// Names lists the names of modules.
func Names(list []Module) []string {
	out := make([]string, 0, len(list))
	for _, m := range list {
		out = append(out, m.Name())
	}
	return out
}

type actorKey struct{}

// WithActor records who makes a request (an account name, or "api" for the token), for a module that keeps its own
// record of who did what (a payment registered at the front desk).
func WithActor(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, actorKey{}, name)
}

type roleKey struct{}

// WithRole records the role of who makes a request, for an answer that shows more to an administrator.
func WithRole(ctx context.Context, role string) context.Context {
	return context.WithValue(ctx, roleKey{}, role)
}

// Role is the role WithRole recorded; "" when unknown.
func Role(ctx context.Context) string {
	role, _ := ctx.Value(roleKey{}).(string)
	return role
}

// Actor is who makes the request, as WithActor recorded it; "" when unknown.
func Actor(ctx context.Context) string {
	name, _ := ctx.Value(actorKey{}).(string)
	return name
}
