package tessera

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

// A device on the live power card. The manager maps its power sensor
// to an Energy statistic. The display never performs this lookup in HA.
type PowerLoad struct {
	Entity string          `json:"e"`
	Name   string          `json:"n"`
	Watts  *float64        `json:"w"`
	Glyph  json.RawMessage `json:"i"`
}

func (d PowerLoad) Icon() string {
	if name, ok := iconName(d.Glyph); ok {
		return name
	}
	return "flash"
}

func (t Tile) energyRoot() string {
	switch t.Entity {
	case "screen.energy", "screen.energy_today":
		return "usage"
	case "screen.solar_today":
		return "solar"
	}
	if domain(t.Entity) == "sensor" && len(t.X) > 0 {
		var extra struct{ EH int }
		if json.Unmarshal(t.X, &extra) == nil && extra.EH == 1 {
			return "device"
		}
	}
	return ""
}

func (t *Tile) markEnergy(r *Receiver) {
	if t.energyRoot() != "" && slices.Contains(r.caps.Features, "energy_history") {
		t.energyPeer = r.managerLink()
	}
}

func (t Tile) liveEnergy(o options) string {
	if t.energyPeer == 0 || t.grant == 0 || !t.linked || t.Slot == nil || *t.Slot < 0 || t.In != nil || t.Bar != 0 ||
		t.State == "unavailable" || o.isPress(t) || o.Display == "watch" || len(o.Act) > 0 ||
		o.Tap != "" && o.Tap != "auto" && o.Tap != "detail" || !validTileEntity(t.Entity) || t.energyPeer != peerEpoch() {
		return ""
	}
	return t.energyRoot()
}

// EnergyLink is zero for passive cards and tiles with custom actions.
func (p Placed) EnergyLink() uint64 {
	if p.Entity == "screen.energy" && p.energy == "usage" {
		return p.linkGrant
	}
	return 0
}

type energyQuery struct {
	what, span, id  string
	back, page, per int
}

func (q *energyQuery) source(t Tile, key string) bool {
	if key == "" {
		if q.what == "device" {
			q.id = t.Entity
		}
		return true
	}
	if t.Entity != "screen.energy" {
		return false
	}
	var flow Power
	if json.Unmarshal(t.X, &flow) != nil || len(flow.Watts) != 6 {
		return false
	}
	switch key {
	case "solar":
		q.what = key
		return flow.Sources&1 != 0
	case "storage":
		q.what = key
		return flow.Sources&4 != 0
	case "devices":
		q.what = key
		return len(flow.Equipment) > 0
	}
	id, device := strings.CutPrefix(key, "device:")
	if device && domain(id) == "sensor" && validTileEntity(id) {
		for _, row := range flow.Equipment {
			if row.Entity == id && row.Name != "" {
				q.what, q.id = "device", id
				return true
			}
		}
	}
	return false
}

// EnergyView is the public snapshot of an open card. A numeric view
// selects exactly one result set, including rows with identical names.
type EnergyView struct {
	Scope                    uint32
	What, Span               string
	Back, Tabs               int
	House, Loading, TimedOut bool
	Report, Equipment        *EnergyReport
}

func (e EnergyView) Key(action string) string {
	return "panel-energy:" + strconv.FormatUint(uint64(e.Scope), 10) + ":" + action
}

func (e EnergyView) Earlier() bool {
	switch e.Span {
	case "day":
		return e.Back < 730
	case "week":
		return e.Back < 104
	case "month":
		return e.Back < 24
	case "year":
		return e.Back < 10
	}
	return false
}

func (e EnergyView) Tab(name string) bool {
	if !e.House {
		return false
	}
	switch name {
	case "usage":
		return true
	case "solar":
		return e.Tabs&1 != 0
	case "storage":
		return e.Tabs&2 != 0
	case "devices":
		return e.Tabs&4 != 0
	}
	return false
}

type energyAnswer struct {
	query  energyQuery
	report *EnergyReport
	at     time.Time
}

