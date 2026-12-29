package tessera

import (
	"encoding/json"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hook"
	"github.com/HuskerMinion/techo5/echod/internal/lib/mdi"
)

// The screen's side of drawing: the layout in force as a View, and what a tap or a slide on a tile asks
// of Home Assistant. A tap calls the entity's action as the device's own (component.CallService), which
// Home Assistant runs only with "Allow the device to perform Home Assistant actions" on, as the add-on's
// own screens do; the add-on sees the entity change and sends the tile's new state. Until it does, the
// tile shows what was asked, so a light that fades in does not look as if the tap missed.

// Changed fires when there is something new to draw: a layout came into force, or a tile's state, a top
// bar or a title changed. Listeners must not block.
var Changed hook.Hook[struct{}]

// pendingFor is how long a tile shows what a finger asked when Home Assistant says nothing back.
const pendingFor = 10 * time.Second

// confirmFor is how long a second tap has to confirm the first: the settings' Restart and Forget give
// as long.
const confirmFor = 4 * time.Second

// Ignore same-target bounce without delaying ordinary controls or
// extending the pending confirmation beyond the first tap's deadline.
const confirmMin = 600 * time.Millisecond

// pending is what a tap or a slide asked of a tile: the state shown, or the level, until the tile's own
// state or attributes change from what they were when it was asked, or pendingFor passes. A confirm is a
// first tap waiting for the second, for confirmFor.
type pending struct {
	request                         *actionRequest
	at                              time.Time
	was, wasA                       string
	rev, entity, options, operation string
	grant                           uint64
	state                           string
	activity                        string
	level                           *float64
	temperatures                    *rangeChange
	confirm                         bool
	tilt                            bool
	preset                          *Preset
	rooms                           []string
	roomSource                      string
}

// life is how long p stands.
func (p pending) life() time.Duration {
	if len(p.rooms) > 0 {
		return time.Minute
	}
	if p.confirm {
		return confirmFor
	}
	if p.request != nil {
		return pendingFor
	}
	// Unwatched presets and remote activities keep their short preview.
	return 5 * time.Second
}

// holds is whether p still stands in for what the tile says.
func (p pending) holds(t Tile, rev string, now time.Time) bool {
	if p.request != nil {
		return p.feedback(t, rev, now).provisional()
	}
	if len(p.rooms) > 0 && (!t.linked || string(t.X) != p.roomSource) {
		return false
	}
	return (p.grant == 0 || p.grant == t.grant) && rev == p.rev && t.Entity == p.entity && string(t.O) == p.options && !now.Before(p.at) && now.Sub(p.at) < p.life() && t.State == p.was && string(t.A) == p.wasA
}

// over is t as the screen shows it while p stands: in the state asked for, at the level asked for. A
// confirm asks for nothing yet.
func (p pending) over(t Tile) Tile {
	if p.confirm || len(p.rooms) > 0 {
		return t
	}
	t.State = p.state
	if p.activity != "" {
		t.A = withActivity(t.A, p.activity)
	} else if p.preset != nil {
		t.A = withPreset(t.A, *p.preset)
	} else if p.temperatures != nil {
		t.A = withTemperatures(t.A, p.temperatures.targets)
	} else if p.tilt && p.level != nil {
		t.A = withTilt(t.A, *p.level)
	} else if p.level != nil && domain(t.Entity) != "cover" {
		t.A = withLevel(t.A, t.Entity, *p.level)
	}
	return t
}

// Screen is a receiver's layout as something to draw and touch.
type Screen struct {
	ask     func(component.Call) // direct single-recipient action transport, nil on standalone previews
	preview bool
	recv    *Receiver
	grid    grid

	mu                          sync.Mutex
	confirmPeer, confirmSession uint64
	held                        map[int]pending
	tasks                       map[int]*taskFeedback
	panel                       *panelRef
	highTargets                 map[int]rangeSelection
	eventView                   uint32
}

// current is the screen, while the Tessera screen switch is on.
var current atomic.Pointer[Screen]

