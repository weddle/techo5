package tessera

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The wire protocol, as Tessera's add-on speaks it to a screen (its docs/PAGES.md and the screen_message
// action of its firmware). Every message is one compact JSON object, at most MaxMessage bytes, handed to
// the screen_message action, and every one is answered with the screen's status and what it can do.
//
// A conversation starts with a hello, which the screen answers with a session of its own making. Every
// later message carries that session, a sequence number one past the last and the revision of the layout
// it belongs to. A layout comes as a begin, its pages, its tiles and a commit; nothing of it is used
// before the commit, so a layout cut off half way leaves the last one standing. After that only small
// messages come: a tile's new state, a page's top bar, a value shared by several bar items, a change of
// titles and names, and a ping now and then that checks the screen still holds the same revision.
//
// The status words are protocol, not text for people: the add-on reads them, in English, whatever
// language anything else is in.

// Protocol is the version of the page protocol this speaks, the second: a screen that answers a hello
// with another one is sent nothing.
const Protocol = 2

// MaxMessage is the most bytes one message may have. The add-on never sends more, and a screen refuses
// more.
const MaxMessage = 4096

// The status words.
const (
	StatusReady    = "Ready for tile configuration"
	StatusLoading  = "Loading tiles"
	StatusSynced   = "Synced"
	StatusResend   = "Resend needed"
	sessionPrefix  = "Session:"
	errPrefix      = "Error: "
	errProtocol    = errPrefix + "protocol version"
	errTooLarge    = errPrefix + "message too large"
	errUnreadable  = errPrefix + "invalid message"
	errInvalid     = errPrefix + "invalid layout"
	errIncomplete  = errPrefix + "incomplete layout"
	defaultBarStep = 6
)

// Capabilities is what the screen tells the add-on it can take, in every answer. The add-on sends nothing
// a screen did not say it takes, so this is also what keeps it to what the screen can draw.
type Capabilities struct {
	// Physical cells are local validation data. The sender gets these
	// separately from the Screen layout sensor.
	columns, rows int
	MaxTiles      int
	MaxPages      int
	MaxBarItems   int

	// TileSizes are the sizes a tile may have: single, wide, tall, square, full and spans like "3x2".
	TileSizes []string

	// Features are the newer options taken, by the names the add-on gives them.
	Features    []string
	GroupCovers bool // negotiated separately on a live manager link

	// PluginAPI is the plugin API the screen speaks and Plugins the plugins it has, with Features naming
	// "plugins": a layout with a plugin's tile goes only to a screen that says both (docs/PLUGINS.md).
	PluginAPI string
	Plugins   []Plugin

	// The older options, each a flag of its own.
	BarValues, AppearanceUpdates, GroupLamps, TileKeys, TileRepeats, FreePages bool
}

// Answer is what the screen_message action answers with. Home Assistant hands it to the add-on as the
// action's response.
type Answer struct {
	Status   string `json:"status"`
	Rev      string `json:"rev"`
	Protocol int    `json:"protocol"`
	Request  string `json:"request"`
	Session  string `json:"session"`
	Seq      uint32 `json:"seq"`
	Applied  bool   `json:"applied"`

	BarValues         int `json:"bar_values"`
	AppearanceUpdates int `json:"appearance_updates"`
	GroupLamps        int `json:"group_lamps"`
	TileKeys          int `json:"tile_keys"`
	TileRepeats       int `json:"tile_repeats"`
	FreePages         int `json:"free_pages"`

	MaxTiles    int `json:"max_tiles"`
	MaxPages    int `json:"max_pages"`
	MaxBarItems int `json:"max_bar_items"`

	Features  []string `json:"features"`
	TileSizes []string `json:"tile_sizes"`

	PluginAPI string   `json:"plugin_api,omitempty"`
	Plugins   []Plugin `json:"plugins,omitempty"`
}

// Plugin is a plugin the screen has, as its hello names it: its id, its version and its tiles' ids.
type Plugin struct {
	ID      string   `json:"id"`
	Version string   `json:"version"`
	Tiles   []string `json:"tiles"`
}

// envelope is what every message carries, whatever it is.
type envelope struct {
	V       int    `json:"v"`
	Op      string `json:"op"`
	Request string `json:"request"`
	Empty   bool   `json:"empty"`
	Session string `json:"session"`
	Seq     uint32 `json:"seq"`
	Rev     string `json:"rev"`
}

// Begin opens a layout: how many pages and tiles are coming, the title, the home page, and the region's
// ways of writing a clock and a number, which are kept as they came.
type Begin struct {
	Inbox     string `json:"inbox"`
	Title     string `json:"title"`
	Pages     int    `json:"pages"`
	Tiles     int    `json:"tiles"`
	Home      int    `json:"home"`
	Keepalive int    `json:"keepalive"`
	Clock24h  bool   `json:"clock_24h"`
	Grid      []int  `json:"grid,omitempty"`

	Numbers      json.RawMessage `json:"numbers,omitempty"`
	GroupMin     json.RawMessage `json:"group_min,omitempty"`
	PercentSpace json.RawMessage `json:"percent_space,omitempty"`
}

