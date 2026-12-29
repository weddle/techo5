package tessera

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Optional fields stay optional. In particular a zero position is
// completely closed, while a missing position cannot drive a slider.
type coverItem struct {
	Entity   string `json:"e"`
	Name     string `json:"n"`
	State    string `json:"s"`
	Kind     string `json:"dc"`
	Features int    `json:"f"`
	Missing  int    `json:"u"`
	Assumed  int    `json:"as"`
	Position *int   `json:"p"`
	Tilt     *int   `json:"t"`
}

type coverGroup struct {
	link      uint64
	token     *byte
	permitted bool
	items     []coverItem
}

func coverState(s string) bool {
	switch s {
	case "open", "closed", "opening", "closing":
		return true
	}
	return false
}

// No guessed defaults for secondary targets. Do not let a group
// provide a shortcut to an access cover or an unclassified motor.
func groupShade(kind string) bool {
	switch kind {
	case "blind", "shade", "shutter", "curtain", "awning", "damper":
		return true
	}
	return false
}

func (m coverItem) valid() bool {
	percent := func(v *int) bool { return v == nil || *v >= 0 && *v <= 100 }
	return domain(m.Entity) == "cover" && validTileEntity(m.Entity) && m.Entity != "cover.all" &&
		strings.TrimSpace(m.Name) != "" && m.Features >= 0 && m.Features <= 1<<31-1 &&
		(m.Assumed == 0 || m.Assumed == 1) && percent(m.Position) && percent(m.Tilt) &&
		(m.Missing == 1 && m.State == "" || m.Missing == 0 && coverState(m.State))
}

func (m coverItem) sameRow(old coverItem) bool {
	return m.Entity == old.Entity && m.Name == old.Name && m.Kind == old.Kind &&
		m.Missing == old.Missing && m.Features == old.Features && m.Assumed == old.Assumed &&
		(m.Position == nil) == (old.Position == nil) && (m.Tilt == nil) == (old.Tilt == nil)
}

func (t *Tile) takeCovers(link uint64, raw json.RawMessage, old *coverGroup) {
	var items []coverItem
	if json.Unmarshal(raw, &items) != nil || len(items) == 0 || len(items) > 24 {
		return
	}
	g := &coverGroup{link: link, items: items, permitted: groupShade(str(attrs(t.A), "device_class"))}
	same := old != nil && old.link == link && old.permitted == g.permitted && len(items) == len(old.items)
	seen := map[string]bool{t.Entity: true}
	for i, m := range items {
		if !m.valid() || seen[m.Entity] {
			return
		}
		seen[m.Entity] = true
		same = same && m.sameRow(old.items[i])
	}
	if same {
		g.token = old.token
	} else {
		g.token = new(byte)
	}
	t.covers = g
}

func (t Tile) liveCovers() bool {
	return t.grant != 0 && t.linked && t.covers != nil && t.covers.link == peerEpoch()
}

func (m coverItem) positionControl() bool {
	return m.Position != nil && m.Features&coverPosition != 0
}

func (m coverItem) enabled() bool {
	if m.Missing != 0 || !groupShade(m.Kind) {
		return false
	}
	return m.Features&(coverOpen|coverClose|coverStop|coverTiltOpen|coverTiltClose|coverTiltStop) != 0 ||
		m.positionControl() || m.Tilt != nil && m.Features&coverTiltPosition != 0
}

// Reuse the normal cover's eligibility, endpoint and motor controls.
// The view and its hit map identify only the containing tile.
func (m coverItem) tile(i int, parent string) Placed {
	a := map[string]any{"supported_features": m.Features, "device_class": m.Kind, "assumed_state": m.Assumed == 1}
	if m.Position != nil {
		a["current_position"] = *m.Position
	}
	if m.Tilt != nil {
		a["current_tilt_position"] = *m.Tilt
	}
	data, _ := json.Marshal(a)
	t := Tile{I: i, Entity: parent, Name: m.Name, State: m.State, A: data}
	p := describe(t, options{}, screenLang())
	p.I, p.Face, p.Controls = i, coverWindow(t, options{}), panelRows(p)
	return p
}

// CoverPage is a local view. Scope is replaced on every transition
// including Back and opening a different member in the same slot.
type CoverPage struct {
	Scope  uint64
	Count  int
	Parent string
	Rows   []CoverRow
}
type CoverRow struct {
	Name, Icon, State string
	Position, Tilt    int
	Gone, Enabled     bool
	PositionKey       string
	Motors            []ControlKey
}

type coverCursor struct {
	scope  uint64
	token  *byte
	page   int
	member int // 0 parent, -1 list, positive one-based member
}

var coverScopes atomic.Uint64