// newScreen is the screen for recv's layouts on a grid of g.
func newScreen(recv *Receiver, g grid) *Screen {
	s := &Screen{recv: recv, grid: g, held: map[int]pending{}}
	recv.mu.Lock()
	recv.history = s.receiveHistory
	recv.calendar = s.receiveEvent
	recv.energy = s.receiveEnergy
	recv.mu.Unlock()
	return s
}

// Current is the layout to draw, and false when the Tessera screen is off. On, with no layout yet, it
// is a View with no pages.
func Current() (View, bool) {
	return CurrentPage(-1)
}

// CurrentPage prepares one page for drawing, with navigation for every page.
// An invalid index, open panel or outstanding task feedback needs a full view.
func CurrentPage(page int) (View, bool) {
	s := current.Load()
	if s == nil {
		return View{}, false
	}
	v := s.view(time.Now(), page)
	v.Navigation = config.Get().Tessera.Navigation
	return v, true
}

// Pages returns navigation metadata from the committed revision only.
// A page query never needs to copy tile values, button actions or images.
func Pages() (v View, on bool) {
	s := current.Load()
	if s == nil {
		return View{}, false
	}
	v.Navigation = config.Get().Tessera.Navigation
	s.recv.with(func(l *Layout) {
		if l == nil {
			return
		}
		v.Rev, v.Home = l.Rev, l.Begin.Home
		v.Pages = l.navigation()
	})
	return v, true
}

// Preview puts l in force on a grid of columns by rows, as the screen would hold it with the switch on:
// for a preview, and for tests of what draws it and what its sheets read. Nil puts the screen away.
func Preview(l *Layout, columns, rows int) {
	if l == nil {
		current.Store(nil)
		return
	}
	r := NewReceiver(Capabilities{MaxTiles: len(l.Tiles), MaxPages: len(l.Pages)}, nil)
	r.Restore(l)
	s := newScreen(r, grid{columns: columns, rows: rows})
	s.preview = true
	current.Store(s)
}

// Tap is a tap on tile i of the layout in force, the one that showed entity where the finger was. A
// tile that shows another by now, as after a layout came between the finger landing and lifting, is
// left alone. It says true for a tile whose tap opens its card, which is the screen's to draw.
func Tap(i int, entity string) bool {
	return TapShown(i, entity, "", "")
}

// TapShown is a tile body press on a particular frame. The automatic
// operation for a lock or timer can change without a layout change.
// Check the operation on the very same tile snapshot used for dispatch.
func TapShown(i int, entity, rev, service string) bool {
	if s := current.Load(); s != nil {
		return s.tap(i, entity, rev, service, time.Now())
	}
	return false
}

// SetLevel is a finger that slid tile i's level, of entity, to v.
func SetLevel(i int, entity string, v float64) {
	if s := current.Load(); s != nil {
		s.SetLevel(i, entity, v, time.Now())
	}
}

// View is the layout in force, placed on the grid, with what fingers asked shown.
func (s *Screen) View(now time.Time) View {
	return s.view(now, -1)
}

// Keep the two lock scopes separate. A panel editor can itself take the
// receiver lock before the screen lock. Neither tile placement nor a wait
// for panel feedback should tie up both.
func (s *Screen) view(now time.Time, page int) View {
	s.mu.Lock()
	s.checkConfirmationScopeLocked()
	peer, session := s.confirmPeer, s.confirmSession
	if s.panel != nil || len(s.tasks) > 0 {
		page = -1
	}
	var held map[int]pending
	if len(s.held) > 0 {
		held = maps.Clone(s.held)
	}
	s.mu.Unlock()

	var v View
	var feed readingFeed
	s.recv.with(func(l *Layout) {
		// A hello may have arrived between the two locks. Never carry
		// a confirmation over, or give an old range a new touch session.
		if active := s.recv.touchSession.Load(); active != session || peer != peerChanges.Load() {
			session = active
			maps.DeleteFunc(held, func(_ int, p pending) bool { return p.confirm })
		}
		v = livePage(l, s.grid, now, held, s.recv.managerGrant(now), page)
		v.FeedStale = !s.preview && s.recv.feedStale(now)
		s.bindRanges(&v, session, now)
		feed = s.recv.feed
	})
	if v.FeedStale {
		// Only change this view. Positions and the explicit header
		// setting must survive for the next bar_value update.
		for i := range v.Pages {
			v.Pages[i].Bar = slices.DeleteFunc(v.Pages[i].Bar, func(item BarItem) bool {
				return item.Kind == "text" || item.Kind == "ago"
			})
			for _, t := range v.Pages[i].Tiles {
				if t.Robot != nil {
					t.Robot.floor = nil
				}
				if t.Media != nil {
					t.Media.UntimedSince = time.Time{}
				}
				if t.Face != nil && t.Face.Agenda != nil {
					t.Face.Agenda.Offline = true
				}
			}
		}
	}

	// A panel can open between reading the pending actions and placing
	// the tiles. Never let an incomplete view retire its hidden source.
	s.mu.Lock()
	if page >= 0 && (s.panel != nil || len(s.tasks) > 0) {
		s.mu.Unlock()
		return s.View(now)
	}
	defer s.mu.Unlock()
	s.showRanges(&v)
	s.panelViewLocked(&v, now, feed)
	return v
}

