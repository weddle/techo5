package tessera

import (
	"math"
	"time"
)

// LampRef binds the controls to the actual tile. Two tiles can show the
// same light with different actions, names, icons and presets.
type LampRef struct {
	Index       int
	Entity, Rev string
	// Only Members can issue a non-parent ref.
	token *byte
	grant uint64
	pos   int
}

func (ref LampRef) read(s *Screen, now time.Time) (Tile, Placed, bool) {
	if s == nil || domain(ref.Entity) != "light" || !validTileEntity(ref.Entity) {
		return Tile{}, Placed{}, false
	}
	raw, shown, rev, ok := s.tile(ref.Index, ref.Entity, now)
	if !ok || rev != ref.Rev || shown.State == "unavailable" || shown.State == "unknown" {
		return Tile{}, Placed{}, false
	}
	p := describe(shown, tileOptions(shown), screenLang())
	if p.Lamp == nil || p.Passive {
		return Tile{}, Placed{}, false
	}
	if ref.token != nil {
		p, ok = ref.member(raw)
	}
	return raw, p, ok
}

// Read rechecks the tile on each frame, including the bulb's current modes.
func (ref LampRef) Read() (Placed, bool) {
	_, p, ok := ref.read(current.Load(), time.Now())
	return p, ok
}

// Adjust sends only what the finger changed. In particular, changing white
// or color must not turn a dim lamp up to full brightness. Resolve a preset
// against this exact tile, also when it is repeated on the page.
func (ref LampRef) Adjust(kind string, value int) bool {
	return ref.adjust(current.Load(), kind, value, time.Now())
}

func (ref LampRef) adjust(s *Screen, kind string, value int, now time.Time) bool {
	raw, p, ok := ref.read(s, now)
	if !ok {
		return false
	}
	l := p.Lamp
	update := Preset{}
	switch kind {
	case "on", "off":
		if (kind == "on") == p.On {
			return false
		}
	case "brightness":
		if !l.Dim || value < 0 || value > 100 {
			return false
		}
		update.Brightness = value
		if value == 0 {
			kind = "off"
		}
	case "white":
		if !l.White || value < l.MinK || value > l.MaxK {
			return false
		}
		update.Kelvin = value
	case "hue", "saturation":
		if !l.Color {
			return false
		}
		h, sat := 0, 100
		if p.HS != nil {
			h = int(math.Round(p.HS[0])) % 360
			sat = int(math.Round(p.HS[1]))
		}
		if kind == "hue" {
			if value < 0 || value > 360 {
				return false
			}
			h = value % 360
			if sat == 0 {
				sat = 100
			}
		} else {
			if value < 0 || value > 100 || p.HS == nil {
				return false
			}
			sat = value
		}
		update.Color, update.Hue, update.Saturation = true, h, sat
	default:
		if ref.token != nil {
			return false // presets and their linked devices belong to the parent
		}
		for _, preset := range p.Presets {
			if preset.Enabled && preset.ID == kind {
				s.applyPreset(ref.Index, raw, ref.Rev, preset, now)
				return true
			}
		}
		return false
	}
	if ref.token != nil {
		data := update.lightData()
		data["entity_id"] = p.Entity
		service := "light.turn_on"
		if kind == "off" {
			service = "light.turn_off"
		}
		// A numbered call goes to only one HA. Keep the member out
		// of logs and rely on its next state, even on timeout.
		CallSecretReply("", service, data, "2025.12", func(error) {})
		return true
	}
	if kind == "off" || kind == "on" {
		CallSecret(p.Entity, "light.turn_"+kind, nil)
		s.hold(ref.Index, raw, ref.Rev, pending{state: kind}, now)
		return true
	}
	s.applyPreset(ref.Index, raw, ref.Rev, update, now)
	return true
}
