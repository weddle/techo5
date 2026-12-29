package tessera

import (
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// Instrument is a control on a live console. Merely showing a position,
// a volume or a temperature never implies that it can be changed.
type Instrument struct {
	Scope        uint64
	Level        *Level
	Button, Icon string
	service      string
}

type instrumentLink struct {
	scope, peer, grant uint64
}

var instrumentScopes atomic.Uint64

func (r *Receiver) linkConsole() {
	if r.active == nil {
		return
	}
	for i := range r.active.Tiles {
		r.linkInstrument(&r.active.Tiles[i])
	}
}

// Mark only a committed console tile or a new full state for that tile.
// The marker never survives a cache or a refresh of the underlying value.
func (r *Receiver) linkInstrument(t *Tile) {
	t.instrument = nil
	if t.Slot == nil || !t.linked || r.active == nil {
		return
	}
	cols, rows := r.layoutGrid(r.active)
	cells := cols * rows
	if cells <= 0 || *t.Slot < 0 || *t.Slot/cells >= len(r.active.Pages) {
		return
	}
	index := *t.Slot % cells
	for _, b := range r.active.Pages[*t.Slot/cells].Sections {
		if b.Place != "console" || !b.overlaps(index%cols, index/cols, 1, 1) {
			continue
		}
		peer, grant := r.managerLink(), r.managerGrant(time.Now())
		if peer != 0 && grant != 0 {
			t.instrument = &instrumentLink{scope: instrumentScopes.Add(1), peer: peer, grant: grant}
		}
		return
	}
}

func (t Tile) instrumentOf(o options, p Placed) *Instrument {
	mark := t.instrument
	if mark == nil || !t.linked || mark.peer != peerEpoch() || t.grant != mark.grant || p.Passive || p.NoInline || o.Ask || o.isPress(t) || len(o.Act) > 0 ||
		o.Tap != "" && o.Tap != "auto" || o.Guard != "" || !validTileEntity(t.Entity) || strings.HasSuffix(t.Entity, ".all") {
		return nil
	}
	a := attrs(t.A)
	d := domain(t.Entity)
	flags, declared := presetInt(a, "supported_features", 0, 1<<31-1)
	c := &Instrument{Scope: mark.scope}
	key := func(id, icon, service string) { c.Button, c.Icon, c.service = id, icon, service }
	switch d {
	case "light":
		modes, _ := a["supported_color_modes"].([]any)
		if len(modes) == 0 {
			return nil
		}
		// Require a known mode before offering even the power key.
		recognized := false
		for _, mode := range modes {
			switch mode {
			case "onoff", "brightness", "white", "color_temp", "hs", "rgb", "rgbw", "rgbww", "xy":
				recognized = true
			}
		}
		if !recognized {
			return nil
		}
		switch t.State {
		case "on":
			key("off", "power", "light.turn_off")
			if _, ok := presetInt(a, "brightness", 0, 255); ok && p.validSlider("brightness") {
				c.Level = p.Level
			}
		case "off":
			key("on", "power", "light.turn_on")
		}
	case "climate":
		// A range thermostat has two setpoints. Never guess which this
		// instrument should move, nor default to another temperature unit.
		if !declared || flags&1 == 0 || flags&2 != 0 || t.State != "heat" && t.State != "cool" && t.State != "auto" || !p.validSlider("temperature") {
			return nil
		}
		modes, _ := a["hvac_modes"].([]any)
		if !slices.Contains(modes, any(t.State)) {
			return nil
		}
		lo, a1 := num(a, "min_temp")
		hi, a2 := num(a, "max_temp")
		step, a3 := num(a, "target_temp_step")
		if !a1 || !a2 || !a3 || lo < -273 || hi > 1000 || step <= 0 || step > hi-lo {
			return nil
		}
		c.Level = p.Level
	case "media_player":
		if !declared || t.State != "playing" && t.State != "paused" && t.State != "idle" {
			return nil
		}
		if flags&mediaVolume != 0 {
			if v, ok := num(a, "volume_level"); ok && v >= 0 && v <= 1 {
				c.Level = &Level{Kind: "volume", Min: 0, Max: 100, Step: 1, Value: math.Round(v * 100)}
			}
		}
		if t.State == "playing" && flags&1 != 0 {
			key("pause", "pause", "media_player.media_pause")
		}
		if t.State == "paused" && flags&16384 != 0 {
			key("play", "play", "media_player.media_play")
		}
	case "cover":
		// A door, garage, window or unknown class keeps its existing
		// guarded detail card. Do not assume a motor is a shade.
		if !declared || !groupShade(str(a, "device_class")) || !coverState(t.State) {
			return nil
		}
		if t.State == "opening" || t.State == "closing" {
			if flags&coverStop != 0 {
				key("stop", "stop", "cover.stop_cover")
			}
		} else if flags&coverPosition != 0 && p.validSlider("position") {
			c.Level = p.Level
		}
	case "vacuum":
		if !declared {
			return nil
		}
		switch t.State {
		case "cleaning", "returning":
			if t.State == "cleaning" && flags&vacuumCanPause != 0 {
				key("pause", "pause", "vacuum.pause")
			} else if flags&vacuumCanStop != 0 {
				key("stop", "stop", "vacuum.stop")
			}
		case "idle", "docked", "paused":
			if flags&vacuumCanStart != 0 {
				key("start", "play", "vacuum.start")
			}
		}
	}
	if l := c.Level; l != nil && (l.Value < l.Min || l.Value > l.Max || l.Step <= 0 || l.Max <= l.Min) {
		c.Level = nil
	}
	if c.Level == nil && c.Button == "" {
		return nil
	}
	return c
}

// ConsoleControl accepts only the active key or the active dial. It
// neither runs the tile's default action nor redirects a media command
// to a grouped player. Locks use the regular detail card exclusively.
func ConsoleControl(i int, entity, rev string, scope uint64, key string, value float64) bool {
	s := current.Load()
	if s == nil || PanelOpen() || scope == 0 || key == "" || math.IsNaN(value) || math.IsInf(value, 0) {
		return false
	}
	now := time.Now()
	raw, _, active, ok := s.tile(i, entity, now)
	if !ok || active != rev || raw.instrument == nil || raw.instrument.scope != scope {
		return false
	}
	o := tileOptions(raw)
	p := describe(raw, o, screenLang())
	c := raw.instrumentOf(o, p)
	if c == nil {
		return false
	}
	service := c.service
	data := map[string]any{"entity_id": entity}
	if l := c.Level; l != nil && key == l.Kind {
		if value < l.Min || value > l.Max {
			return false
		}
		v := snap(value, *l)
		if v == snap(l.Value, *l) {
			return false
		}
		switch key {
		case "brightness":
			if v == 0 {
				service = "light.turn_off"
			} else {
				service = "light.turn_on"
				data["brightness_pct"] = int(v)
			}
		case "position":
			service = "cover.set_cover_position"
			data["position"] = int(v)
		case "temperature":
			service = "climate.set_temperature"
			data["temperature"] = v
		case "volume":
			service = "media_player.volume_set"
			data["volume_level"] = v / 100
		default:
			return false
		}
	} else if key != c.Button || service == "" {
		return false
	}
	latest, _, latestRev, ok := s.tile(i, entity, time.Now())
	if current.Load() != s || !ok || latestRev != rev || latest.grant != raw.grant || latest.instrument != raw.instrument || raw.instrument.peer != peerEpoch() || PanelOpen() {
		return false
	}
	CallSecretReply("", service, data, "2025.12", func(error) {})
	return true
}