// tile is tile i of the layout in force, false unless it shows entity: as Home Assistant last said
// (raw), and as the screen shows it, with what a finger asked while that stands. What a finger does
// goes by the second, so a second quick step of a thermostat steps on from the first.
func (s *Screen) tile(i int, entity string, now time.Time) (raw, shown Tile, rev string, ok bool) {
	s.recv.with(func(l *Layout) {
		if l != nil && i >= 0 && i < len(l.Tiles) && l.Tiles[i].Entity == entity {
			raw, rev, ok = l.Tiles[i], l.Rev, true
			raw.grant = s.recv.managerGrant(now)
			raw.numbers = l.Begin.numberFormat()
		}
	})
	if !ok {
		return raw, raw, rev, false
	}
	s.mu.Lock()
	p, held := s.held[i]
	s.mu.Unlock()
	if held && p.holds(raw, rev, now) {
		return raw, p.over(raw), rev, true
	}
	return raw, raw, rev, true
}

// Tap calls the action a tap on tile i is for, and shows its outcome until Home Assistant says. A tile
// whose tap opens its card calls nothing and says true. A locked lock is unlocked only by a second tap
// soon after the first. Access covers ask again on the explicit open key.
func (s *Screen) Tap(i int, entity string, now time.Time) bool {
	return s.tap(i, entity, "", "", now)
}

func (s *Screen) tap(i int, entity, shownRev, service string, now time.Time) bool {
	raw, t, rev, ok := s.tile(i, entity, now)
	if !ok || shownRev != "" && shownRev != rev {
		return false
	}
	press := plan(t, tileOptions(t))
	c := press.call
	if shownRev != "" && c.Service != service {
		return false
	}
	if c.Service == "" {
		return press.detail
	}
	if guarded(t, c.Service) && !s.sure(i, raw, rev, c.Service, now) {
		return false
	}
	if c.Data == nil {
		c.Data = map[string]string{}
	}
	c.Data["entity_id"] = t.Entity
	if next, ok := tapOutcome(t.Entity, t.State); ok && press.automatic {
		s.request(i, raw, rev, c, pending{state: next}, now)
	} else {
		component.CallService.Emit(c)
		s.drop(i) // a cover stopped: where it stopped is Home Assistant's to say
	}
	return false
}

// guarded is whether service, on t as it is shown, waits for a second tap: unlocking a lock, and
// opening a garage door, a gate or a door.
func guarded(t Tile, service string) bool {
	switch service {
	case "lock.unlock":
		return true
	case "cover.open_cover", "cover.toggle", "cover.set_cover_position", "cover.open_cover_tilt", "cover.close_cover_tilt", "cover.set_cover_tilt_position":
		return accessCover(attrs(t.A))
	}
	return false
}

func accessCover(a map[string]any) bool {
	switch str(a, "device_class") {
	case "garage", "garage_door", "gate", "door":
		return true
	case "awning", "blind", "curtain", "damper", "shade", "shutter", "window":
		return false
	}
	// A generic HA cover may legitimately omit its class. A legacy
	// layout with neither a known class nor a feature mask, however,
	// can describe a garage just as easily as a blind. Do not infer
	// safety or permission to slide from its title, icon or position.
	_, declared := presetInt(a, "supported_features", 0, 1<<31-1)
	return !declared
}

