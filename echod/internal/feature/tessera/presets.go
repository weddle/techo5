package tessera

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Preset is a light tile's own color, white shade or brightness. A preset
// with device settings is applied only when every setting can be resolved
// against the current light's manager-supplied rows.
type Preset struct {
	ID                                  string
	Brightness, Kelvin, Hue, Saturation int
	Color, ShowLevel, Selected, Enabled bool
	effect                              string
	rows                                []presetRow
}

type presetRow struct {
	entity  string
	option  string
	number  float64
	current bool
}

// Name is the effect or device preset the user chose. Never display a
// helper's entity ID, or a choice from a disabled or incomplete preset.
func (p Preset) Name() string {
	if !p.Enabled {
		return ""
	}
	name := p.effect
	if p.Brightness == 0 && len(p.rows) == 1 {
		name = p.rows[0].option
	}
	if lampLabel(name, 64) {
		return name
	}
	return ""
}

func presetInt(m map[string]any, key string, lo, hi int) (int, bool) {
	v, ok := num(m, key)
	return int(v), ok && v >= float64(lo) && v <= float64(hi) && math.Trunc(v) == v
}

func presetWord(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 64 && literalText(s)
}

func lightPresets(t Tile, a map[string]any) []Preset {
	o := attrs(t.O)
	raw, _ := o["presets"].([]any)
	if len(raw) == 0 || len(raw) > 4 {
		return nil
	}
	show, _ := o["preset_levels"].(bool)
	list := make([]Preset, len(raw))
	for i, item := range raw {
		m, _ := item.(map[string]any)
		p := Preset{ID: "preset:" + strconv.Itoa(i), ShowLevel: show}
		p.Enabled = p.resolve(t, a, m)
		list[i] = p
	}
	return list
}

func (p *Preset) resolve(t Tile, a, m map[string]any) bool {
	for k := range m {
		switch k {
		case "b", "k", "h", "s", "fx", "rw":
		default:
			return false
		}
	}
	if rows, ok := m["rw"]; ok {
		if !t.linked || t.grant == 0 {
			return false
		}
		p.ID += ":" + strconv.FormatUint(t.grant, 10)
		if !p.resolveRows(attrs(t.X), rows) {
			return false
		}
		if len(m) == 1 {
			p.Selected = t.State == "on" && p.rowsCurrent()
			return true
		}
	}
	b, ok := presetInt(m, "b", 1, 100)
	if !ok {
		return false
	}
	p.Brightness = b
	lamp := lampOf(a)
	modes, _ := a["supported_color_modes"].([]any)
	if len(modes) > 0 && !lamp.Dim {
		return false
	}
	if v, ok := m["fx"]; ok {
		var valid bool
		p.effect, valid = presetWord(v)
		if !valid || !feature(a, 4, true) {
			return false
		}
	}
	_, white := m["k"]
	_, hue := m["h"]
	_, sat := m["s"]
	switch {
	case white && (hue || sat):
		return false
	case white:
		if len(modes) > 0 && !lamp.White {
			return false
		}
		p.Kelvin, ok = presetInt(m, "k", 1000, 15000)
		if !ok {
			return false
		}
		if min, has := num(a, "min_color_temp_kelvin"); has && float64(p.Kelvin) < min {
			return false
		}
		if max, has := num(a, "max_color_temp_kelvin"); has && float64(p.Kelvin) > max {
			return false
		}
	case hue || sat:
		if len(modes) > 0 && !lamp.Color {
			return false
		}
		h, okH := presetInt(m, "h", 0, 360)
		s, okS := presetInt(m, "s", 0, 100)
		if !okH || !okS {
			return false
		}
		p.Color, p.Hue, p.Saturation = true, h%360, s
	default:
		p.ShowLevel = p.ShowLevel || p.effect == ""
	}
	p.Selected = t.State == "on" && p.matches(a)
	return true
}

func (p Preset) rowsCurrent() bool {
	for _, row := range p.rows {
		if !row.current {
			return false
		}
	}
	return true
}

func (p Preset) matches(a map[string]any) bool {
	n, ok := num(a, "brightness")
	if !ok || n < 0 || n > 255 || math.Abs(n*100/255-float64(p.Brightness)) > 1 || p.effect != "" && str(a, "effect") != p.effect || !p.rowsCurrent() {
		return false
	}
	if p.Kelvin != 0 {
		k := activeWhite(a)
		return k != 0 && math.Abs(float64(k-p.Kelvin)) <= 50
	}
	if p.Color {
		hs := hueOf(a)
		if hs == nil || activeWhite(a) != 0 {
			return false
		}
		delta := math.Abs(hs[0] - float64(p.Hue))
		return min(delta, 360-delta) <= 3 && math.Abs(hs[1]-float64(p.Saturation)) <= 3
	}
	return true
}