type energyPanel struct {
	EnergyView
	root          string
	query         energyQuery
	parents       []energyQuery
	recent        []energyAnswer
	asked         time.Time
	retried       bool
	wide, direct  bool
	equipmentView uint32
	timer         *time.Timer
}

const (
	energyFresh = 2 * time.Minute
	energyWait  = 10 * time.Second
)

// Only select an ID from the current, validated response. A stale row
// cannot open another device even if it occupies the same pixel.
func (p *energyPanel) navigate(key string, now time.Time) bool {
	q := p.query
	switch key {
	case "usage", "solar", "devices", "storage":
		if !p.Tab(key) {
			return false
		}
		q.what, q.id, q.page = key, "", 0
		p.parents = nil
	case "day", "week", "month", "year":
		q.span, q.back, q.page = key, 0, 0
	case "earlier":
		if !p.Earlier() {
			return false
		}
		q.back++
		q.page = 0
	case "later":
		if q.back <= 0 {
			return false
		}
		q.back--
		q.page = 0
	case "prev", "next":
		if p.Report == nil || q.what != "devices" {
			return false
		}
		if key == "prev" {
			q.page--
		} else {
			q.page++
		}
		if q.page < 0 || q.page >= p.Report.Pages {
			return false
		}
	case "back":
		if len(p.parents) == 0 {
			return false
		}
		parent := p.parents[len(p.parents)-1]
		p.parents = p.parents[:len(p.parents)-1]
		parent.span, parent.back = q.span, q.back
		q = parent
	case "retry":
		if !p.TimedOut {
			return false
		}
	default:
		var list *EnergyReport
		prefix, raw, ok := strings.Cut(key, ":")
		switch {
		case prefix == "row" && q.what == "devices":
			list = p.Report
		case prefix == "equipment":
			list = p.equipment(now)
		}
		n, err := strconv.Atoi(raw)
		if !ok || err != nil || list == nil || n < 0 || n >= len(list.Rows) || len(p.parents) >= 8 {
			return false
		}
		row := list.Rows[n]
		for _, parent := range p.parents {
			if parent.id == row.id {
				return false
			}
		}
		p.parents = append(p.parents, q)
		q.what, q.id, q.page = "devices", row.id, 0
		if row.Inside == 0 {
			q.what = "device"
		}
	}
	p.query = q
	return true
}

// OpenEnergy accepts a source on a live power tile, or "" for the
// manager's default card for this tile.
func OpenEnergy(i int, entity, rev string, grant uint64, source string) bool {
	s := current.Load()
	return s != nil && grant != 0 && s.stepEnergy(i, entity, rev, grant, 0, source)
}

func (s *Screen) navigateEnergy(i int, entity, rev, key string) {
	id, action, ok := strings.Cut(strings.TrimPrefix(key, "panel-energy:"), ":")
	view, err := strconv.ParseUint(id, 10, 32)
	if ok && err == nil && view > 0 && action != "tick" && action != "equipment" {
		s.stepEnergy(i, entity, rev, 0, uint32(view), action)
	}
}

func (s *Screen) armEnergy(p *panelRef, delay time.Duration) {
	if p.energy.timer != nil {
		p.energy.timer.Stop()
	}
	i, entity, rev, view := p.index, p.entity, p.rev, p.energy.Scope
	p.energy.timer = time.AfterFunc(delay, func() {
		if current.Load() == s {
			s.stepEnergy(i, entity, rev, 0, view, "tick")
		}
	})
}