// sure is whether a first tap on tile i, as it was at raw, asked to be sure less than confirmFor ago.
// When none did, this one is the first, and asks.
func (s *Screen) sure(i int, raw Tile, rev, operation string, now time.Time) bool {
	s.mu.Lock()
	s.checkConfirmationScopeLocked()
	p, armed := s.held[i]
	confirmed := armed && p.confirm && p.operation == operation && p.holds(raw, rev, now)
	if confirmed && now.Sub(p.at) < confirmMin {
		s.mu.Unlock()
		return false
	}
	// A confirmation can be consumed once, on the same operation and tile.
	s.clearConfirmationsLocked()
	if !confirmed {
		s.held[i] = pending{confirm: true, operation: operation}.on(raw, rev, now)
	}
	s.mu.Unlock()
	Changed.Emit(struct{}{})
	if !confirmed {
		time.AfterFunc(confirmFor, func() { Changed.Emit(struct{}{}) })
	}
	return confirmed
}

// CancelConfirmations disarms two-step actions when another surface takes
// focus. The caller is drawing or waking that surface. Retain pending levels,
// other ordinary feedback and the user's place in any open panel.
func CancelConfirmations() {
	if s := current.Load(); s != nil {
		s.mu.Lock()
		s.clearConfirmationsLocked()
		s.mu.Unlock()
	}
}

// A reconnect or a new hello can leave the same layout and entity in
// place. Direct actions have no manager grant. Check both boundaries on
// display and on touch, even if no frame ran between the two taps.
func (s *Screen) checkConfirmationScopeLocked() {
	peer, session := peerChanges.Load(), s.recv.touchSession.Load()
	if peer != s.confirmPeer || session != s.confirmSession {
		s.clearConfirmationsLocked()
		s.confirmPeer, s.confirmSession = peer, session
	}
}

func (s *Screen) clearConfirmationsLocked() {
	for i, p := range s.held {
		if p.confirm {
			delete(s.held, i)
		}
	}
}

// CancelPending clears confirmations and local optimistic changes on navigation.
// The caller is changing the page and already requests a redraw.
func CancelPending() {
	if s := current.Load(); s != nil {
		s.mu.Lock()
		for _, p := range s.held {
			if p.temperatures != nil {
				p.temperatures.cancelled.Store(true)
			}
		}
		clear(s.held)
		clear(s.tasks)
		s.panel = nil
		s.mu.Unlock()
	}
}

// SetLevel calls the action that sets tile i's level to v, and shows it until Home Assistant says.
func (s *Screen) SetLevel(i int, entity string, v float64, now time.Time) {
	s.adjust(i, entity, "", v, now)
}

// setLevel is SetLevel on tile i as Home Assistant last said (raw) and as it is shown (t).
func (s *Screen) setLevel(i int, raw, t Tile, rev string, v float64, now time.Time) {
	call, state, ok := levelCall(t.Entity, t.State, v)
	if !ok {
		return
	}
	slog.Info("tessera slide", "entity", t.Entity, "service", call.Service, "to", v)
	if domain(t.Entity) == "cover" {
		// A destination is not evidence that a motor has reached its
		// end stop. Until HA reports, show only the intended direction.
		state = raw.State
		if position, known := coverPercent(attrs(raw.A), "current_position"); known {
			if v > position {
				state = "opening"
			} else if v < position {
				state = "closing"
			}
		}
	}
	s.request(i, raw, rev, call, pending{state: state, level: &v}, now)
}

// drop lets go of what a finger asked of tile i.
func (s *Screen) drop(i int) {
	s.mu.Lock()
	p, had := s.held[i]
	if p.temperatures != nil {
		p.temperatures.cancelled.Store(true)
	}
	delete(s.held, i)
	s.mu.Unlock()
	if had {
		Changed.Emit(struct{}{})
	}
}

// hold keeps p for tile i, as it was at t.
func (p pending) on(t Tile, rev string, now time.Time) pending {
	p.at, p.was, p.wasA = now, t.State, string(t.A)
	p.rev, p.entity, p.options = rev, t.Entity, string(t.O)
	if strings.HasPrefix(p.operation, "press:") {
		p.grant = t.grant
	}
	return p
}

