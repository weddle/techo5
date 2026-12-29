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
	Report                   *EnergyReport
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
	root    string
	query   energyQuery
	parents []energyQuery
	recent  []energyAnswer
	asked   time.Time
	retried bool
	timer   *time.Timer
}

const (
	energyFresh = 2 * time.Minute
	energyWait  = 10 * time.Second
)

// Only select an ID from the current, validated response. A stale row
// cannot open another device even if it occupies the same pixel.
func (p *energyPanel) navigate(key string) bool {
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
		raw, ok := strings.CutPrefix(key, "row:")
		n, err := strconv.Atoi(raw)
		if !ok || err != nil || q.what != "devices" || p.Report == nil || n < 0 || n >= len(p.Report.Rows) || len(p.parents) >= 8 {
			return false
		}
		row := p.Report.Rows[n]
		for _, parent := range p.parents {
			if parent.id == row.id {
				return false
			}
		}
		p.parents = append(p.parents, q)
		q.id, q.page = row.id, 0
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
	if ok && err == nil && view > 0 && action != "tick" {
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
	var link uint64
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
		link = r.managerLink()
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
			s.clearConfirmationsLocked()
			s.panel = p
		} else if p == nil || p.index != i || p.entity != entity || p.rev != rev || p.grant != t.grant || p.energy == nil || p.energy.Scope != view || p.energy.root != root {
			return
		}
		a := p.energy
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
			if view != 0 && !a.navigate(key) {
				return
			}
			a.retried = false
		}
		changed = true
		r.nextEnergyView()
		q := a.query
		a.Scope, a.What, a.Span, a.Back = r.energyView, q.what, q.span, q.back
		a.Loading, a.TimedOut, a.Report = true, false, nil
		for _, sample := range a.recent {
			if sample.query != q {
				continue
			}
			off := sample.report.Offset
			if (now.Unix()+off)/86400 != (sample.at.Unix()+off)/86400 {
				continue
			}
			a.Report = sample.report
			if age := now.Sub(sample.at); age >= 0 && age < energyFresh {
				a.Loading = false
				s.armEnergy(p, energyFresh-age)
				return
			}
		}
		a.asked = now
		event = component.Event{Name: "esphome.screen_energy", Data: map[string]string{
			"inbox": l.Begin.Inbox, "session": r.session, "rev": rev, "view": strconv.FormatUint(uint64(a.Scope), 10),
			"what": q.what, "span": q.span, "back": strconv.Itoa(q.back), "page": strconv.Itoa(q.page), "per": strconv.Itoa(q.per), "id": q.id,
		}}
		s.armEnergy(p, energyWait)
	})
	if event.Name != "" && current.Load() == s && link == peerEpoch() {
		component.Fire.Emit(event)
	}
	if changed {
		Changed.Emit(struct{}{})
	}
	return changed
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
	if !a.Loading || time.Since(a.asked) >= energyWait {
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
	a.Report, a.Tabs, a.Loading = data, data.Tabs, false
	s.armEnergy(p, energyFresh)
	a.recent = slices.DeleteFunc(a.recent, func(x energyAnswer) bool { return x.query == a.query })
	a.recent = append(a.recent, energyAnswer{a.query, data, time.Now()})
	if len(a.recent) > 6 {
		a.recent = a.recent[1:]
	}
	return true
}