func (c coverCursor) show(panel *Panel) bool {
	t := panel.Tile
	g := t.group
	if g == nil {
		return c.token == nil
	}
	if c.token != g.token || c.member > len(g.items) {
		return false
	}
	v := &CoverPage{Scope: c.scope, Count: len(g.items)}
	switch {
	case c.member < 0:
		panel.Page = c.page
		for i, m := range g.items {
			row := CoverRow{Name: strings.TrimSpace(m.Name), Icon: coverIcon(m.Kind, m.State), State: m.State, Position: -1, Tilt: -1, Gone: m.Missing != 0, Enabled: g.permitted && m.enabled()}
			if row.Gone {
				row.State = "unavailable"
			}
			if m.Position != nil {
				row.Position = *m.Position
			}
			if m.Tilt != nil {
				row.Tilt = *m.Tilt
			}
			if row.Enabled {
				prefix := "cover-list:" + strconv.Itoa(i) + ":"
				if m.positionControl() {
					row.PositionKey = prefix + "position"
				} else {
					row.Motors = m.tile(t.I, t.Entity).Keys["buttons"]
					for j := range row.Motors {
						row.Motors[j].ID = prefix + row.Motors[j].ID
					}
				}
			}
			v.Rows = append(v.Rows, row)
		}
	case c.member > 0:
		m := g.items[c.member-1]
		if !g.permitted || !m.enabled() {
			return false
		}
		v.Parent = t.Name
		panel.Tile = m.tile(t.I, t.Entity)
		panel.Tile.Numbers = t.Numbers
	}
	panel.Covers = v
	return true
}

// A list can address only a primary control. Additional controls such as
// tilt require opening that member's detail and obtaining its own scope.
func (g *coverGroup) listAction(key string) (int, string, bool) {
	rest, ok := strings.CutPrefix(key, "cover-list:")
	slot, op, split := strings.Cut(rest, ":")
	n, err := strconv.Atoi(slot)
	if !ok || !split || err != nil || n < 0 || n >= len(g.items) || slot != strconv.Itoa(n) {
		return 0, "", false
	}
	if g.items[n].positionControl() {
		return n, op, op == "position"
	}
	return n, op, op == "open" || op == "stop" || op == "close"
}

// CoverControl is exclusively for the current group view. A row's name
// opens another card. Navigation never moves a motor.
func CoverControl(i int, entity, rev string, scope uint64, key string, value float64) bool {
	s := current.Load()
	if s == nil || scope == 0 {
		return false
	}
	raw, _, active, ok := s.tile(i, entity, time.Now())
	if !ok || active != rev || !raw.liveCovers() {
		return false
	}
	g := raw.covers
	s.mu.Lock()
	p := s.panel
	if p == nil || p.index != i || p.entity != entity || p.rev != rev || p.grant != raw.grant || p.cover.token != g.token || p.cover.scope != scope {
		s.mu.Unlock()
		return false
	}
	c := &p.cover
	switch {
	case c.member == 0 && key == "panel-covers":
		c.member = -1
	case c.member > 0 && key == "panel-close":
		c.member = -1
	case c.member < 0 && key == "panel-close":
		c.member, c.page = 0, 0
	case c.member < 0 && key == "panel-next" && c.page+1 < len(g.items):
		c.page++
	case c.member < 0 && key == "panel-prev" && c.page > 0:
		c.page--
	case c.member < 0 && strings.HasPrefix(key, "cover-row:"):
		n, err := strconv.Atoi(strings.TrimPrefix(key, "cover-row:"))
		if err != nil || n < 0 || n >= len(g.items) || !g.permitted || !g.items[n].enabled() {
			s.mu.Unlock()
			return false
		}
		c.member = n + 1
	case c.member != 0 && c.member <= len(g.items) && g.permitted:
		n := c.member - 1
		if c.member < 0 {
			n, key, ok = g.listAction(key)
			if !ok {
				s.mu.Unlock()
				return false
			}
		}
		m := g.items[n]
		s.mu.Unlock()
		if !m.enabled() {
			return false
		}
		service, data := m.action(i, entity, key, value)
		if service == "" {
			return false
		}
		// Check once more after constructing a typed command. Never
		// replay a rejected action or fall back to the group.
		now, _, again, ok := s.tile(i, entity, time.Now())
		if current.Load() != s || !ok || again != rev || now.covers != g || now.grant != raw.grant || !now.liveCovers() {
			return false
		}
		s.mu.Lock()
		same := s.panel == p && p.cover.scope == scope
		s.mu.Unlock()
		if !same {
			return false
		}
		data["entity_id"] = m.Entity
		CallSecretReply("", service, data, "2025.12", func(error) {})
		return true
	default:
		s.mu.Unlock()
		return false
	}
	c.scope = coverScopes.Add(1)
	if s.held[i].confirm {
		delete(s.held, i)
	}
	s.mu.Unlock()
	Changed.Emit(struct{}{})
	return true
}

func (m coverItem) action(i int, parent, key string, value float64) (string, map[string]any) {
	p := m.tile(i, parent)
	if p.Passive || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 100 {
		return "", nil
	}
	if key == "position" && p.Level != nil && p.Level.Kind == key {
		return "cover.set_cover_position", map[string]any{"position": int(math.Round(value))}
	}
	if key == "tilt" && p.Tilt != nil {
		return "cover.set_cover_tilt_position", map[string]any{"tilt_position": int(math.Round(value))}
	}
	for _, row := range p.Keys {
		for _, k := range row {
			if k.Disabled || k.ID != key {
				continue
			}
			switch key {
			case "open", "stop", "close":
				return "cover." + key + "_cover", map[string]any{}
			case "tilt-open", "tilt-stop", "tilt-close":
				return k.service, map[string]any{}
			}
		}
	}
	return "", nil
}