func (s *Screen) hold(i int, t Tile, rev string, p pending, now time.Time) {
	p = p.on(t, rev, now)
	s.mu.Lock()
	s.held[i] = p
	s.mu.Unlock()
	Changed.Emit(struct{}{})
	// Drawn again once it has run out, when nothing else has said so meanwhile.
	time.AfterFunc(p.life(), func() { Changed.Emit(struct{}{}) })
}

// tapService is for a default action on the tile body. Players,
// remotes and covers have separate keys inside the card or on the tile.
func tapService(entity, state string) (string, bool) {
	if state == "unavailable" {
		return "", false
	}
	d := domain(entity)
	switch d {
	case "light", "switch", "input_boolean", "fan", "automation", "humidifier", "siren":
		return d + ".toggle", true
	case "lock":
		switch state {
		case "unlocked", "open", "jammed":
			return "lock.lock", true
		case "locked":
			return "lock.unlock", true
		}
	case "scene", "script":
		return d + ".turn_on", true
	case "button", "input_button":
		return d + ".press", true
	case "timer":
		if state == "active" {
			return "timer.pause", true
		}
		if state == "idle" || state == "paused" {
			return "timer.start", true
		}

	}
	return "", false
}

// tapOutcome is the state a tap leaves, shown until Home Assistant says: false where there is none to
// show, a scene or a button's.
func tapOutcome(entity, state string) (string, bool) {
	switch domain(entity) {
	case "light", "switch", "input_boolean", "fan", "automation", "humidifier", "siren":
		if state == "on" {
			return "off", true
		}
		return "on", true
	case "lock":
		if state == "locked" {
			return "unlocking", true
		}
		return "locking", true
	case "timer":
		if state == "active" {
			return "paused", true
		}
		return "active", true

	}
	return "", false
}

// levelCall is the action that sets an entity's level to v, and the state that leaves it in. The level
// goes as a template so that Home Assistant takes it as a number: every field of a device's call arrives
// as text.
func levelCall(entity, state string, v float64) (component.Call, string, bool) {
	n := strconv.FormatFloat(v, 'f', -1, 64)
	call := func(service, field, next string) (component.Call, string, bool) {
		return component.Call{
			Service:   service,
			Data:      map[string]string{"entity_id": entity},
			Templates: map[string]string{field: "{{ " + n + " }}"},
		}, next, true
	}
	switch domain(entity) {
	case "light":
		if v <= 0 {
			return component.Call{Service: "light.turn_off", Data: map[string]string{"entity_id": entity}}, "off", true
		}
		return call("light.turn_on", "brightness_pct", "on")
	case "cover":
		return call("cover.set_cover_position", "position", state)
	case "humidifier":
		return call("humidifier.set_humidity", "humidity", state)
	case "water_heater":
		return call("water_heater.set_temperature", "temperature", state)
	case "climate":
		return call("climate.set_temperature", "temperature", state)
	case "fan":
		if v <= 0 {
			return component.Call{Service: "fan.turn_off", Data: map[string]string{"entity_id": entity}}, "off", true
		}
		return call("fan.set_percentage", "percentage", "on")
	case "media_player":
		c, _, ok := call("media_player.volume_set", "volume_level", state)
		c.Templates["volume_level"] = "{{ " + strconv.FormatFloat(v/100, 'f', -1, 64) + " }}"
		return c, state, ok
	case "input_number", "number":
		c, _, ok := call(domain(entity)+".set_value", "value", n)
		return c, n, ok
	}
	return component.Call{}, "", false
}

// Entity is what the layout in force last heard of an entity on one of its tiles, for a sheet: its
// state, and its attributes with what a sheet reads from them put in where the add-on sends it
// elsewhere or not at all - its name, a player's artist, the color mode a light is in. False when no
// tile shows it.
func Entity(id string) (string, map[string]any, bool) {
	s := current.Load()
	if s == nil {
		return "", nil, false
	}
	var (
		t  Tile
		ok bool
	)
	s.recv.with(func(l *Layout) {
		if l == nil {
			return
		}
		for _, x := range l.Tiles {
			if x.Entity == id {
				t, ok = x, true
				return
			}
		}
	})
	if !ok {
		return "", nil, false
	}
	return entityState(t)
}

