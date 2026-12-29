//go:build !dot && !spot

package display

import (
	"image"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/notify"
	"github.com/HuskerMinion/techo5/echod/internal/feature/remind"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
)

// A press highlight can disappear or be refused altogether. Keep the
// physical contact separately, from Landed until Down(false). The last
// successfully presented frame owns the hit, even during the next draw.
type tessOwner struct {
	visible, panel bool
	receiver       tessera.Contact
	rev            string
	page, dock     int
	sheet          tessSheet
	epoch, context uint64
}

// A sheet keeps its opening identity across ordinary redraws.
type tessSheet struct {
	lamp                 *dashboard.LightColor
	player               *sheetOrigin
	library              uint64
	media, vacuum, alarm string
	climate, fan         bool
}

func (d *Display) tessSheetLocked() (s tessSheet) {
	switch {
	case d.dashLibrary != nil:
		s.library = d.dashLibrary.opening
	case d.dashMedia != nil:
		s.media, s.player = d.dashMedia.entity, d.dashMedia.opened
	case d.dashColor != nil:
		s.lamp = d.dashColor
	case d.dashClimate != nil:
		s.climate = true
	case d.dashFan != nil:
		s.fan = true
	case d.dashAlarm != nil:
		s.alarm = d.dashAlarm.entity
	case d.dashVacuum != nil:
		s.vacuum = d.dashVacuum.entity
	}
	return s
}

// The middle card is interactive in its own right. Track its identity
// separately so a new card cannot inherit a dismissal or button press.
type tessCard struct {
	popup            *hass.Event
	notice, reminder string
}

type tessTargets struct {
	card     tessCard
	strip    bool
	obsolete bool
	tessOwner
	tiles                                  []dashTile
	colors                                 []colorZone
	parts                                  []mediaZone
	sheetBounds, timers, covered, captions image.Rectangle
	services                               []string
	alarm                                  alarmInput
	slop                                   int
}

type tessContact struct {
	tessOwner
	down, owned, covered, canceled bool
	at                             image.Point
	queued                         uint64
	target                         tessHit
}

type tessHit struct {
	tile      *dashTile
	key       mediaZone
	color     colorZone
	alarm     alarmInput
	service   string
	in, timer bool
}

func (m *tessTargets) hit(at image.Point) tessHit {
	var h tessHit
	switch {
	case at.In(m.timers):
		h.timer = true
	case m.sheet == (tessSheet{}):
		h.tile = tileIn(m.tiles, at.X, at.Y)
	case len(m.colors) != 0:
		h.color, h.in = colorHit(m.colors, m.sheetBounds, at.X, at.Y)
	default:
		h.key, _, h.in = mediaHit(m.parts, m.sheetBounds, at.X, at.Y, m.slop)
		h.alarm = m.alarm
		if h.key.kind == alarmPartAction && h.key.index >= 0 && h.key.index < len(m.services) {
			h.service = m.services[h.key.index]
		}
	}
	return h
}

func (h tessHit) same(other tessHit) bool {
	if h.tile != nil || other.tile != nil {
		return h.tile.sameTessZone(other.tile)
	}
	return h == other
}

func (m *tessTargets) readZones(r *renderer) {
	r.zmu.Lock()
	m.captions = r.captionsAt
	m.slop = r.s(sheetSlop)
	switch {
	case m.sheet.library != 0:
		m.parts, m.sheetBounds = r.libZones, r.libCard
	case m.sheet.media != "":
		m.parts, m.sheetBounds = r.mediaZones, r.mediaCard
	case m.sheet.lamp != nil:
		m.colors, m.sheetBounds = r.colorZones, r.colorCard
	case m.sheet.climate:
		m.parts, m.sheetBounds = r.climateZones, r.climateCard
	case m.sheet.fan:
		m.parts, m.sheetBounds = r.fanZones, r.fanCard
	case m.sheet.alarm != "":
		m.parts, m.sheetBounds = r.alarmZones, r.alarmCard
		m.services, m.alarm = r.alarmServices, r.alarmDrawn
	case m.sheet.vacuum != "":
		m.parts, m.sheetBounds = r.vacuumZones, r.vacuumCard
	default:
		m.tiles = r.dashTiles
	}
	r.zmu.Unlock()
}