// Tile is one tile: where it sits and what it shows. The first message places it (Slot, or In and K for a
// key of a bedside clock, or Bar for a tile of the top bar alone); a state message after that changes what
// it shows and leaves where it sits. A, O and X are the entity's attributes, the tile's options (its kind,
// size, icon and color) and its extras (a forecast, an artist), kept as they came until something draws
// them. History is a sensor's recent values, which come beside the extras rather than in them.
type Tile struct {
	I      int             `json:"i"`
	Slot   *int            `json:"slot,omitempty"`
	In     *int            `json:"in,omitempty"`
	K      json.RawMessage `json:"k,omitempty"`
	Bar    int             `json:"bar,omitempty"`
	Entity string          `json:"entity"`
	Name   string          `json:"name"`
	State  string          `json:"state"`
	A      json.RawMessage `json:"a,omitempty"`
	O      json.RawMessage `json:"o,omitempty"`
	X      json.RawMessage `json:"x,omitempty"`

	// These belong to the live draw or gesture. Never received or saved per tile.
	floor   *floorClock
	request *actionRequest
	climate *rangeReport // only a complete live pair, never cloned or serialized
	grant   uint64
	numbers NumberFormat
	// linked is state supplied by this manager session, never a restored list of devices.
	linked      bool
	lamps       *lampGroup // current session only, never cloned or serialized
	covers      *coverGroup
	energyPeer  uint64          // same live keyed connection as the Energy marker
	instrument  *instrumentLink // one current, fully described console tile
	lampScope   uint64          // one full state of a parent lamp, never serialized
	lampRows    []LampSetting   // immutable, private to this frame
	outputs     *playerOutputs  // private manager labels for this complete player report
	following   bool            // reported state belongs to another player, whose identity is never retained
	taskFrame   uint64          // one full, live list report, never restored from disk
	playerFrame uint64          // changes with the player or its media, even within the same layout revision
	untimedAt   time.Time       // first complete untimed playing report for the current title

	// Icon is the icon worked out from the state, which a state message carries beside the options.
	Icon json.RawMessage `json:"icon,omitempty"`
	// History is a sensor tile's recent values, {"hours": 24, "values": [...]}, oldest first and null
	// where there was none yet.
	History json.RawMessage `json:"history,omitempty"`
}

// Page is one page: its stable id, its title, whether it has a Home control, whether it is left out of the
// page dots and swipes (a detail page), and its top bar's items.
type Page struct {
	P           int             `json:"p"`
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	HomeControl bool            `json:"home_control"`
	Excluded    bool            `json:"excluded"`
	Items       json.RawMessage `json:"items"`
	Dock        *bool           `json:"dock,omitempty"`
	Icon        json.RawMessage `json:"icon,omitempty"`
	Sections    sections        `json:"sections,omitempty"`
}

// barValue is one value for several items of the top bars: each target is a page times the step (W, six
// unless it says) plus the item's place in that page's bar.
type barValue struct {
	Item    json.RawMessage `json:"item"`
	Targets []int           `json:"targets"`
	W       int             `json:"w"`
}

// appearance changes titles, names and backgrounds only, from the revision named Base to the message's own.
type appearance struct {
	Base  string  `json:"base"`
	Title *string `json:"title"`
	Pages []struct {
		P     *int    `json:"p"`
		Title *string `json:"title"`
	} `json:"pages"`
	Tiles []struct {
		I          *int            `json:"i"`
		Name       *string         `json:"name"`
		Background json.RawMessage `json:"background"`
	} `json:"tiles"`
}

// Layout is a whole layout as the add-on sent it, with the latest state of every tile. It is what is saved
// and what something draws.
type Layout struct {
	Rev   string `json:"rev"`
	Begin Begin  `json:"begin"`
	Pages []Page `json:"pages"`
	Tiles []Tile `json:"tiles"`

	// A cached fallback for a different negotiated manager profile needs
	// a full layout, even when the editor revision has not changed.
	ManagerActions bool `json:"manager_actions,omitempty"`

	// Backgrounds are the tiles' backgrounds an appearance message changed, by tile, which until then are
	// in the tile's options.
	Backgrounds map[int]json.RawMessage `json:"backgrounds,omitempty"`

	// gotPages and gotTiles are which pages and tiles of a layout being sent have come.
	gotPages, gotTiles []bool
	// A previous release may have been sent older fallbacks for the same revision.
	// Keep it visible while the sender negotiates and replaces its options.
	refresh bool
	// A fresh transaction for transient links keeps the stored geometry.
	relink bool
}

// complete is whether every page and every tile the begin promised has come.
func (l *Layout) complete() bool {
	return !slices.Contains(l.gotPages, false) && !slices.Contains(l.gotTiles, false)
}

func (l *Layout) clone() *Layout {
	if l == nil {
		return nil
	}
	b, err := json.Marshal(l)
	if err != nil {
		return nil
	}
	var out Layout
	if json.Unmarshal(b, &out) != nil {
		return nil
	}
	out.refresh = l.refresh
	for i := range out.Tiles {
		out.Tiles[i].forgetLightSettings()
		out.Tiles[i].following = l.Tiles[i].following
		out.Tiles[i].takeOutputs(false)
	}
	return &out
}