// SheetEntity reads one specific interactive tile. The same alarm may have
// different keypad settings on two pages. The same robot can have different
// rooms. A stale sheet must not inherit another tile's choices.
func SheetEntity(i int, id, revision string) (string, map[string]any, bool) {
	s := current.Load()
	if s == nil {
		return "", nil, false
	}
	t, shown, rev, ok := s.tile(i, id, time.Now())
	if !ok || rev != revision || !plan(shown, tileOptions(shown)).active() {
		return "", nil, false
	}
	state, a, ok := entityState(t)
	if ok && domain(id) == "vacuum" {
		// Only derived display values reach the sheet. Use the same battery
		// bounds and current linked choices as the tile and options panel.
		battery, charging, options := "", false, false
		if state != "" && state != "unknown" && state != "unavailable" {
			x := attrs(t.X)
			if n := vacuumBattery(a, x); n >= 0 {
				battery = t.numbers.Percent(n)
			}
			_, charging = presetInt(x, "chg", 1, 1)
			if shown.grant != 0 && shown.linked {
				p := describe(shown, tileOptions(shown), screenLang())
				options = len(panelRows(p)) > 0
			}
		}
		a["techo5_vacuum_battery"] = battery
		a["techo5_vacuum_charging"] = charging
		a["techo5_vacuum_options"] = options
	}
	return state, a, ok
}

func entityState(t Tile) (string, map[string]any, bool) {
	id := t.Entity
	a := attrs(t.A)
	if _, has := a["friendly_name"]; !has && t.Name != "" {
		a["friendly_name"] = t.Name
	}
	if artist := str(attrs(t.X), "artist"); artist != "" && str(a, "media_artist") == "" {
		a["media_artist"] = artist
	}
	if domain(id) == "alarm_control_panel" {
		// AlarmOf accepts integer masks. A negative or fractional wire
		// number must not create arm modes through integer conversion.
		if _, ok := presetInt(a, "supported_features", 0, 63); !ok {
			delete(a, "supported_features")
		}
		// Only the manager's own options and saved-code marker can
		// change the keypad. Never take these derived keys from attrs.
		delete(a, "techo5_code_saved")
		delete(a, "techo5_send_after")
		// What the add-on sends a panel's tile beyond Home Assistant's attributes: the option that sends
		// the code on its own, extras saying the code is saved on Home Assistant's side, and the latest
		// refusal ([id, "code" or "open", what is open]).
		n := 0 // "off", or "4" to "8", as text or as a number
		o := attrs(t.O)
		if v, ok := o["send_after"].(string); ok && len(v) == 1 {
			n, _ = strconv.Atoi(v)
		} else if v, ok := presetInt(o, "send_after", 4, 8); ok {
			n = v
		}
		if n >= 4 && n <= 8 {
			a["techo5_send_after"] = float64(n)
		}
		x := attrs(t.X)
		if n, ok := num(x, "dc"); ok && n == 1 {
			a["techo5_code_saved"] = true
		}
		if af, ok := x["af"].([]any); ok {
			a["techo5_failed"] = af
		}
		// The entry delay: when it ends (epoch seconds) and how long it is.
		if n, ok := num(x, "ae"); ok && n > 0 {
			a["techo5_ae"] = n
		}
		if n, ok := num(x, "ad"); ok && n > 0 {
			a["techo5_ad"] = n
		}
		// A screen that stays quiet when the alarm goes off; its tile still opens the card.
		if str(attrs(t.O), "alarm_wake") == "off" {
			a["techo5_wake_off"] = true
		}
	}
	if domain(id) == "vacuum" {
		// Only the validated manager block supplies these fields.
		delete(a, "techo5_rooms")
		delete(a, "techo5_floors")
		delete(a, "techo5_unmapped")
		vacuumExtras(attrs(t.X), a)
	}
	if domain(id) == "light" && str(a, "color_mode") == "" {
		// The add-on sends a light's white only while it is on one, and its hue whatever it is on.
		if _, white := num(a, "color_temp_kelvin"); white {
			a["color_mode"] = "color_temp"
		} else if _, hue := a["hs_color"].([]any); hue {
			a["color_mode"] = "hs"
		}
	}
	return t.State, a, true
}

