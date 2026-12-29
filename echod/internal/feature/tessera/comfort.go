package tessera

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"
)

// ComfortCard keeps a tile's targets separate from its current readings.
// A range always travels as a pair, never as a single temperature.
type ComfortCard struct {
	Action, Power, Unit string
	Current, Humidity   *float64
	Low, High           *Level
	Rows                []ComfortRow
	highSelected        bool
}

type ComfortRow struct {
	Kind, Selected string
	Choices        []Choice
}

const (
	climateTarget = 1
	climateRange  = 2
	climateFan    = 8
	climatePreset = 16
	climateSwing  = 32
	climateOff    = 128
	climateOn     = 256
)

func comfortFeatures(a map[string]any) (int, bool) {
	if _, present := a["supported_features"]; !present {
		return 0, true
	}
	flags, ok := num(a, "supported_features")
	return int(flags), ok && flags >= 0 && flags <= math.MaxInt32 && math.Trunc(flags) == flags
}

func comfortNumber(a map[string]any, key string, lo, hi float64) *float64 {
	if n, ok := num(a, key); ok && n >= lo && n <= hi {
		return &n
	}
	return nil
}

func (c *ComfortCard) add(kind, current string, values []Choice) {
	if len(values) > 0 {
		c.Rows = append(c.Rows, ComfortRow{kind, current, values})
	}
}

// Do not treat malformed limits as instructions to substitute new ones.
// Preserve the existing legacy defaults for single-target devices.
func validTarget(a map[string]any, l *Level) bool {
	if l == nil || l.Value < l.Min || l.Value > l.Max || l.Min < -273.15 || l.Max > 1000 || l.Max <= l.Min || l.Step < .001 || l.Step > l.Max-l.Min {
		return false
	}
	for _, k := range []string{"min_temp", "max_temp", "target_temp_step"} {
		if _, present := a[k]; present {
			if n, ok := num(a, k); !ok || k == "target_temp_step" && n <= 0 {
				return false
			}
		}
	}
	return true
}

func (p *Placed) climateData(a map[string]any) {
	bits, valid := comfortFeatures(a)
	if !valid || !hvacMode(p.State) {
		p.Level, p.Modes, p.Controls = nil, nil, nil
		return
	}
	c := &ComfortCard{Current: comfortNumber(a, "current_temperature", -273.15, 1000), Humidity: comfortNumber(a, "current_humidity", 0, 100), Unit: str(a, "temperature_unit")}
	p.Comfort = c
	p.Modes = nil
	var modes []Choice
	for _, mode := range exactChoices(a["hvac_modes"], nil, 64) {
		if !hvacMode(mode.Value) {
			continue
		}
		p.Modes = append(p.Modes, mode.Value)
		if mode.Value != "off" {
			modes = append(modes, mode)
		}
	}
	c.add("mode", p.State, modes)
	if p.State == "off" {
		if bits&climateOn != 0 {
			c.Power = "comfort:on"
		}
		p.Level = nil
		return
	}
	c.Action = str(a, "hvac_action")
	if bits&climateOff != 0 {
		c.Power = "comfort:off"
	} else if slices.Contains(p.Modes, "off") {
		c.Power = "comfort:mode-off"
	}
	_, explicit := a["supported_features"]
	_, haveLow := a["target_temp_low"]
	_, haveHigh := a["target_temp_high"]
	rangeMode := (haveLow || haveHigh) && (p.State == "heat_cool" || p.Level == nil || bits&climateTarget == 0)
	if rangeMode {
		p.Level = nil
		if bits&climateRange != 0 || !explicit {
			low, okLow := num(a, "target_temp_low")
			high, okHigh := num(a, "target_temp_high")
			lo, hasMin := num(a, "min_temp")
			hi, hasMax := num(a, "max_temp")
			step, ok := num(a, "target_temp_step")
			if !ok {
				step = .5
				if c.Unit == "°F" {
					step = 1
				}
			}
			l := &Level{Kind: "low", Value: low, Min: lo, Max: hi, Step: step}
			if okLow && okHigh && hasMin && hasMax && low <= high && high <= hi && validTarget(a, l) {
				c.Low = l
				c.High = &Level{Kind: "high", Value: high, Min: lo, Max: hi, Step: step}
			}
		}
	} else if explicit && bits&climateTarget == 0 || !validTarget(a, p.Level) {
		p.Level = nil
	}
	for _, option := range []struct {
		kind    string
		feature int
	}{{"fan", climateFan}, {"swing", climateSwing}, {"preset", climatePreset}} {
		key := option.kind + "_mode"
		if current, ok := a[key].(string); ok && bits&option.feature != 0 {
			c.add(option.kind, current, exactChoices(a[key+"s"], nil, 64))
		}
	}
}