// Receiver is the screen's side of the conversation: the session, the layout in force, the one being
// sent, and the status. Safe for use from several goroutines, as Home Assistant may call the action
// while an earlier call is still being answered.
type Receiver struct {
	caps         Capabilities
	manager      managerState
	peerEpoch    uint64               // current keyed connection epoch at hello
	touchSession atomic.Uint64        // disarm confirmations and touches across session changes
	touchLayout  atomic.Pointer[byte] // one identity per committed or restored layout

	// save keeps a layout that has just come into force; newID makes a session. Both are replaced in tests.
	save  func(*Layout) error
	newID func() string

	// changed hears every status, applied every layout that comes into force (it must not change it), and
	// drawn every message that changed what the screen shows: a layout, a tile's state, a top bar, a title.
	changed     func(status string)
	applied     func(*Layout)
	drawn       func()
	history     func([]byte, uint64) bool
	calendar    func([]byte, uint64, uint64) bool
	historyView uint32
	energy      func([]byte, uint64) bool
	energyView  uint32
	energyNext  func()      // a scoped follow-up to this reply, sent only after unlocking
	lampPicker  *LampPicker // the only active device option request
	browse      *Browser
	browseView  uint32

	mu         sync.Mutex
	status     string
	request    string
	session    string
	seq        uint32
	lastPacket [sha256.Size]byte
	feed       readingFeed
	connected  func() bool
	lastStatus string
	active     *Layout
	pending    *Layout
	// shown is set by a message that changed what the layout in force shows, for drawn; lazy by one whose
	// change is kept on disk within saveEvery rather than at once.
	shown, lazy bool
	// stamp numbers the statuses as they are set, and gen the layouts as they are to be kept, so that
	// neither is handed on out of order by two calls at once.
	stamp, gen uint64

	// said is the newest status changed heard.
	sayMu sync.Mutex
	said  uint64

	// What is kept on disk: the newest layout written, when, and one waiting for its turn.
	keepMu  sync.Mutex
	wrote   uint64
	wroteAt time.Time
	waiting *Layout
	waitGen uint64
	timer   *time.Timer
}

// saveEvery is how often a change of titles alone is written: the add-on sends one for every edit in its
// editor, and the last of a burst is the one that counts. A variable so a test need not wait.
var saveEvery = 5 * time.Second

// NewReceiver is a receiver that says it takes caps, and saves each layout with save (nil saves nothing).
func NewReceiver(caps Capabilities, save func(*Layout) error) *Receiver {
	return &Receiver{caps: caps.clone(), save: save, newID: randomID, status: StatusReady}
}

func clonePlugins(in []Plugin) []Plugin {
	out := slices.Clone(in)
	for i := range out {
		out[i].Tiles = slices.Clone(out[i].Tiles)
	}
	return out
}

func (c Capabilities) clone() Capabilities {
	c.TileSizes = slices.Clone(c.TileSizes)
	c.Features = slices.Clone(c.Features)
	c.Plugins = clonePlugins(c.Plugins)
	return c
}

// takes changes what the screen says it takes, from the next answer on: for a grid known only once the
// device is.
func (r *Receiver) takes(caps Capabilities) {
	r.mu.Lock()
	changed := r.caps.columns != caps.columns || r.caps.rows != caps.rows || r.caps.places() != caps.places()
	r.caps = caps.clone()
	if changed {
		// A transaction begun against the old grid cannot cross a rotation.
		r.pending = nil
		if r.active != nil && !r.validCells(r.active) {
			r.setActive(nil)
		}
	}
	r.mu.Unlock()
}

// randomID is sixteen hex digits, the form every id of the protocol has.
func randomID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Restore puts back a layout kept from before. It is in force until the add-on sends another, and a begin
// for the same revision is answered as applied, so the add-on sends only states. The status stays Ready:
// there is no session yet, and Ready is what has the add-on start one.
func (r *Receiver) Restore(l *Layout) {
	if l == nil || len(l.Pages) == 0 || len(l.Pages) != l.Begin.Pages || len(l.Tiles) != l.Begin.Tiles ||
		l.Begin.Home < 0 || l.Begin.Home >= len(l.Pages) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.manager.seen = time.Time{}
	if len(l.Pages) > r.caps.MaxPages || len(l.Tiles) > r.caps.MaxTiles || !r.validPages(l.Pages) ||
		r.caps.columns > 0 && !r.validCells(l) {
		return
	}
	if copy := l.clone(); copy != nil {
		for i := range copy.Tiles {
			copy.Tiles[i].protect()
			copy.Tiles[i].takeMembers(0)
		}
		copy.protectBars()
		copy.refresh = copy.refresh || copy.ManagerActions != r.manager.enabled
		r.setActive(copy)
		r.feed = readingFeed{}
	}
}

// Invalidate contacts before replacing the active layout, including a
// fresh transaction with the same revision. Caller holds r.mu.
func (r *Receiver) setActive(l *Layout) {
	r.touchLayout.Store(new(byte))
	r.active = l
}

// with runs fn on the layout in force, nil while there is none, under the lock: fn must not keep it or
// change it.
func (r *Receiver) with(fn func(*Layout)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(r.active)
}

// Status is the status word as it stands.
func (r *Receiver) Status() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status
}

// Layout is a copy of the layout in force, nil while there is none.
func (r *Receiver) Layout() *Layout {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active.clone()
}

