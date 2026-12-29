package tessera

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

// LampSettings represents one current parent tile, not the list of its
// group members. Actions take a scope and row, never a helper entity ID.
type LampSettings struct {
	Scope uint64
	Rows  []LampSetting
}

type LampSetting struct {
	Kind, Name, Current, Icon string
	Min, Max, Step, Value     float64
	entity                    string
	count                     int
}

var lightFrames atomic.Uint64

// Leave the live tile's X intact: preset keys independently revalidate
// their own rows there. Only accept a full parent frame on this link.
func (t *Tile) bindLightSettings(live bool) {
	t.lampScope, t.lampRows = 0, nil
	if live && t.A != nil && t.linked {
		if t.lampRows = lampRows(*t); len(t.lampRows) != 0 {
			t.lampScope = lightFrames.Add(1)
		}
	}
}

// Helper rows are neither saved nor offered to users of a layout copy.
func (t *Tile) forgetLightSettings() bool {
	t.lampScope, t.lampRows = 0, nil
	if domain(t.Entity) != "light" || len(t.X) == 0 {
		return false
	}
	var x map[string]json.RawMessage
	if json.Unmarshal(t.X, &x) != nil || x["rows"] == nil && x["nums"] == nil {
		return false
	}
	delete(x, "rows")
	delete(x, "nums")
	t.X = nil
	if len(x) > 0 {
		t.X, _ = json.Marshal(x)
	}
	return true
}

func lampLabel(s string, n int) bool {
	if s == "" || utf8.RuneCountInString(s) > n || strings.TrimSpace(s) != s || strings.HasSuffix(s, "…") || !literalText(s) {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) || r == utf8.RuneError {
			return false
		}
	}
	return true
}

// The sender encodes number limits and steps to three decimal places.
// Reject a missing value or an incoherent scale rather than guessing it.
func (a LampSetting) validNumber() bool {
	for _, v := range []float64{a.Min, a.Max, a.Step, a.Value} {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e6 || math.Abs(v*1000-math.Round(v*1000)) > 1e-6 {
			return false
		}
	}
	return a.Min < a.Max && a.Step >= .001 && a.Step <= a.Max-a.Min+1e-9 && (a.Max-a.Min)/a.Step <= 1e6 &&
		a.Value >= a.Min && a.Value <= a.Max && math.Abs(a.Snap(a.Value)-a.Value) < 1e-9
}

// Snap stays on the lattice even if the upper bound isn't on a step.
func (a LampSetting) Snap(v float64) float64 {
	if a.Step <= 0 || a.Max <= a.Min {
		return a.Min
	}
	n := min(math.Floor((a.Max-a.Min)/a.Step+1e-8), max(0, math.Round((v-a.Min)/a.Step+1e-9)))
	return math.Round((a.Min+a.Step*n)*1000) / 1000
}