// Entities are the entities of the layout in force that are of a domain, every tile of them, with or
// without a cell on a page (a tile the add-on sends only so that its card can open).
func Entities(domain string) []string {
	s := current.Load()
	if s == nil {
		return nil
	}
	var out []string
	s.recv.with(func(l *Layout) {
		if l == nil {
			return
		}
		for _, x := range l.Tiles {
			if strings.HasPrefix(x.Entity, domain+".") && !slices.Contains(out, x.Entity) {
				out = append(out, x.Entity)
			}
		}
	})
	return out
}

// Call runs a Home Assistant action for a sheet, as a tap does: on entity, with data. Every field of a
// device's call arrives as text, so what is not text - a number, a list, a yes or no - goes as a
// template, which Home Assistant renders to the thing itself.
func Call(entity, service string, data map[string]any) {
	call(entity, service, data, false)
}

// CallSecret is Call for data that carries a code: the call is logged by entity and service alone, and
// the data stays out of every log.
func CallSecret(entity, service string, data map[string]any) {
	call(entity, service, data, true)
}

// CallSecretReply is CallSecret that asks Home Assistant whether the action ran, going only to one at
// least minVersion (one older runs an action and never says so): reply gets nil when it
// did, an error when it failed, and component.ErrNoAnswer when Home Assistant never answered, which is
// what it does when the device is not allowed to perform actions. Nothing but that is passed back: no
// data reaches a log.
func CallSecretReply(entity, service string, data map[string]any, minVersion string, reply func(error)) {
	callWith(entity, service, data, true, minVersion, func(_ json.RawMessage, err error) { reply(err) })
}

func call(entity, service string, data map[string]any, secret bool) {
	callWith(entity, service, data, secret, "", nil)
}

func callWith(entity, service string, data map[string]any, secret bool, minVersion string, reply func(json.RawMessage, error)) {
	c := serviceCall(entity, service, data)
	c.Secret, c.Reply, c.MinVersion = secret, reply, minVersion
	slog.Info("tessera sheet", "entity", entity, "service", service)
	component.CallService.Emit(c)
}

func serviceCall(entity, service string, data map[string]any) component.Call {
	c := component.Call{Service: service, Data: map[string]string{}, Templates: map[string]string{}}
	for k, v := range data {
		if text, ok := v.(string); ok {
			c.Data[k] = text
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			slog.Warn("tessera: a field of a call could not be written", "service", service, "field", k, "err", err)
			continue
		}
		c.Templates[k] = "{{ " + string(b) + " }}"
	}
	_, named := c.Data["entity_id"]
	if _, listed := c.Templates["entity_id"]; !named && !listed && entity != "" {
		c.Data["entity_id"] = entity
	}
	return c
}

// Control is a tap on one of tile i's controls, of entity: a thermostat's step down or up ("down", "up")
// or one of its modes ("mode:heat"), a cover's "open", "stop" or "close". A player's keys are the
// screen's to send (Call), since which player they go to takes a look at Home Assistant.
func Control(i int, entity, what string) {
	if s := current.Load(); s != nil {
		s.Control(i, entity, what, time.Now())
	}
}