// Receive takes one message and answers it.
func (r *Receiver) Receive(raw string) Answer {
	r.mu.Lock()
	r.shown, r.lazy = false, false
	previous := r.active
	answer, saved := r.receive(raw)
	follow := r.energyNext
	r.energyNext = nil
	var next *LampPicker
	if q := r.lampPicker; q != nil && q.more {
		q.more = false
		next = q
	}
	r.stamp++
	status, stamp, shown, lazy := r.status, r.stamp, r.shown, r.lazy
	// Copied only when it is to be kept: states come all day.
	var applied *Layout
	var gen uint64
	if saved {
		r.gen++
		applied, gen = r.active.clone(), r.gen
	}
	relinked := saved && previous != nil && previous != r.active && previous.relink && !previous.refresh &&
		previous.Rev == r.active.Rev && previous.Begin.Inbox == r.active.Begin.Inbox && previous.ManagerActions == r.active.ManagerActions
	r.mu.Unlock()

	// Written outside the lock, so a frame being drawn does not wait for the disk.
	if saved && !relinked {
		r.keep(gen, applied, lazy)
	}
	r.say(stamp, status)
	if next != nil {
		next.ask()
	}
	if follow != nil {
		follow()
	}
	if saved && r.applied != nil {
		r.applied(applied)
	}
	if (saved || shown) && r.drawn != nil {
		r.drawn()
	}
	// A hello carries its session identifier inside the status itself.
	logStatus := answer.Status
	if strings.HasPrefix(logStatus, sessionPrefix) {
		logStatus = "Session"
	}
	slog.Debug("tessera: answered", "status", logStatus, "seq", answer.Seq, "rev", answer.Rev, "applied", answer.Applied)
	return answer
}

// say hands status to changed, unless a newer one has been handed on already.
func (r *Receiver) say(stamp uint64, status string) {
	if r.changed == nil {
		return
	}
	r.sayMu.Lock()
	defer r.sayMu.Unlock()
	if stamp <= r.said {
		return
	}
	r.said = stamp
	r.changed(status)
}

// keep writes l, numbered gen, unless a newer one is written already. A change of titles alone (lazy)
// waits until saveEvery has passed since the last write, and only the newest of those is written.
func (r *Receiver) keep(gen uint64, l *Layout, lazy bool) {
	if r.save == nil || l == nil {
		return
	}
	r.keepMu.Lock()
	defer r.keepMu.Unlock()
	if gen <= r.wrote || gen < r.waitGen {
		return
	}
	if wait := saveEvery - time.Since(r.wroteAt); lazy && wait > 0 {
		r.waiting, r.waitGen = l, gen
		if r.timer == nil {
			r.timer = time.AfterFunc(wait, r.Flush)
		}
		return
	}
	r.write(gen, l)
}

// write is keep's write, under keepMu.
func (r *Receiver) write(gen uint64, l *Layout) {
	r.waiting = nil
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	if err := r.save(l); err != nil {
		slog.Warn("tessera: saving the layout failed", "err", err)
		// A newer generation may replace this one. Otherwise retry at
		// the next flush, without a busy retry loop on a full device.
		r.waiting, r.waitGen = l, gen
		return
	}
	r.wrote, r.wroteAt = gen, time.Now()
}

// Flush writes a layout still waiting its turn: when the turn comes, and when the daemon stops.
func (r *Receiver) Flush() {
	r.keepMu.Lock()
	defer r.keepMu.Unlock()
	if r.waiting != nil {
		r.write(r.waitGen, r.waiting)
	}
}

// receive is Receive under the lock. saved says a layout came into force or changed and is to be kept.
func (r *Receiver) receive(raw string) (Answer, bool) {
	if len(raw) > MaxMessage {
		slog.Debug("tessera: received", "bytes", len(raw))
		return r.answer(errTooLarge), false
	}
	var env envelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil || env.Op == "" {
		slog.Debug("tessera: received", "bytes", len(raw))
		return r.answer(errUnreadable), false
	}
	// What a message holds is not logged: its states, names and attributes are the home's.
	slog.Debug("tessera: received", "op", env.Op, "bytes", len(raw))
	if env.V != Protocol {
		return r.answer(errProtocol), false
	}
	if env.Op == "hello" {
		return r.hello(env), false
	}

	// Do not acknowledge an old peer's retries or accept a begin that
	// would silently switch profiles in the middle of its session.
	// Only a fresh hello may associate a new keyed connection.
	changedPeer := r.manager.enabled && r.peerEpoch != peerEpoch()
	// A passive screen can reconnect between pings without the sender
	// noticing. Its old session cannot refresh readings from a lost
	// source. Never restart a pending layout or loop on an unbound feed.
	lostFeed := r.peerEpoch == 0 && env.Session == r.session && r.pending == nil &&
		readingUpdate(env.Op) && !r.feed.until.IsZero() && !r.sourcePresent()
	if r.session != "" && (changedPeer || lostFeed) {
		r.session, r.request, r.seq, r.pending = "", "", 0, nil
		return r.answer(StatusResend), false
	}

	// The sender retries an unacknowledged packet once, byte for byte. Re-acknowledge just
	// the most recent success, without applying it again or retaining household text.
	digest := sha256.Sum256([]byte(raw))
	if env.Seq != 0 && env.Session == r.session && env.Seq == r.seq && digest == r.lastPacket {
		return r.answer(r.lastStatus), false
	}
	if r.session == "" || env.Session != r.session || env.Seq <= r.seq {
		// Info, not debug: a layout that never arrives is these, a line per try (#387).
		slog.Info("tessera: out of session", "op", env.Op, "same_session", r.session != "" && env.Session == r.session, "seq", env.Seq, "have", r.seq)
		return r.answer(StatusResend), false
	}

	if !r.manager.seen.IsZero() && time.Since(r.manager.seen) > managerGrace {
		r.dropMembers()
	}
	// Detect a heartbeat gap before applying the packet that can end it.
	// Only a full report in this or a later packet can rearm climate
	// pairs or task removals.
	now := time.Now()
	if r.active != nil && !r.feed.until.IsZero() && !now.Before(r.feed.until) && (readingUpdate(env.Op) || env.Op == "begin") {
		for i := range r.active.Tiles {
			r.active.Tiles[i].forgetRange()
			r.active.Tiles[i].taskFrame = 0
		}
	}
	status, saved, activity := r.apply(env, []byte(raw))
	if status == StatusSynced || status == StatusLoading {
		r.seq = env.Seq
		r.lastPacket, r.lastStatus = digest, status
		if status == StatusSynced && r.pending == nil {
			r.noteReading(env.Op, now)
		}
		if status == StatusSynced && r.pending == nil && r.managerLink() != 0 {
			if env.Op == "begin" || env.Op == "commit" {
				// A ping alone cannot arm a restored layout.
				r.manager.generation++
				r.manager.seen = time.Now()
				r.shown = true
			} else if activity && !r.manager.seen.IsZero() {
				if time.Since(r.manager.seen) > managerGrace {
					r.manager.generation++
					r.shown = true
				}
				r.manager.seen = time.Now()
			}
		}
	}
	if status == StatusSynced && r.pending == nil && r.caps.places() && (env.Op == "commit" || env.Op == "begin") {
		r.linkConsole()
	}
	// A refused message is answered with the revision held, not the one it was about: the add-on compares
	// them, and only an answer with its own revision, session and sequence counts as taken.
	return r.answer(status), saved
}