func lampRows(t Tile) []LampSetting {
	var rows []LampSetting
	a := attrs(t.A)
	if flags, ok := presetInt(a, "supported_features", 0, 1<<31-1); ok && flags&4 != 0 {
		current, _ := a["effect"].(string)
		if !lampLabel(current, 48) {
			current = ""
		}
		rows = append(rows, LampSetting{Kind: "effect", Current: current, Icon: "creation", entity: t.Entity})
	}
	// A group's effect is the parent's own action. Its members do not
	// confer authority to discover another device's controls.
	x := attrs(t.X)
	if _, group := x["lamps"]; group {
		return rows
	}
	seen := map[string]bool{}
	for _, kind := range []string{"select", "number"} {
		field, limit := "rows", 3
		if kind == "number" {
			field, limit = "nums", 2
		}
		items, _ := x[field].([]any)
		if len(items) > limit {
			continue
		}
		for _, item := range items {
			m, _ := item.(map[string]any)
			entity, _ := m["e"].(string)
			name, _ := m["n"].(string)
			if !validTileEntity(entity) || domain(entity) != kind || strings.HasSuffix(entity, ".all") || !lampLabel(name, 32) {
				continue
			}
			if seen[entity] || seen[strings.ToLower(name)] {
				return nil
			}
			seen[entity], seen[strings.ToLower(name)] = true, true
			icon, _ := json.Marshal(m["i"])
			r := LampSetting{entity: entity, Kind: kind, Name: name}
			r.Icon, _ = iconName(icon)
			if kind == "select" {
				r.Current, _ = m["s"].(string)
				count, ok := presetInt(m, "c", 1, lampOptionLimit)
				if !ok || !lampLabel(r.Current, 48) || r.Current == "unknown" || r.Current == "unavailable" {
					continue
				}
				r.count = count
			} else {
				var okLo, okHi, okStep, okValue bool
				r.Min, okLo = num(m, "lo")
				r.Max, okHi = num(m, "hi")
				r.Step, okStep = num(m, "st")
				r.Value, okValue = num(m, "v")
				if !okLo || !okHi || !okStep || !okValue || !r.validNumber() {
					continue
				}
			}
			rows = append(rows, r)
		}
	}
	return rows
}

// Receiver.mu must be held. Every full state changes the scope. Partial
// updates, reconnects and an expired grant invalidate the old one.
func (ref LampRef) settingsTile(r *Receiver) (Tile, bool) {
	l := r.active
	now := time.Now()
	s := current.Load()
	if ref.token != nil || s == nil || s.recv != r || l == nil || ref.Index < 0 || ref.Index >= len(l.Tiles) || ref.Rev != l.Rev || r.feedStale(now) {
		return Tile{}, false
	}
	t := l.Tiles[ref.Index]
	t.grant = r.managerGrant(now)
	if t.grant == 0 || !t.linked || t.lampScope == 0 || t.I != ref.Index || t.Entity != ref.Entity || domain(t.Entity) != "light" || t.Entity == "light.all" || !validTileEntity(t.Entity) ||
		t.Slot == nil || *t.Slot < 0 || t.In != nil || t.Bar != 0 || t.State != "on" && t.State != "off" {
		return Tile{}, false
	}
	o := tileOptions(t)
	if o.Ask || o.Guard != "" || o.Display == "watch" || o.isPress(t) || len(o.Act) != 0 || !plan(t, o).active() ||
		o.Tap != "" && o.Tap != "auto" && o.Tap != "detail" && o.Tap != "toggle" {
		return Tile{}, false
	}
	return t, true
}

func (ref LampRef) Settings() *LampSettings {
	s := current.Load()
	if s == nil {
		return nil
	}
	r := s.recv
	r.mu.Lock()
	t, ok := ref.settingsTile(r)
	r.mu.Unlock()
	if !ok {
		return nil
	}
	return &LampSettings{Scope: t.lampScope, Rows: slices.Clone(t.lampRows)}
}

func (ref LampRef) Number(scope uint64, row int, value float64) bool {
	menu := ref.Settings()
	if menu == nil || menu.Scope != scope || row < 0 || row >= len(menu.Rows) || math.IsNaN(value) || math.IsInf(value, 0) {
		return false
	}
	a := menu.Rows[row]
	if a.Kind != "number" || value < a.Min || value > a.Max || a.Snap(value) != value || value == a.Value {
		return false
	}
	return ref.sendSetting(scope, "number.set_value", map[string]any{"entity_id": a.entity, "value": value})
}

func (ref LampRef) sendSetting(scope uint64, service string, data map[string]any) bool {
	s := current.Load()
	if s == nil || PanelOpen() {
		return false
	}
	r := s.recv
	r.mu.Lock()
	t, ok := ref.settingsTile(r)
	r.mu.Unlock()
	if !ok || t.lampScope != scope || current.Load() != s {
		return false
	}
	CallSecretReply("", service, data, "2025.12", func(error) {})
	return true
}