// Timeout and refresh go through the same authorization checks as a
// finger. A closed card, new peer or replaced layout stops both.
func (s *Screen) stepEnergy(i int, entity, rev string, grant uint64, view uint32, key string) bool {
	var event component.Event
	var eventGrant uint64
	changed := false
	r := s.recv
	r.with(func(l *Layout) {
		s.mu.Lock()
		defer s.mu.Unlock()
		now := time.Now()
		if current.Load() != s || l == nil || l.Rev != rev || i < 0 || i >= len(l.Tiles) {
			return
		}
		t := l.Tiles[i]
		t.grant = r.managerGrant(now)
		link := r.managerLink()
		root := t.liveEnergy(tileOptions(t))
		if link == 0 || t.energyPeer != link || root == "" || t.I != i || t.Entity != entity {
			return
		}
		p := s.panel
		if view == 0 {
			if grant != t.grant || p != nil {
				return
			}
			q := energyQuery{what: root, span: "day", per: 4}
			if s.grid.height > 0 && s.grid.height < 320 {
				q.per = 2
			}
			if !q.source(t, key) {
				return
			}
			p = &panelRef{index: i, entity: entity, rev: rev, grant: grant, energy: &energyPanel{root: root, query: q}}
			p.energy.House = root != "device"
			p.energy.wide = !s.preview && EnergyOverviewFits(s.grid.width, s.grid.height)
			s.clearConfirmationsLocked()
			s.panel = p
		} else if p == nil || p.index != i || p.entity != entity || p.rev != rev || p.grant != t.grant || p.energy == nil || p.energy.Scope != view || p.energy.root != root {
			return
		}
		a := p.energy
		eventGrant = p.grant
		if key == "equipment" {
			// Only receiveEnergy can schedule this second question. Recheck the
			// original view, link and tile above in case the panel has changed.
			if !a.canShowEquipment() || !a.direct || a.equipmentView != 0 || r.feedStale(now) || a.equipment(now) != nil {
				return
			}
			r.nextEnergyView()
			a.equipmentView, a.asked = r.energyView, now
			event = a.equipmentQuery().event(l.Begin.Inbox, r.session, rev, a.equipmentView)
			return
		}
		if strings.HasPrefix(key, "equipment:") && r.feedStale(now) {
			return
		}
		if view != 0 && key == "back" && len(a.parents) == 0 {
			if a.timer != nil {
				a.timer.Stop()
			}
			s.panel = nil
			changed = true
			return
		}
		if view != 0 && key == "tick" {
			if a.Loading {
				if now.Sub(a.asked) < energyWait {
					return
				}
				if a.retried {
					a.Loading, a.TimedOut = false, true
					changed = true
					return
				}
				a.retried = true
			} else {
				a.retried = false
			}
		} else {
			if view != 0 && !a.navigate(key, now) {
				return
			}
			a.retried = false
		}
		changed = true
		a.direct, a.equipmentView = key != "tick", 0
		r.nextEnergyView()
		q := a.query
		a.Scope, a.What, a.Span, a.Back = r.energyView, q.what, q.span, q.back
		cached, fresh := a.cached(q, now)
		a.Report, a.Loading, a.TimedOut = cached, fresh <= 0, false
		if fresh > 0 {
			s.armEnergy(p, fresh)
			return
		}
		a.asked = now
		event = q.event(l.Begin.Inbox, r.session, rev, a.Scope)
		s.armEnergy(p, energyWait)
	})
	if event.Name != "" {
		s.emitManager(eventGrant, event)
	}
	if changed {
		Changed.Emit(struct{}{})
	}
	return changed
}

func (q energyQuery) event(inbox, session, rev string, scope uint32) component.Event {
	return component.Event{Name: "esphome.screen_energy", Data: map[string]string{
		"inbox": inbox, "session": session, "rev": rev, "view": strconv.FormatUint(uint64(scope), 10),
		"what": q.what, "span": q.span, "back": strconv.Itoa(q.back), "page": strconv.Itoa(q.page), "per": strconv.Itoa(q.per), "id": q.id,
	}}
}

func (r *Receiver) nextEnergyView() {
	r.energyView++
	if r.energyView == 0 {
		r.energyView++
	}
}