// The renderer publishes fresh, immutable lists. Retain the lists for
// this page only. They contain no pictures. Hold d.mu.
func (d *Display) tessPresentedLocked(s *scene) {
	if !d.on || !s.showDash || s.dashMode != config.DashboardTessera || !d.r.drewTessera ||
		s.showDrawer || s.appsPop || s.volSlider.open || s.updateActive || s.pin.open || s.setupAsking {
		d.tessInterruptedLocked()
		d.tessShown = tessTargets{}
		return
	}
	m := tessTargets{tessOwner: tessOwner{visible: true, rev: s.tessera.Rev, page: s.tessPage, panel: s.tessera.Panel != nil,
		epoch: s.tessEpoch, receiver: s.tessInput, context: s.contextSeq, dock: s.tessDock}}
	r := d.r
	switch {
	case s.dashLibrary != nil:
		m.sheet.library = s.dashLibrary.sheet.opening
	case s.dashMedia != nil:
		m.sheet.media, m.sheet.player = s.dashMedia.sheet.entity, s.dashMedia.sheet.opened
	case s.dashColor != nil:
		m.sheet.lamp = s.dashColor
	case s.dashClimate != nil:
		m.sheet.climate = true
	case s.dashFan != nil:
		m.sheet.fan = true
	case s.dashAlarm != nil:
		m.sheet.alarm = s.dashAlarm.now.Entity
	case s.dashVacuum != nil:
		m.sheet.vacuum = s.dashVacuum.now.Entity
	}
	m.readZones(r)
	r.weatherMu.Lock()
	m.timers, m.covered = r.timersAt, r.popupAt
	r.weatherMu.Unlock()
	if s.showReminder && !criticalOnTop(s.showNotification, s.notification) {
		m.covered, m.card.reminder = r.reminderBox(), s.reminder.ID
	} else if s.showNotification {
		m.covered, m.card.notice = r.notifyBoxFor(s.notification), s.notification.ID
	} else if s.popup != nil {
		m.card.popup = s.popup
	}
	m.strip = s.announceRecording || s.showAnnouncement
	if f := &d.tessFinger; f.covered && (d.tessShown.card != m.card || !f.at.In(m.covered)) {
		f.canceled = true
	}
	d.tessShown = m
	if f := &d.tessFinger; f.owned && !f.canceled {
		// A pull previews the Dock and a library drag scrolls its own
		// list. Neither is a change of the control that owns the drag.
		pulling := d.dashEdge == edgeTessNav && d.dashDrag.down
		scrolling := d.dashLibrary != nil && d.dashLibrary.drag.scrolling
		if pulling {
			m.dock = d.tessDock.group
		}
		if f.tessOwner != m.tessOwner ||
			m.blocks(f.at, r) || d.cardAt(f.at) ||
			!pulling && !scrolling && !f.target.same(m.hit(f.at)) {
			f.canceled = true
		}
	}
}

func (m *tessTargets) blocks(at image.Point, r *renderer) bool {
	return at.In(m.covered) || at.In(m.captions) || m.strip && onAnnounceStrip(at.X, at.Y, r.w, r.h)
}

// Navigation and interruptions can precede the next frame, and a page
// can even come back before the finger lifts.
func (d *Display) tessInterruptedLocked() {
	d.tessShown = tessTargets{obsolete: d.tessShown.visible || d.tessShown.obsolete}
	if d.tessFinger.owned || d.tessFinger.covered {
		d.tessFinger.canceled = true
	}
}

func (d *Display) tessLanded(at image.Point, refused bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	m := &d.tessShown
	f := &d.tessFinger
	*f = tessContact{down: true, at: at}
	if !d.on {
		return
	}
	if m.obsolete {
		f.owned, f.canceled = true, true
		return
	}
	if !m.visible || m.blocks(at, d.r) {
		f.covered = at.In(m.covered)
		return
	}
	f.owned, f.tessOwner = true, m.tessOwner
	f.target = m.hit(at)
	if w := d.contexts.winner(); w != nil {
		f.queued = w.seq
	}
	f.canceled = refused || f.receiver != tessera.CaptureContact()
}

