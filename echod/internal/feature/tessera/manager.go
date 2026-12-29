package tessera

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hapeers"
)

// A screen_message call has no peer handle. Require a single keyed
// address and revoke the link on a connection change, even a reconnect
// from the same address. The API still owns HA's action permission.
var peerChanges atomic.Uint64

// AlarmPeerGeneration changes when a keyed Home Assistant connection joins
// or leaves, including a reconnect at the same address. Keypad input uses
// this for continuity only. Direct alarm calls need no manager permission.
func AlarmPeerGeneration() uint64 { return peerChanges.Load() }

func init() {
	hapeers.Default.Changed.Listen(func(struct{}) {
		peerChanges.Add(1)
		if len(hapeers.Default.List(0)) == 0 {
			feedDisconnects.Add(1)
		}
		// Ask for a fresh frame even if the old peer never sends another
		// packet. Display listeners can read the receiver and must not
		// block the API connection's own goroutine.
		if current.Load() != nil {
			go Changed.Emit(struct{}{})
		}
	})
}

func peerEpoch() uint64 {
	n := peerChanges.Load()
	if len(hapeers.Default.List(0)) != 1 || peerChanges.Load() != n {
		return 0
	}
	return n + 1
}

// managerLink checks the keyed connection captured at hello. The receiver
// lock must be held. A current link alone does not authorize an action:
// also check managerGrant against the layout that produced the input.
func (r *Receiver) managerLink() uint64 {
	if r.manager.enabled && r.peerEpoch != 0 && r.peerEpoch == peerEpoch() {
		return r.peerEpoch
	}
	return 0
}

// The manager normally pings every two minutes. A held layout is useful to
// read after losing the link, but neither a cached button nor a stale key
// should be sent to the manager's current, possibly different, layout.
const managerGrace = 3 * time.Minute

// All three fields are protected by Receiver.mu.
type managerState struct {
	enabled    bool
	generation uint64
	seen       time.Time
}

func (r *Receiver) managerEnabled(on bool) {
	r.mu.Lock()
	if r.manager.enabled == on {
		r.mu.Unlock()
		return
	}
	r.manager.enabled = on
	r.touchSession.Add(1)
	r.peerEpoch = 0
	r.manager.seen = time.Time{}
	r.session, r.request, r.seq, r.pending = "", "", 0, nil
	if r.active != nil {
		r.active.refresh = true
		r.dropMembers()
	}
	r.status = StatusReady
	r.stamp++
	stamp := r.stamp
	r.mu.Unlock()
	r.say(stamp, StatusReady)
}

// managerGrant must be called with Receiver.mu held. A successful layout
// transaction is required in this session. Hello/applied or a ping alone is
// insufficient when a layout was restored from disk.
func (r *Receiver) managerGrant(now time.Time) uint64 {
	m, a := r.manager, r.active
	if r.managerLink() == 0 || m.seen.IsZero() || now.Sub(m.seen) > managerGrace ||
		r.session == "" || r.status != StatusSynced || r.pending != nil || a == nil || !a.ManagerActions || a.refresh ||
		!strings.HasPrefix(a.Begin.Inbox, "text.") || !validTileEntity(a.Begin.Inbox) {
		return 0
	}
	return m.generation
}

// Recheck the grant after constructing a callback and before handing it
// to the API. Never emit under the receiver lock, and never enqueue a
// missed event to send on a later connection.
func (s *Screen) emitManager(grant uint64, event component.Event) bool {
	return s.emitManagerIf(grant, event, nil)
}

// An optional final guard checks the originating report under Receiver.mu.
func (s *Screen) emitManagerIf(grant uint64, event component.Event, valid func(*Layout) bool) bool {
	if grant == 0 || current.Load() != s {
		return false
	}
	var live bool
	r := s.recv
	r.with(func(l *Layout) {
		d := event.Data
		live = l != nil && d["session"] == r.session && d["rev"] == l.Rev &&
			d["inbox"] == l.Begin.Inbox && grant == r.managerGrant(time.Now()) && (valid == nil || valid(l))
	})
	if live {
		component.Fire.Emit(event)
	}
	return live
}

type press struct {
	event bool
	local string
	page  int
}

func (o options) isPress(t Tile) bool {
	return len(o.ButtonTap) != 0 || len(o.ButtonHold) != 0 || t.Entity == "screen.button" || (domain(t.Entity) == "media_player" && o.Display == "favorite")
}