// Receiver.mu is held and has already checked the session and revision.
func (s *Screen) receiveEnergy(raw []byte, grant uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.panel
	if grant == 0 || p == nil || p.grant != grant || p.energy == nil || current.Load() != s {
		return false
	}
	a := p.energy
	if time.Since(a.asked) >= energyWait {
		return false
	}
	l := s.recv.active
	if l == nil || l.Rev != p.rev || p.index < 0 || p.index >= len(l.Tiles) {
		return false
	}
	t := l.Tiles[p.index]
	t.grant = grant
	if t.Entity != p.entity || t.liveEnergy(tileOptions(t)) != a.root {
		return false
	}
	now := time.Now()
	if !a.Loading {
		if a.equipmentView == 0 || !a.canShowEquipment() || s.recv.feedStale(now) {
			return false
		}
		q := a.equipmentQuery()
		answer := decodeEnergy(raw, q, a.equipmentView)
		if !a.matchesEquipment(answer) {
			return false
		}
		a.equipmentView = 0
		a.remember(q, answer, now)
		return true
	}
	data := decodeEnergy(raw, a.query, a.Scope)
	if data == nil {
		return false
	}
	if a.query.what == "devices" {
		a.query.page = data.Page
	}
	// Old rows remained readable during a refresh. Never use a tap from
	// that frame to choose the new occupant of the same row.
	if a.Report != nil {
		s.recv.nextEnergyView()
		a.Scope = s.recv.energyView
	}
	if a.Tabs != data.Tabs {
		a.recent = nil
	}
	a.Report, a.Tabs, a.Loading = data, data.Tabs, false
	s.armEnergy(p, energyFresh)
	a.remember(a.query, data, now)
	if a.direct && a.canShowEquipment() && a.equipment(now) == nil {
		scope, i, entity, rev := a.Scope, p.index, p.entity, p.rev
		s.recv.energyNext = func() { s.stepEnergy(i, entity, rev, 0, scope, "equipment") }
	}
	return true
}

func (a *energyPanel) remember(q energyQuery, data *EnergyReport, now time.Time) {
	a.recent = slices.DeleteFunc(a.recent, func(x energyAnswer) bool { return x.query == q })
	a.recent = append(a.recent, energyAnswer{q, data, now})
	if len(a.recent) > 6 {
		a.recent = a.recent[1:]
	}
}

// EnergyOverviewFits reserves space for both the graph and four usable
// rows. Other sizes still offer the complete paged Devices tab.
func EnergyOverviewFits(width, height int) bool { return width >= 800 && height >= 480 }

func (a *energyPanel) canShowEquipment() bool {
	if !a.wide || !a.Tab("devices") || a.Loading || a.TimedOut || a.Report == nil || !a.Report.periodKnown || (a.What != "usage" && a.What != "solar") {
		return false
	}
	for i := range a.Report.Sources {
		if a.Report.SourceTotal(i) == nil {
			return false
		}
	}
	return len(a.Report.Sources) > 0
}

func (a *energyPanel) equipmentQuery() energyQuery {
	return energyQuery{what: "devices", span: a.Span, back: a.Back, per: a.query.per}
}

// A separate reply must describe the same actual window. Relative
// periods can cross midnight between questions. A Solar total measures
// generation, so it cannot stand in for the household's consumption.
func (a *energyPanel) matchesEquipment(d *EnergyReport) bool {
	r := a.Report
	return d != nil && d.periodKnown && d.Tabs == r.Tabs && d.Page == 0 && (d.Pages == 1 || len(d.Rows) == a.query.per) &&
		d.Start == r.Start && d.Offset == r.Offset && d.Count == r.Count && d.Current == r.Current &&
		(a.What == "solar" || d.Total != nil && r.Total != nil && *d.Total == *r.Total)
}

func (a *energyPanel) equipment(now time.Time) *EnergyReport {
	if !a.canShowEquipment() {
		return nil
	}
	d, fresh := a.cached(a.equipmentQuery(), now)
	if fresh > 0 && a.matchesEquipment(d) {
		return d
	}
	return nil
}

// The main card may keep a previous reading visible with its loading
// status. Only a fresh answer may be joined to another card.
func (a *energyPanel) cached(q energyQuery, now time.Time) (*EnergyReport, time.Duration) {
	for _, e := range a.recent {
		if e.query != q {
			continue
		}
		off := e.report.Offset
		if (now.Unix()+off)/86400 != (e.at.Unix()+off)/86400 {
			continue
		}
		age := now.Sub(e.at)
		if age >= 0 && age < energyFresh {
			return e.report, energyFresh - age
		}
		return e.report, 0
	}
	return nil, 0
}