func (p *Preset) resolveRows(x map[string]any, raw any) bool {
	rows, ok := raw.([]any)
	if !ok || len(rows) == 0 || len(rows) > 4 {
		return false
	}
	seen := map[string]bool{}
	for _, v := range rows {
		pair, _ := v.([]any)
		if len(pair) != 2 {
			return false
		}
		e, _ := pair[0].(string)
		if !validTileEntity(e) || seen[e] {
			return false
		}
		seen[e] = true
		key := "rows"
		row := presetRow{entity: e}
		switch domain(e) {
		case "select":
			s, ok := presetWord(pair[1])
			if !ok {
				return false
			}
			row.option = s
		case "number":
			n, ok := pair[1].(float64)
			if !ok || math.IsInf(n, 0) || math.IsNaN(n) {
				return false
			}
			key, row.number = "nums", n
		default:
			return false
		}
		links, _ := x[key].([]any)
		matches := 0
		for _, raw := range links {
			info, _ := raw.(map[string]any)
			if str(info, "e") != e {
				continue
			}
			if key == "nums" {
				lo, okLo := num(info, "lo")
				hi, okHi := num(info, "hi")
				step, okStep := num(info, "st")
				if !okLo || !okHi || !okStep || step <= 0 || row.number < lo || row.number > hi {
					return false
				}
				q := (row.number - lo) / step
				if math.Abs(q-math.Round(q)) > 1e-6 {
					return false
				}
				// A missing reading cannot select a preset. Compare on
				// the reported scale, including fractional steps.
				v, present := num(info, "v")
				row.current = present && math.Abs(v-row.number) < math.Min(step/2, .5)
			} else if count, ok := num(info, "c"); !ok || count < 1 {
				return false
			} else {
				row.current = row.option != "unknown" && row.option != "unavailable" && str(info, "s") == row.option
			}
			matches++
		}
		if matches != 1 {
			return false
		}
		p.rows = append(p.rows, row)
	}
	return true
}

func (p Preset) lightData() map[string]any {
	data := map[string]any{}
	if p.Brightness > 0 {
		data["brightness_pct"] = p.Brightness
	}
	if p.Kelvin > 0 {
		data["color_temp_kelvin"] = p.Kelvin
	}
	if p.Color {
		data["hs_color"] = []int{p.Hue, p.Saturation}
	}
	if p.effect != "" {
		data["effect"] = p.effect
	}
	return data
}

func (s *Screen) applyPreset(i int, raw Tile, rev string, p Preset, now time.Time) {
	if p.Brightness > 0 || p.Kelvin > 0 || p.Color {
		data := p.lightData()
		CallSecret(raw.Entity, "light.turn_on", data)
		s.hold(i, raw, rev, pending{state: "on", preset: &p}, now)
	}
	for _, row := range p.rows {
		// A previous call's listeners may have replaced the layout, revoked
		// the link or removed a device control. Never continue on that list.
		current, _, active, ok := s.tile(i, raw.Entity, time.Now())
		if !ok || active != rev || current.State == "unavailable" || !current.linked || current.grant != raw.grant ||
			string(current.O) != string(raw.O) || string(current.X) != string(raw.X) {
			return
		}
		if row.option != "" {
			CallSecret(row.entity, "select.select_option", map[string]any{"option": row.option})
		} else {
			CallSecret(row.entity, "number.set_value", map[string]any{"value": row.number})
		}
	}
}

func withPreset(raw json.RawMessage, p Preset) json.RawMessage {
	a := attrs(raw)
	if p.Brightness > 0 {
		a["brightness"] = float64(p.Brightness) * 255 / 100
	}
	if p.Kelvin > 0 || p.Color {
		delete(a, "rgb_color")
		delete(a, "color_temp_kelvin")
		delete(a, "hs_color")
		if p.Color {
			a["color_mode"] = "hs"
			a["hs_color"] = []int{p.Hue, p.Saturation}
		} else {
			a["color_mode"] = "color_temp"
			a["color_temp_kelvin"] = p.Kelvin
		}
	}
	if p.effect != "" {
		a["effect"] = p.effect
	}
	b, err := json.Marshal(a)
	if err != nil {
		return raw
	}
	return b
}