func hvacMode(mode string) bool {
	switch mode {
	case "off", "heat", "cool", "heat_cool", "auto", "dry", "fan_only":
		return true
	}
	return false
}

func (s *Screen) comfortControl(i int, raw, t Tile, rev string, p Placed, key string, now time.Time, call func(string, map[string]string, string)) {
	c := p.Comfort
	d := domain(p.Entity)
	switch {
	case key == c.Power:
		switch key {
		case "comfort:off":
			call(d+".turn_off", nil, "off")
		case "comfort:on":
			next := ""
			if d == "humidifier" {
				next = "on"
			}
			call(d+".turn_on", nil, next)
		case "comfort:mode-off":
			if d == "water_heater" {
				call("water_heater.set_operation_mode", map[string]string{"operation_mode": "off"}, "off")
			} else {
				call("climate.set_hvac_mode", map[string]string{"hvac_mode": "off"}, "off")
			}
		}
	case key == "up" || key == "down":
		if l := p.Level; l != nil {
			v := comfortStep(l, key == "up")
			if v != l.Value {
				s.setLevel(i, raw, t, rev, v, now)
			}
		}
	case strings.HasPrefix(key, "range:") && c.Low != nil && c.High != nil:
		side, l := "low", c.Low
		if c.highSelected {
			side, l = "high", c.High
		}
		if key != "range:"+side+":up" && key != "range:"+side+":down" {
			return
		}
		values := [2]float64{c.Low.Value, c.High.Value}
		next := comfortStep(l, strings.HasSuffix(key, ":up"))
		if next == l.Value {
			return
		}
		if c.highSelected {
			values[1] = next
		} else {
			values[0] = next
		}
		if values[0] > values[1] {
			return
		}
		c := serviceCall(p.Entity, "climate.set_temperature", map[string]any{"target_temp_low": values[0], "target_temp_high": values[1]})
		s.request(i, raw, rev, c, pending{state: p.State, temperatures: &values}, now)
	default:
		kind, value, ok := strings.Cut(key, ":")
		if !ok {
			return
		}
		for _, r := range c.Rows {
			if kind != r.Kind || value == r.Selected {
				continue
			}
			for _, choice := range r.Choices {
				if choice.Value != value {
					continue
				}
				switch kind {
				case "mode":
					switch d {
					case "climate":
						call("climate.set_hvac_mode", map[string]string{"hvac_mode": value}, value)
					case "humidifier":
						call("humidifier.set_mode", map[string]string{"mode": value}, "")
					case "water_heater":
						call("water_heater.set_operation_mode", map[string]string{"operation_mode": value}, value)
					}
				case "away":
					Call(p.Entity, "water_heater.set_away_mode", map[string]any{"away_mode": value == "on"})
				case "fan":
					CallSecret(p.Entity, "climate.set_fan_mode", map[string]any{"fan_mode": value})
				case "swing":
					CallSecret(p.Entity, "climate.set_swing_mode", map[string]any{"swing_mode": value})
				case "preset":
					CallSecret(p.Entity, "climate.set_preset_mode", map[string]any{"preset_mode": value})
				}
				return
			}
		}
	}
}

func comfortStep(l *Level, up bool) float64 {
	delta := l.Step
	if !up {
		delta = -delta
	}
	return snap(l.Value+delta, *l)
}

func withTemperatures(raw json.RawMessage, v [2]float64) json.RawMessage {
	a := attrs(raw)
	a["target_temp_low"], a["target_temp_high"] = v[0], v[1]
	b, err := json.Marshal(a)
	if err != nil {
		return raw
	}
	return b
}