// Before routing to an overlay, check both the last presentation and
// live ownership. The next card might already be waiting for its draw.
func (d *Display) tessGestureOKLocked() bool {
	f := &d.tessFinger
	if !f.covered {
		return !f.owned || d.tessContactOKLocked()
	}
	if f.canceled {
		return false
	}
	o := d.tessShown.card
	switch {
	case o.popup != nil:
		return d.popup == o.popup
	case o.notice != "":
		n, up := notify.Get().Card()
		return up && n.ID == o.notice
	case o.reminder != "":
		r, up := remind.Get().Showing()
		return up && r.ID == o.reminder
	}
	return false
}

// Called with d.mu held, before taking over any temporary view. Synthetic
// gestures with no physical landing and the other renderers keep their
// existing routes. A finger from the clock or a card cannot enter Tessera.
func (d *Display) tessContactOKLocked() bool {
	f := &d.tessFinger
	if !f.down {
		return true
	}
	dash := dashboard.Get()
	if !f.owned {
		return !f.covered && dash.ActiveMode() != config.DashboardTessera
	}
	if f.canceled {
		return false
	}
	same := d.on && d.dashShowing && !d.drawer && !d.sheet && !d.appsPop && !d.updateShown(time.Now()) &&
		dash.ActiveMode() == config.DashboardTessera && f.epoch == dash.ViewEpoch() &&
		f.rev == d.tessRev && f.dock == d.tessDock.group && f.sheet == d.tessSheetLocked() &&
		(d.popup == nil || !f.at.In(d.r.popupBox())) &&
		f.receiver == tessera.CaptureContact() && !d.cardAt(f.at) && !d.r.captionsTapped(f.at) &&
		f.target.timer == d.r.timersTapped(f.at)
	// Native sheets dispatch through the renderer. A newer draw may
	// have published different keys before its presentation succeeds.
	if same && f.sheet != (tessSheet{}) && (d.dashLibrary == nil || !d.dashLibrary.drag.scrolling) {
		live := tessTargets{tessOwner: f.tessOwner}
		live.readZones(d.r)
		same = f.target.same(live.hit(f.at))
	}
	c := &d.contexts
	// A higher-priority request may be queued before its first draw.
	// A touch already under way cannot dismiss it or take it over.
	if w := c.winner(); w != nil && w.seq != f.queued {
		same = false
	}
	if f.context == 0 {
		same = same && c.active == 0 && f.page == d.tessPage
	} else {
		e := c.find(f.context)
		same = same && c.active == f.context && c.visible == f.context && e != nil && e.index == f.page &&
			(e.until.IsZero() || time.Now().Before(e.until))
	}
	f.canceled = !same
	return same
}

// Use the immutable original zone for taps, moved holds and long presses.
// A fresh lookup is for direct, synthetic gestures only.
func (d *Display) tessTarget(x, y int) (tile *dashTile, sheet, ok bool) {
	d.mu.Lock()
	if f := &d.tessFinger; f.owned {
		tile, sheet, ok = f.target.tile, f.sheet != (tessSheet{}), !f.canceled
		d.mu.Unlock()
		return tile, sheet, ok
	}
	d.mu.Unlock()
	return d.tileAt(x, y), d.colorOpen(), true
}

func (d *Display) tessLifted() {
	d.mu.Lock()
	var stop func()
	if d.tessFinger.owned {
		stop = d.dashDrag.releaseKey
		d.dashDrag, d.dashAdjust, d.dashEdge = drawnDrag{}, dashAdjusting{}, edgeNone
		d.tessLamp.moving = 0
		if d.tessFinger.canceled {
			d.dropPressLocked()
			d.wake()
		}
	}
	d.tessFinger = tessContact{}
	d.mu.Unlock()
	if stop != nil {
		stop()
	}
}
