package tessera

import (
	"math"
	"strings"
)

// FanCard describes only what the tile reported. Tessera 0.4.135 normally
// forwards percentage and supported_features. A capability bit alone says
// nothing about the current direction, oscillation or allowed presets.
type FanCard struct {
	Power       string
	Percentage  int // -1 when unknown
	Direction   string
	Oscillating *bool
	Preset      string
	Presets     []Choice
}

const (
	fanOscillate  = 2
	fanDirection  = 4
	fanPresetMode = 8
	fanTurnOff    = 16
	fanTurnOn     = 32
)

func (p *Placed) fanData(a map[string]any) {
	flags, ok := num(a, "supported_features")
	_, present := a["supported_features"]
	if (p.State != "on" && p.State != "off") || present && (!ok || flags < 0 || flags > math.MaxInt32 || math.Trunc(flags) != flags) {
		p.Level = nil
		return
	}
	bits := int(flags)
	f := &FanCard{Percentage: -1}
	p.Fan = f
	// Older fans omit both power bits. If either is advertised, respect
	// the two independently, including when setting a speed of zero.
	legacy := bits&(fanTurnOff|fanTurnOn) == 0
	if p.On && (legacy || bits&fanTurnOff != 0) {
		f.Power = "fan:off"
	} else if !p.On && (legacy || bits&fanTurnOn != 0) {
		f.Power = "fan:on"
	}
	if v, ok := num(a, "percentage"); ok && v >= 0 && v <= 100 {
		f.Percentage = int(math.Round(v))
		if !p.On {
			f.Percentage = 0
		}
	} else {
		p.Level = nil
	}
	if _, hasStep := a["percentage_step"]; hasStep && p.Level != nil {
		if step, ok := num(a, "percentage_step"); !ok || step <= 0 || step > 100 {
			p.Level = nil
		}
	}
	if !p.On {
		return
	}
	if d := str(a, "direction"); bits&fanDirection != 0 && (d == "forward" || d == "reverse") {
		f.Direction = d
	}
	if on, ok := a["oscillating"].(bool); bits&fanOscillate != 0 && ok {
		f.Oscillating = &on
	}
	if preset, ok := a["preset_mode"].(string); bits&fanPresetMode != 0 && ok {
		f.Preset = preset
		f.Presets = selectChoices(a["preset_modes"], nil)
	}
}

// Each key carries the requested value, not an index or "toggle". A feed
// update between draw and release may remove the command but cannot turn
// it into the opposite action. Only the focused panel enables these keys.
func (f *FanCard) press(entity, key string, call func(string, map[string]string, string)) {
	switch {
	case key == "fan:off" && key == f.Power:
		call("fan.turn_off", nil, "off")
	case key == "fan:on" && key == f.Power:
		call("fan.turn_on", nil, "on")
	case f.Direction != "" && strings.HasPrefix(key, "fan:direction:"):
		d := strings.TrimPrefix(key, "fan:direction:")
		if d != f.Direction && (d == "forward" || d == "reverse") {
			call("fan.set_direction", map[string]string{"direction": d}, "")
		}
	case f.Oscillating != nil && (key == "fan:oscillate:on" || key == "fan:oscillate:off"):
		on := key == "fan:oscillate:on"
		if on != *f.Oscillating {
			Call(entity, "fan.oscillate", map[string]any{"oscillating": on})
		}
	case strings.HasPrefix(key, "fan:preset:"):
		for _, c := range f.Presets {
			if key == "fan:preset:"+c.Value && c.Value != f.Preset {
				CallSecret(entity, "fan.set_preset_mode", map[string]any{"preset_mode": c.Value})
				return
			}
		}
	}
}