// hello grants a new session. Whatever layout was half sent is dropped: the add-on starts it over.
func (r *Receiver) hello(env envelope) Answer {
	r.touchSession.Add(1)
	r.request, r.session, r.seq, r.pending = env.Request, r.newID(), 0, nil
	r.clearLampPicker()
	previous := r.peerEpoch
	r.peerEpoch = 0
	if r.manager.enabled {
		r.peerEpoch = peerEpoch()
	}
	if r.active != nil {
		if previous != 0 && previous != r.peerEpoch {
			// Even a peer at the same address can have different button
			// actions or task handles behind the same editor revision.
			r.active.relink = true
		}
		if r.peerEpoch != 0 && r.active.ManagerActions && r.active.hasBarTargets() {
			r.active.relink = true
		}
		for i := range r.active.Tiles {
			t := &r.active.Tiles[i]
			t.request = nil
			if domain(t.Entity) == "climate" {
				// The sender can retain unchanged targets across sessions.
				// A cache or a same-revision begin cannot confirm them.
				if _, paired := attrs(t.A)["target_temp_low"]; paired {
					r.active.relink = true
					r.shown = true
				}
				t.climate = nil
			}
			t.linked = false
			t.taskFrame = 0
			t.floor = nil
			if t.lampScope != 0 {
				r.active.relink = true
				t.lampScope, t.lampRows = 0, nil
			}
			t.clearPlayer()
			if t.instrument != nil {
				t.instrument = nil
				r.active.relink = true
			}
			if t.lamps != nil || t.covers != nil || r.groupLink(domain(t.Entity)) != 0 {
				t.lamps, t.covers = nil, nil
				r.active.relink = true
			}
			if r.peerEpoch != 0 && (domain(t.Entity) == "media_player" || t.energyRoot() != "" || t.hasEventDetail()) {
				r.active.relink = true
			}
			// After an answer timeout the sender keeps its acknowledged
			// values. Request a new transaction for tiles whose links
			// cannot survive a session boundary, even at the same revision.
			if d := domain(t.Entity); d == "text" || d == "input_text" || d == "todo" || d == "vacuum" || d == "light" && strings.HasSuffix(tileOptions(*t).Controls, "presets") {
				r.active.relink = true
			}
		}
	}
	if env.Empty {
		slog.Info("tessera: the add-on has no tiles for this screen yet")
	}
	slog.Info("tessera: session granted")
	return r.answer(sessionPrefix + r.session)
}

