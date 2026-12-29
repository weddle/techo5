package tessera

import (
	"encoding/json"
	"strings"
	"time"
)

// These are partial observations. An absent level is different from 0%,
// as is an absent hue from red. A lamp may have both Kelvin and an HS
// estimate of the same white.
type lampItem struct {
	Entity     string `json:"e"`
	Name       string `json:"n"`
	On         int    `json:"s"`
	Missing    int    `json:"u"`
	Dim        int    `json:"d"`
	Modes      int    `json:"c"`
	Level      int    `json:"b"`
	Hue        *int   `json:"h"`
	Saturation int    `json:"sa"`
	White      int    `json:"k"`
	Low        int    `json:"lo"`
	High       int    `json:"hi"`
}

// A ref retains only a token, never a list of names or entity IDs.
// Preserve it across state updates, replace it if any row changes
// identity, availability or controls.
type lampGroup struct {
	link  uint64
	token *byte
	items []lampItem
}

func (m lampItem) valid() bool {
	kelvin := func(k int) bool { return k == 0 || k >= 1000 && k <= 15000 }
	return domain(m.Entity) == "light" && m.Entity != "light.all" && validTileEntity(m.Entity) &&
		strings.TrimSpace(m.Name) != "" && m.On >= 0 && m.On <= 1 && m.Missing >= 0 && m.Missing <= 1-m.On &&
		m.Dim >= 0 && m.Dim <= 1 && m.Modes >= 0 && m.Modes <= 3 && (m.Modes == 0 || m.Dim == 1) &&
		m.Level >= 0 && m.Level <= 100 && (m.Hue == nil || *m.Hue >= 0 && *m.Hue < 360) &&
		m.Saturation >= 0 && m.Saturation <= 100 &&
		kelvin(m.White) && kelvin(m.Low) && kelvin(m.High) && (m.Low == 0 || m.High == 0 || m.Low < m.High)
}

func (m lampItem) sameRow(old lampItem) bool {
	return m.Entity == old.Entity && m.Name == old.Name && m.Missing == old.Missing &&
		m.Modes == old.Modes && m.Dim == old.Dim && m.Low == old.Low && m.High == old.High
}

func (t *Tile) takeLamps(link uint64, raw json.RawMessage, old *lampGroup) {
	var items []lampItem
	if json.Unmarshal(raw, &items) != nil || len(items) == 0 || len(items) > 24 {
		return
	}
	seen := map[string]bool{t.Entity: true}
	same := old != nil && old.link == link && len(old.items) == len(items)
	for i, m := range items {
		if !m.valid() || seen[m.Entity] {
			return
		}
		seen[m.Entity] = true
		same = same && m.sameRow(old.items[i])
	}
	g := &lampGroup{link: link, items: items}
	if same {
		g.token = old.token
	} else {
		g.token = new(byte)
	}
	t.lamps = g
}

func (m lampItem) placed(lang string, numbers NumberFormat) Placed {
	l := Lamp{Auto: true, Dim: m.Dim == 1, Color: m.Modes&1 != 0, Brightness: -1, MinK: m.Low, MaxK: m.High}
	// Do not invent a temperature range for a member whose group did
	// not send one. Power and dimming remain useful.
	l.White = m.Modes&2 != 0 && l.MinK > 0 && l.MinK < l.MaxK
	p := Placed{Numbers: numbers, Entity: m.Entity, Name: strings.TrimSpace(m.Name), Lamp: &l, State: "off", Icon: "lightbulb-off"}
	switch {
	case m.Missing != 0:
		p.State, p.Gone, p.Passive = "unavailable", true, true
	case m.On != 0:
		p.State, p.On, p.Icon = "on", true, "lightbulb"
		if l.Dim && m.Level > 0 {
			l.Brightness = m.Level
		}
		if m.Modes&2 != 0 && m.White > 0 {
			p.Kelvin = float64(m.White)
			if m.White >= l.MinK && m.White <= l.MaxK {
				l.NowK = m.White
			}
		} else if m.Hue != nil && l.Color {
			p.HS = &[2]float64{float64(*m.Hue), float64(m.Saturation)}
		}
	}
	p.Value = p.Numbers.words(lang, "light", p.State, nil)
	return p
}

func (t Tile) liveLamps() bool {
	return t.grant != 0 && t.linked && t.lamps != nil && t.lamps.link == peerEpoch()
}

// LampMember is one view of a parent’s controls, never a new tile.
type LampMember struct {
	Ref  LampRef
	Tile Placed
}

// Members offers scoped controls only for the current parent. There
// is deliberately no action accepting a caller-supplied member entity.
func (ref LampRef) Members() []LampMember {
	s := current.Load()
	if ref.token != nil || s == nil {
		return nil
	}
	raw, _, rev, ok := s.tile(ref.Index, ref.Entity, time.Now())
	if !ok || rev != ref.Rev || !raw.liveLamps() {
		return nil
	}
	list := make([]LampMember, len(raw.lamps.items))
	lang := screenLang()
	for i, m := range raw.lamps.items {
		member := ref
		member.token, member.grant, member.pos = raw.lamps.token, raw.grant, i
		list[i] = LampMember{member, m.placed(lang, raw.numbers)}
	}
	return list
}

// Resolve a command against the current row. HA alone confirms the
// result through a new state. Never mark the group as changed, retry
// on another connection or fall back to the parent action.
func (ref LampRef) member(t Tile) (Placed, bool) {
	if !t.liveLamps() || ref.grant != t.grant || ref.token != t.lamps.token || ref.pos < 0 || ref.pos >= len(t.lamps.items) {
		return Placed{}, false
	}
	p := t.lamps.items[ref.pos].placed(screenLang(), t.numbers)
	return p, !p.Passive
}