// Control is Control on this screen. A garage door, a gate or a door is opened only by a second tap, on
// the key or the tile, as a tap on the tile opens it.
func (s *Screen) Control(i int, entity, what string, now time.Time) {
	raw, t, rev, ok := s.tile(i, entity, now)
	if !ok {
		return
	}
	p := describe(t, tileOptions(t), screenLang())
	if p.Passive {
		return
	}
	if s.panelControls(&p, i, rev) && p.historySwitch != nil && what == p.historySwitch.ID {
		if raw.State == t.State {
			key := p.historySwitch
			c := component.Call{Service: key.service, Data: map[string]string{"entity_id": t.Entity}}
			s.request(i, raw, rev, c, pending{state: key.next, grant: p.linkGrant}, now)
		}
		return
	}
	call := func(service string, data map[string]string, next string) {
		c := component.Call{Service: service, Data: map[string]string{"entity_id": t.Entity}}
		for k, v := range data {
			c.Data[k] = v
		}
		slog.Info("tessera control", "entity", t.Entity, "service", service)
		if next != "" {
			s.request(i, raw, rev, c, pending{state: next}, now)
		} else {
			component.CallService.Emit(c)
			s.drop(i)
		}
	}
	if s.otherControl(i, raw, t, rev, p, what, now, call) {
		return
	}
	switch d := domain(t.Entity); {
	case d == "climate" && slices.Contains(p.Controls, "mode") && strings.HasPrefix(what, "mode:") && slices.Contains(p.Modes, strings.TrimPrefix(what, "mode:")):
		mode := strings.TrimPrefix(what, "mode:")
		call("climate.set_hvac_mode", map[string]string{"hvac_mode": mode}, mode)
	case d == "cover" && slices.Contains(p.Controls, "buttons") && what == "open" && feature(attrs(t.A), coverOpen, true):
		if guarded(t, "cover.open_cover") && !s.sure(i, raw, rev, "cover.open_cover", now) {
			return
		}
		call("cover.open_cover", nil, "opening")
	case d == "cover" && slices.Contains(p.Controls, "buttons") && what == "close" && feature(attrs(t.A), coverClose, true):
		call("cover.close_cover", nil, "closing")
	case d == "cover" && slices.Contains(p.Controls, "buttons") && what == "stop" && feature(attrs(t.A), coverStop, true):
		call("cover.stop_cover", nil, "")
	}
}

// snap is v on a level's steps, within its range.
func snap(v float64, l Level) float64 {
	v = min(max(v, l.Min), l.Max)
	if l.Step > 0 {
		v = l.Min + math.Round((v-l.Min)/l.Step)*l.Step
	}
	return min(max(math.Round(v*1e6)/1e6, l.Min), l.Max)
}

// vacuumExtras puts what the add-on sends a vacuum's tile beyond its attributes into a, for its sheet:
// the suction speeds it offers with their words (fan: o the speeds, l their words), and, to a screen
// that says vacuum_card, the rooms linked to the robot's segments (vc: rooms [area id, name, icon, floor],
// floors, unmapped). A room's icon comes as its place in the icon font, written as a number, and goes on
// as an mdi name.
func vacuumExtras(x, a map[string]any) {
	if fan, ok := x["fan"].(map[string]any); ok {
		if o, ok := fan["o"].([]any); ok && len(o) > 0 {
			a["techo5_fan_speeds"] = o
			if l, ok := fan["l"].([]any); ok {
				a["techo5_fan_words"] = l
			}
		}
	}
	vc, ok := x["vc"].(map[string]any)
	if !ok {
		return
	}
	var rooms []any
	list, _ := vc["rooms"].([]any)
	for _, raw := range list {
		row, ok := raw.([]any)
		if !ok || len(row) < 2 {
			continue
		}
		id, _ := row[0].(string)
		name, _ := row[1].(string)
		if !vacuumArea.MatchString(id) {
			continue
		}
		if name == "" {
			name = id
		}
		icon := ""
		if len(row) > 2 {
			if s, ok := row[2].(string); ok {
				if n, err := strconv.ParseInt(s, 10, 32); err == nil && n > 0 {
					icon, _ = mdi.Name(rune(n))
				} else if n, err := strconv.ParseUint(s, 16, 32); err == nil && n >= 0xf0000 && n <= 0x10ffff {
					icon, _ = mdi.Name(rune(n))
				}
			}
		}
		floor := 0.0
		if len(row) > 3 {
			if f, ok := row[3].(float64); ok && f >= 0 {
				floor = f
			}
		}
		rooms = append(rooms, []any{id, name, icon, floor})
	}
	if len(rooms) > 0 {
		a["techo5_rooms"] = rooms
	}
	if floors, ok := vc["floors"].([]any); ok && len(floors) > 1 {
		a["techo5_floors"] = floors
	}
	if n, ok := num(vc, "unmapped"); ok && n == 1 {
		a["techo5_unmapped"] = true
	}
}