func (r *Receiver) validBar(raw json.RawMessage) bool {
	if raw == nil {
		return true // an initial page can omit the bar
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil || items == nil || r.caps.MaxBarItems > 0 && len(items) > r.caps.MaxBarItems {
		return false
	}
	for _, it := range items {
		if len(it) == 0 || it[0] != '{' {
			return false
		}
	}
	return true
}

func (r *Receiver) validPages(pages []Page) bool {
	seen := make(map[string]bool, len(pages))
	for _, p := range pages {
		id := strings.ToLower(p.ID)
		// A page without a bar in an older stored layout round trips as
		// null. Live packets use an array, checked separately in readPage.
		if id != "" && seen[id] || string(p.Items) != "null" && !r.validBar(p.Items) {
			return false
		}
		seen[id] = true
	}
	return true
}

func (r *Receiver) readPage(raw []byte, l *Layout, bar bool) (Page, string) {
	var wire struct {
		Page
		Index *int `json:"p"`
	}
	err := json.Unmarshal(raw, &wire)
	if err == badSections {
		return Page{}, errSections
	}
	if err != nil || wire.Index == nil || *wire.Index < 0 || *wire.Index >= len(l.Pages) ||
		bar && wire.Items == nil || !r.validBar(wire.Items) {
		return Page{}, errInvalid
	}
	if len(wire.Sections) > 0 && (bar || !wire.Sections.fits(r.layoutGrid(l)) || wire.Sections.hasPlaces() && !r.caps.places()) {
		return Page{}, errSections
	}
	wire.P = *wire.Index
	if wire.Items == nil {
		wire.Items = json.RawMessage("[]")
	}
	return wire.Page, ""
}

// An obsolete auxiliary answer is acknowledged to avoid interrupting the
// layout transfer. Only a reply accepted by its current request counts as
// activity for the manager lease. Neither kind refreshes the reading feed.
func (r *Receiver) apply(env envelope, raw []byte) (status string, saved, activity bool) {
	current := r.active != nil && r.active.Rev == env.Rev && r.pending == nil
	switch env.Op {
	case "energy":
		activity = current && r.energy != nil && r.managerLink() != 0 && r.energy(raw, r.managerGrant(time.Now()))
	case "options":
		activity = current && r.lampReply(raw)
	case "browse":
		activity = current && r.browseReply(raw)
	case "calendar_event":
		activity = current && r.calendar != nil && r.calendar(raw, r.managerGrant(time.Now()), r.managerLink())
	case "history":
		activity = current && r.history != nil && r.history(raw, r.managerGrant(time.Now()))
	default:
		status, saved = r.applyLayout(env, raw)
		// A successful begin or commit establishes its own grant. For
		// other operations, never treat an unknown op as a heartbeat.
		return status, saved, readingUpdate(env.Op)
	}
	r.shown = activity
	return r.status, false, activity
}

func (r *Receiver) applyLayout(env envelope, raw []byte) (string, bool) {
	switch env.Op {
	case "begin":
		return r.begin(env, raw)
	case "page":
		if r.pending == nil || r.pending.Rev != env.Rev {
			return r.refuse(errInvalid), false
		}
		p, reason := r.readPage(raw, r.pending, false)
		if reason != "" {
			return r.refuse(reason), false
		}
		r.pending.Pages[p.P], r.pending.gotPages[p.P] = p, true
		return r.set(StatusLoading), false
	case "tile":
		var msg struct {
			Tile
			Index *int    `json:"i"`
			Value *string `json:"state"`
		}
		if r.pending == nil || r.pending.Rev != env.Rev || json.Unmarshal(raw, &msg) != nil ||
			msg.Index == nil || *msg.Index < 0 || *msg.Index >= len(r.pending.Tiles) || msg.Entity == "" ||
			msg.Value == nil || !validTileData(msg.Tile) {
			return r.refuse(errInvalid), false
		}
		t := msg.Tile
		t.I, t.State = *msg.Index, *msg.Value
		t.linked = true
		t.floorState(t.State)
		t.reportRange(true)
		t.markEnergy(r)
		t.bindLightSettings(domain(t.Entity) == "light" && r.managerLink() != 0)
		t.playerFrame = t.mediaFrame()
		t.taskFrame = t.taskReport()
		t.takeOutputs(r.managerLink() != 0)
		t.untimedAt = untimedStart(t, nil)
		t.protect()
		t.takeMembers(r.groupLink(domain(t.Entity)))
		r.pending.Tiles[t.I], r.pending.gotTiles[t.I] = t, true
		return r.set(StatusLoading), false
	case "commit":
		if r.pending == nil || r.pending.Rev != env.Rev {
			return r.refuse(errInvalid), false
		}
		if !r.pending.complete() {
			r.pending = nil
			return r.refuse(errIncomplete), false
		}
		if !r.validPages(r.pending.Pages) || !r.validCells(r.pending) {
			r.pending = nil
			return r.refuse(errInvalid), false
		}
		r.setActive(r.pending)
		r.pending = nil
		r.active.protectBars()
		r.active.ManagerActions = r.managerLink() != 0
		r.active.gotPages, r.active.gotTiles = nil, nil
		slog.Info("tessera: layout in force", "rev", r.active.Rev, "pages", len(r.active.Pages), "tiles", len(r.active.Tiles))
		return r.set(StatusSynced), true
	}

	// The rest is about the layout in force, and only that one.
	if r.active == nil || r.active.Rev != env.Rev && env.Op != "appearance" {
		return r.set(StatusResend), false
	}
	switch env.Op {
	case "state":
		return r.state(raw, false), false
	case "value":
		return r.state(raw, true), false
	case "sums":
		return r.sectionSums(raw), false
	case "bar":
		p, reason := r.readPage(raw, r.active, true)
		if reason != "" {
			return r.refuse(reason), false
		}
		r.active.protectBar(&p)
		r.active.Pages[p.P].Items = p.Items
		r.shown = true
		return r.set(StatusSynced), false
	case "bar_value":
		return r.barValue(raw), false
	case "appearance":
		return r.appearance(env, raw)
	case "ping":
		return r.set(StatusSynced), false
	}

	// Something newer than this screen: taken and left alone, as unknown fields are. The add-on sends an
	// option only to a screen that named it, so this is a message nothing here asked for.
	slog.Debug("tessera: message not taken", "op", env.Op)
	return r.set(StatusSynced), false
}

// begin opens a layout, or finds it is the one already in force: then nothing more of it comes, only its
// states.
func (r *Receiver) begin(env envelope, raw []byte) (string, bool) {
	var b Begin
	if json.Unmarshal(raw, &b) != nil || len(env.Rev) == 0 ||
		b.Pages < 1 || b.Pages > r.caps.MaxPages || b.Tiles < 0 || b.Tiles > r.caps.MaxTiles ||
		b.Home < 0 || b.Home >= b.Pages {
		r.pending = nil
		return r.refuse(errInvalid), false
	}
	linked := r.managerLink() != 0
	if r.active != nil && !r.feed.until.IsZero() && !r.sourcePresent() {
		// A different manager may own the same revision string.
		r.active.relink = true
	}
	if a := r.active; a != nil && !a.refresh && !a.relink && a.Rev == env.Rev &&
		a.Begin.Pages == b.Pages && a.Begin.Tiles == b.Tiles &&
		a.ManagerActions == linked && (!linked || a.Begin.Inbox == b.Inbox) {
		r.pending = nil
		// An applied begin renews the manager generation even at the
		// same revision. A previous gesture cannot cross that boundary.
		r.clearLampPicker()
		for i := range a.Tiles {
			if a.Tiles[i].playerFrame != 0 {
				a.Tiles[i].playerFrame = a.Tiles[i].mediaFrame()
			}
			if a.Tiles[i].lampScope != 0 {
				a.Tiles[i].lampScope = lightFrames.Add(1)
			}
		}
		// The region may have changed with no change to the layout's revision: its ways of writing a
		// clock and a number, and the title and keepalive beside them. Where the pages and tiles are
		// is the revision's, and stays. A begin that counts them differently is a layout sent again.
		// A regional refresh needs a frame even with manager actions off.
		r.shown = a.Begin.Clock24h != b.Clock24h || a.Begin.Title != b.Title || a.Begin.numberFormat() != b.numberFormat()
		a.Begin.Inbox, a.Begin.Title, a.Begin.Keepalive, a.Begin.Clock24h = b.Inbox, b.Title, b.Keepalive, b.Clock24h
		a.Begin.Numbers, a.Begin.GroupMin, a.Begin.PercentSpace = b.Numbers, b.GroupMin, b.PercentSpace
		return r.set(StatusSynced), false
	}
	slog.Info("tessera: layout coming", "rev", env.Rev, "pages", b.Pages, "tiles", b.Tiles)
	r.pending = &Layout{
		Rev: env.Rev, Begin: b,
		Pages: make([]Page, b.Pages), Tiles: make([]Tile, b.Tiles),
		gotPages: make([]bool, b.Pages), gotTiles: make([]bool, b.Tiles),
	}
	return r.set(StatusLoading), false
}

// state is a tile's new state: what it shows, never where it sits.
func (r *Receiver) state(raw []byte, short bool) string {
	// Both 0 and "" are real values. Missing or null fields may not
	// silently clear tile zero. Only the transaction can change placement.
	var msg struct {
		Tile
		Index *int    `json:"i"`
		Value *string `json:"state"`
	}
	if json.Unmarshal(raw, &msg) != nil || msg.Index == nil || msg.Value == nil {
		return r.refuse(errInvalid)
	}
	t := msg.Tile
	t.I, t.State = *msg.Index, *msg.Value
	if t.I < 0 || t.I >= len(r.active.Tiles) || t.Slot != nil || t.In != nil || t.K != nil ||
		t.Bar != 0 || t.O != nil || len(t.A) != 0 && t.A[0] != '{' {
		return r.refuse(errInvalid)
	}
	old := &r.active.Tiles[t.I]
	if t.Entity != "" && t.Entity != old.Entity {
		return r.refuse(errInvalid)
	}
	if short {
		// A sensor's resolved icon can change with the reading. The sender
		// includes it only when changed, including "" to clear it.
		if !strings.HasPrefix(t.Entity, "sensor.") || t.A != nil || t.X != nil || t.Name != "" || t.History != nil {
			return r.refuse(errInvalid)
		}
	} else if t.Entity != "" && t.A != nil {
		// The stock sender includes attributes (even {}) in a full state. A missing
		// extra then means it went away, e.g. a timer ended or the forecast vanished.
		// Older partial messages, and "value", leave omitted fields alone.
		old.X, old.History, old.Icon = nil, nil, nil
		old.linked = true
	}
	old.untimedAt = untimedStart(t, old)
	if t.Name != "" {
		old.Name = t.Name
	}
	if q := old.request; q != nil && (q.pair != nil && !q.rangePending(time.Now()) || !q.unchanged(*old, t)) {
		old.request = nil
	}
	old.floorState(t.State)
	old.State = t.State
	if t.A != nil || domain(old.Entity) == "text" || domain(old.Entity) == "input_text" {
		old.A = t.A
	}
	old.reportRange(t.Entity != "" && t.A != nil)
	if t.X != nil {
		old.X = t.X
	}
	if t.Icon != nil {
		old.Icon = t.Icon
	}
	if t.History != nil {
		old.History = t.History
	}
	if !short {
		old.energyPeer = 0
		if t.Entity != "" && t.A != nil {
			old.markEnergy(r)
		}
	}
	if q := r.lampPicker; q != nil && q.ref.Index == t.I {
		r.clearLampPicker()
	}
	old.bindLightSettings(domain(t.Entity) == "light" && t.A != nil && r.managerLink() != 0)
	old.playerFrame = t.mediaFrame()
	old.taskFrame = t.taskReport()
	old.takeOutputs(r.managerLink() != 0)
	old.protect()
	if old.privateText() {
		r.active.protectBars()
	}
	link := uint64(0)
	if t.Entity != "" && t.A != nil {
		link = r.groupLink(domain(t.Entity))
	}
	old.takeMembers(link)
	if r.caps.places() {
		old.instrument = nil
		if !short && t.Entity != "" && t.A != nil {
			r.linkInstrument(old)
		}
	}
	r.shown = true
	return r.set(StatusSynced)
}

// barValue sets one value on several items, all of them or, when one is out of reach, none.
func (r *Receiver) barValue(raw []byte) string {
	var v barValue
	if json.Unmarshal(raw, &v) != nil || len(v.Targets) == 0 || len(v.Item) == 0 || v.Item[0] != '{' || v.W < 0 {
		return r.refuse(errInvalid)
	}
	step := v.W
	if step <= 0 {
		step = defaultBarStep
	}
	bars := make([][]json.RawMessage, len(r.active.Pages))
	for i, p := range r.active.Pages {
		if json.Unmarshal(p.Items, &bars[i]) != nil {
			return r.refuse(errInvalid)
		}
	}
	for _, t := range v.Targets {
		page, item := t/step, t%step
		if t < 0 || page >= len(bars) || item >= len(bars[page]) {
			return r.refuse(errInvalid)
		}
	}
	touched := map[int]bool{}
	for _, t := range v.Targets {
		bars[t/step][t%step] = v.Item
		touched[t/step] = true
	}
	for page := range touched {
		b, err := json.Marshal(bars[page])
		if err != nil {
			return r.refuse(errInvalid)
		}
		r.active.Pages[page].Items = b
		r.active.protectBar(&r.active.Pages[page])
	}
	r.shown = true
	return r.set(StatusSynced)
}

// appearance changes titles, names and backgrounds of the layout in force, all of them or none, and moves it
// to the message's revision.
func (r *Receiver) appearance(env envelope, raw []byte) (string, bool) {
	var a appearance
	if json.Unmarshal(raw, &a) != nil || a.Base != r.active.Rev || env.Rev == "" {
		return r.set(StatusResend), false
	}
	pages := make([]bool, len(r.active.Pages))
	for _, p := range a.Pages {
		if p.P == nil || p.Title == nil || *p.P < 0 || *p.P >= len(pages) || pages[*p.P] {
			return r.refuse(errInvalid), false
		}
		pages[*p.P] = true
	}
	tiles := make([]bool, len(r.active.Tiles))
	for _, t := range a.Tiles {
		if t.I == nil || t.Name == nil || *t.I < 0 || *t.I >= len(tiles) || tiles[*t.I] {
			return r.refuse(errInvalid), false
		}
		tiles[*t.I] = true
	}
	if a.Title != nil {
		r.active.Begin.Title = *a.Title
	}
	for _, p := range a.Pages {
		r.active.Pages[*p.P].Title = *p.Title
	}
	for _, t := range a.Tiles {
		r.active.Tiles[*t.I].Name = *t.Name
		if t.Background != nil {
			if r.active.Backgrounds == nil {
				r.active.Backgrounds = map[int]json.RawMessage{}
			}
			r.active.Backgrounds[*t.I] = t.Background
		}
	}
	r.active.Rev = env.Rev
	r.lazy = true
	return r.set(StatusSynced), true
}

// set is a status the add-on may go on from.
func (r *Receiver) set(status string) string {
	r.status = status
	return status
}

// refuse is a status that stops the add-on; the layout in force stays.
func (r *Receiver) refuse(status string) string {
	slog.Info("tessera: message refused", "status", status)
	r.status = status
	return status
}

// answer is the reply to any message: the status, the revision held (the one being sent, while it is), the
// session, and everything the screen can take.
func (r *Receiver) answer(status string) Answer {
	r.status = status
	if status != StatusSynced && !r.manager.seen.IsZero() {
		r.dropMembers()
		r.manager.seen = time.Time{}
		r.shown = true
	}
	rev := ""
	if r.active != nil {
		rev = r.active.Rev
	}
	if r.pending != nil {
		rev = r.pending.Rev
	}
	flag := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	features := slices.Clone(r.caps.Features)
	// Screen Manager 0.4.135 can learn about bar cards after its first send.
	// Its appearance-only comparison omits the extra tiles. A full transaction
	// on revision changes lets the second pass add or remove them safely.
	barCards := r.managerLink() != 0
	if barCards {
		features = append(features, "button", "tile_press", "media_library", "calendar_detail", "bar_cards")
		if slices.Contains(features, "media_rows") {
			features = append(features, "speaker_groups")
		}
	}
	if r.groupLink("cover") != 0 {
		features = append(features, "group_covers")
	}
	if features == nil {
		features = []string{}
	}
	return Answer{
		Status:   status,
		Rev:      rev,
		Protocol: Protocol,
		Request:  r.request,
		Session:  r.session,
		Seq:      r.seq,
		Applied:  r.pending == nil && r.active != nil,

		BarValues:         flag(r.caps.BarValues),
		AppearanceUpdates: flag(r.caps.AppearanceUpdates && !barCards),
		GroupLamps:        flag(r.groupLink("light") != 0),
		TileKeys:          flag(r.caps.TileKeys),
		TileRepeats:       flag(r.caps.TileRepeats),
		FreePages:         flag(r.caps.FreePages),

		MaxTiles:    r.caps.MaxTiles,
		MaxPages:    r.caps.MaxPages,
		MaxBarItems: r.caps.MaxBarItems,
		Features:    features,
		TileSizes:   slices.Clone(r.caps.TileSizes),
		PluginAPI:   r.caps.PluginAPI,
		Plugins:     clonePlugins(r.caps.Plugins),
	}
}