// Tessera button.wire emits e, a local action or a one-based page,
// optionally combining an event with that destination. Reject unknown or
// incompatible parts as a whole, including a key for another slot.
func (o options) press(t Tile, hold bool) (press, bool) {
	var p press
	if t.Slot == nil || *t.Slot < 0 || t.In != nil || t.Bar != 0 || o.ButtonKey != strconv.Itoa(*t.Slot) || t.cannotAct() || o.Tap == "none" {
		return p, false
	}
	raw := o.ButtonTap
	if hold {
		raw = o.ButtonHold
	}
	var words string
	if json.Unmarshal(raw, &words) != nil || words == "" {
		return p, false
	}
	if words == "e" || strings.HasPrefix(words, "e+") {
		p.event = true
		if domain(t.Entity) == "lock" && o.Guard == lockOnly {
			return press{}, false
		}
		if words == "e" {
			return p, true
		}
		words = words[2:]
	}
	switch words {
	case "home", "back":
		p.local = "@" + words
	case "settings", "standby":
		p.local = words
	case "card", "toggle", "none":
		if words == "toggle" && t.following {
			return press{}, false
		}
		d := domain(t.Entity)
		if p.event || d == "screen" || !validTileEntity(t.Entity) || words == "toggle" && !canToggle(d) {
			return press{}, false
		}
		p.local = words
	default:
		n, err := strconv.Atoi(strings.TrimPrefix(words, "p"))
		if err != nil || n < 1 || words != "p"+strconv.Itoa(n) {
			return press{}, false
		}
		p.page = n
	}
	return p, true
}

func (o options) validPress(t Tile, hold bool) bool {
	p, ok := o.press(t, hold)
	return ok && p.local != "none"
}

// Press returns the optional local destination and whether this press belongs
// to the manager. Missed events are deliberately never queued or replayed.
func Press(i int, entity, rev string, grant uint64, hold bool) (string, bool) {
	if s := current.Load(); s != nil && grant != 0 {
		return s.press(i, entity, rev, grant, hold, time.Now())
	}
	return "", grant != 0
}

func (s *Screen) press(i int, entity, rev string, grant uint64, hold bool, now time.Time) (string, bool) {
	raw, t, active, ok := s.tile(i, entity, now)
	if !ok || active != rev || grant == 0 || t.grant != grant || t.cannotAct() {
		return "", true
	}
	o := tileOptions(t)
	if !o.isPress(t) || o.Tap == "none" {
		return "", true
	}
	favorite := domain(entity) == "media_player" && o.Display == "favorite" && (o.Tap == "" || o.Tap == "auto") && len(o.ButtonTap) == 0
	if hold && len(o.ButtonHold) == 0 {
		return "", favorite || entity == "screen.button"
	}
	if !hold && len(o.ButtonTap) == 0 && !favorite {
		return "", entity == "screen.button"
	}
	p, valid := o.press(t, hold)
	if favorite && !hold {
		if t.Slot == nil || *t.Slot < 0 || t.In != nil || t.Bar != 0 {
			return "", true
		}
		p = press{event: true}
	} else if !valid || p.local == "none" {
		return "", true
	}

	// Recheck against the committed layout immediately before arming or
	// emitting. A button identifies its slot; a favorite uses the tile index.
	context := func() map[string]string {
		var data map[string]string
		s.recv.with(func(l *Layout) {
			if s.recv.managerGrant(now) != grant || l == nil || l.Rev != rev || p.page > len(l.Pages) || i < 0 || i >= len(l.Tiles) {
				return
			}
			current := l.Tiles[i]
			if current.I != i || current.Entity != entity || current.Slot == nil || *current.Slot != *t.Slot ||
				string(current.O) != string(raw.O) || current.State != raw.State || string(current.A) != string(raw.A) {
				return
			}
			// A duplicate slot would give an opaque manager key two meanings.
			for j, other := range l.Tiles {
				if j != i && other.Slot != nil && *other.Slot == *current.Slot {
					return
				}
			}
			data = map[string]string{"inbox": l.Begin.Inbox, "session": s.recv.session, "rev": l.Rev}
		})
		return data
	}
	action := "tap"
	if hold {
		action = "hold"
	}
	sensitive := domain(entity) == "lock" || domain(entity) == "alarm_control_panel" || domain(entity) == "cover" && accessCover(attrs(t.A))
	if !hold && o.Ask || sensitive && (p.event || p.local == "toggle") {
		if context() == nil {
			return "", true
		}
		if !s.sure(i, raw, rev, "press:"+strconv.FormatUint(grant, 10)+":"+action, now) {
			return "", true
		}
	}
	s.drop(i)
	data := context()
	if data == nil {
		return "", true
	}
	if p.event {
		name := "esphome.screen_button"
		if favorite && !hold {
			name = "esphome.screen_play"
			data["entity"], data["tile"], data["source"] = entity, strconv.Itoa(i), ""
		} else {
			data["key"], data["press"] = o.ButtonKey, action
		}
		if !s.emitManager(grant, component.Event{Name: name, Data: data}) {
			return "", true
		}
	}
	if p.local == "toggle" {
		Call(entity, domain(entity)+".toggle", nil)
		return "", true
	}
	if p.page != 0 {
		return strconv.Itoa(p.page), true
	}
	return p.local, true
}

// ButtonStyle mirrors only the visual fields in button.wire. The manager
// keeps the action and any associated target or parameters on the HA side.
type ButtonStyle struct {
	Color    *uint32 `json:"kc"`
	Bold     bool    `json:"bold"`
	Align    string  `json:"al"`
	Size     string  `json:"ts"`
	IconSize string  `json:"is"`
	HasIcon  bool    `json:"-"`
}

func buttonStyle(raw json.RawMessage, icon bool) *ButtonStyle {
	var b ButtonStyle
	if json.Unmarshal(raw, &b) != nil {
		b = ButtonStyle{}
	}
	b.HasIcon = icon
	return &b
}
