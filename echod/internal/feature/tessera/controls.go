package tessera

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Controls are resolved from the options and the entity's reported features.
// Keep a displayed option's label separate from the exact value HA accepts.
type Choice struct{ Value, Label string }
type ControlKey struct {
	ID, Icon      string
	Position      int // keypad position, including empty keys
	Lit, Disabled bool
	service, next string
}

type ControlData struct {
	Unit, Selected string
	Choices        []Choice
	Commands       []ControlKey
	Keys           map[string][]ControlKey
	Tilt           *Level
	NoInline       bool
	Presets        []Preset
	Robot          *VacuumTile
	Fan            *FanCard     `json:"-"`
	Comfort        *ComfortCard `json:"-"`
	VacuumSettings []VacuumSetting
	linkGrant      uint64
	input          textRules
}

// HA feature bits, as used by Tessera's catalogue and card controls.
const (
	coverOpen         = 1
	coverClose        = 2
	coverPosition     = 4
	coverStop         = 8
	coverTiltOpen     = 16
	coverTiltClose    = 32
	coverTiltStop     = 64
	coverTiltPosition = 128
	remoteActivity    = 4
	humidifierModes   = 1
	heaterTemperature = 1
	heaterMode        = 2
	fanSetSpeed       = 1
	mediaVolume       = 4
	vacuumTurnOn      = 1
	vacuumTurnOff     = 2
	vacuumCanPause    = 4
	vacuumCanStop     = 8
	vacuumReturn      = 16
	vacuumCanStart    = 8192
)

func feature(a map[string]any, bit int, otherwise bool) bool {
	flags, ok := num(a, "supported_features")
	if !ok {
		return otherwise
	}
	return int(flags)&bit != 0
}

func choices(options, labels any) []Choice {
	list, _ := options.([]any)
	words, _ := labels.([]any)
	var out []Choice
	for i, raw := range list {
		value, ok := raw.(string)
		if !ok || value == "" || !literalText(value) {
			continue
		}
		label := value
		if len(list) == len(words) {
			if word, ok := words[i].(string); ok && word != "" {
				label = word
			}
		}
		out = append(out, Choice{Value: value, Label: label})
	}
	return out
}

// The manager translates labels independently of the option values and
// sends up to 16. Two raw values can translate to the same label. Prefix
// those rows by their position so even a narrow picker can tell them apart.
func selectChoices(options, labels any) []Choice {
	return exactChoices(options, labels, 16)
}

func exactChoices(options, labels any, limit int) []Choice {
	all := choices(options, labels)
	all = all[:min(limit, len(all))]
	shown := all[:0]
	values, labelsSeen := make(map[string]int), make(map[string]int)
	for _, c := range all {
		values[c.Value]++
		labelsSeen[strings.TrimSpace(c.Label)]++
	}
	for i, c := range all {
		// messages.py cuts at 48 bytes and discards any split UTF-8
		// character. 45..48 bytes can be a partial value. A repeated
		// raw value can also result from normalization or truncation.
		if len(c.Value) > 44 || values[c.Value] > 1 {
			continue
		}
		if labelsSeen[strings.TrimSpace(c.Label)] > 1 {
			label := strconv.Quote(c.Value)
			if c.Value != c.Label {
				label = c.Label + " (" + label + ")"
			}
			c.Label = strconv.Itoa(i+1) + " · " + label
		}
		shown = append(shown, c)
	}
	return shown
}

func (p *Placed) addKey(row, id, icon, service, next string, lit bool) {
	if p.Keys == nil {
		p.Keys = make(map[string][]ControlKey)
	}
	p.Keys[row] = append(p.Keys[row], ControlKey{ID: id, Icon: icon, Lit: lit, service: service, next: next})
}

func (p *Placed) controlData(t Tile, o options, a map[string]any) {
	d := domain(t.Entity)
	p.Selected = t.State
	p.Unit = str(a, "unit_of_measurement")
	p.NoInline = o.Inline == "none" || o.Display == "watch"
	if p.Passive {
		return
	}
	if historyAllowed(t, o) {
		p.linkGrant = t.grant
	}
	switch d {
	case "text", "input_text":
		p.input = editableText(t, o)
	case "todo":
		if canInput(t, o) {
			p.linkGrant = t.grant
		}
	case "climate":
		p.climateData(a)
	case "fan":
		p.fanData(a)
	case "light":
		p.Presets = lightPresets(t, a)
	case "select", "input_select":
		p.Choices = selectChoices(a["options"], attrs(t.X)["ol"])
		if o.Sub == "" || o.Sub == "auto" {
			for _, choice := range p.Choices {
				if choice.Value == t.State {
					p.Value = choice.Label
					break
				}
			}
		}
	case "humidifier":
		p.Selected = str(a, "mode")
		if feature(a, humidifierModes, false) {
			p.Choices = choices(a["available_modes"], nil)
		}
		p.Unit = "%"
	case "water_heater":
		if feature(a, heaterMode, false) {
			p.Choices = choices(a["operation_list"], nil)
		}
		p.Unit = "°"
	case "remote":
		p.Selected = str(a, "current_activity")
		if feature(a, remoteActivity, false) {
			p.Choices = choices(a["activity_list"], nil)
		}
		if p.Selected != "" && t.State == "on" && (o.Sub == "" || o.Sub == "auto") {
			p.Value = p.Selected
		}
		p.Commands = remoteCommands(attrs(t.X)["keys"])
	case "cover":
		p.coverControls(t, o, a)
	case "timer":
		switch t.State {
		case "active":
			p.addKey("buttons", "pause", "pause", "timer.pause", "paused", false)
		case "idle", "paused":
			p.addKey("buttons", "start", "play", "timer.start", "active", false)
		}
		if t.State == "active" || t.State == "paused" {
			p.addKey("buttons", "cancel", "stop", "timer.cancel", "idle", false)
		}
	case "vacuum":
		if t.State == "cleaning" {
			switch {
			case feature(a, vacuumCanPause, false):
				p.addKey("buttons", "pause", "pause", "vacuum.pause", "", false)
			case feature(a, vacuumCanStop, false):
				p.addKey("buttons", "stop", "stop", "vacuum.stop", "", false)
			case feature(a, vacuumTurnOff, false):
				p.addKey("buttons", "stop", "stop", "vacuum.turn_off", "", false)
			}
		} else if feature(a, vacuumCanStart, true) {
			p.addKey("buttons", "start", "play", "vacuum.start", "", false)
		} else if feature(a, vacuumTurnOn, false) {
			p.addKey("buttons", "start", "play", "vacuum.turn_on", "", false)
		}
		if feature(a, vacuumReturn, true) {
			p.addKey("buttons", "dock", "home", "vacuum.return_to_base", "", false)
		}
		if o.Display != "watch" && (o.Controls == "" || slices.Contains(p.Controls, "buttons")) {
			p.vacuumLinks(t, o, a)
		}
	}
	if d == "humidifier" || d == "water_heater" {
		p.Modes = nil
		for _, m := range p.Choices {
			p.Modes = append(p.Modes, m.Value)
		}
	}
	if slices.Contains(p.Controls, "toggle") || d == "remote" || d == "humidifier" || d == "light" {
		service, next := d+".turn_on", "on"
		if p.On {
			service, next = d+".turn_off", "off"
		}
		p.addKey("toggle", "power", "power", service, next, p.On)
	}
	if slices.Contains(p.Controls, "run") {
		service, _ := tapService(t.Entity, t.State)
		if d == "automation" {
			service = "automation.trigger"
		}
		if service != "" {
			p.addKey("run", "run", "play", service, "", false)
		}
	}
	if d == "media_player" && !feature(a, mediaVolume, true) {
		p.Volume = -1
	}
}

// The eleven entries are in the order of Tessera's catalogue.remote_keypad.
// Do not let a missing command shift any of its neighbours to another key.
func remoteCommands(raw any) []ControlKey {
	list, _ := raw.([]any)
	icons := []string{"chevron-up", "chevron-down", "chevron-left", "chevron-right", "check", "arrow-left", "home", "play-pause", "volume-plus", "volume-minus", "volume-mute"}
	if len(list) != len(icons) {
		return nil
	}
	var result []ControlKey
	for i, raw := range list {
		command, _ := raw.(string)
		if command == "" || !literalText(command) {
			continue
		}
		result = append(result, ControlKey{ID: "command:" + command, Icon: icons[i], Position: i})
	}
	return result
}

func (p Placed) hasChoice(value string) bool {
	for _, c := range p.Choices {
		if c.Value == value {
			return true
		}
	}
	return false
}

// The option in a choice hit zone is the original value, not its position.
// A change between drawing and touch may remove a choice, never retarget it.
func (s *Screen) otherControl(i int, raw, t Tile, rev string, p Placed, what string, now time.Time, call func(string, map[string]string, string)) bool {
	d := domain(t.Entity)
	if p.Comfort != nil && slices.Contains(p.Controls, "comfort-card") {
		s.comfortControl(i, raw, t, rev, p, what, now, call)
		return true
	}
	if d == "fan" && p.Fan != nil && slices.Contains(p.Controls, "fan-card") {
		p.Fan.press(t.Entity, what, call)
		return true
	}
	if p.Robot != nil && slices.Contains(p.Controls, "buttons") && s.vacuumControl(i, raw, rev, p, what, now) {
		return true
	}
	for _, row := range p.Controls {
		for _, key := range p.Keys[row] {
			if key.ID != what {
				continue
			}
			if key.Disabled {
				return true
			}
			if key.service == "" {
				continue
			}
			call(key.service, nil, key.next)
			return true
		}
	}
	switch {
	case d == "light" && strings.HasPrefix(what, "preset:") && slices.Contains(p.Controls, "presets"):
		for _, preset := range p.Presets {
			if preset.ID == what && preset.Enabled {
				s.applyPreset(i, raw, rev, preset, now)
				break
			}
		}
	case d == "vacuum" && strings.HasPrefix(what, "vacuum-select:") && slices.Contains(p.Controls, "routines"):
		s.setVacuumOption(i, raw, rev, p, what, now)
	case d == "vacuum" && strings.HasPrefix(what, "routine:") && slices.Contains(p.Controls, "routines"):
		s.runRoutine(i, raw, rev, p, strings.TrimPrefix(what, "routine:"), now)
	case strings.HasPrefix(what, "choice:") && slices.Contains(p.Controls, "stepper"):
		value := strings.TrimPrefix(what, "choice:")
		if value != p.Selected && p.hasChoice(value) && (d == "select" || d == "input_select") {
			call(d+".select_option", map[string]string{"option": value}, value)
		}
	case strings.HasPrefix(what, "mode:") && slices.Contains(p.Controls, "mode") && (d == "humidifier" || d == "water_heater"):
		m := strings.TrimPrefix(what, "mode:")
		if p.hasChoice(m) {
			if d == "humidifier" {
				call("humidifier.set_mode", map[string]string{"mode": m}, "")
			} else {
				call("water_heater.set_operation_mode", map[string]string{"operation_mode": m}, m)
			}
		}
	case (what == "down" || what == "up") && (slices.Contains(p.Controls, "stepper") || slices.Contains(p.Controls, "setpoint")):
		l := p.Level
		if l == nil {
			return true
		}
		step := l.Step
		if step <= 0 {
			step = 1
		}
		if what == "down" {
			step = -step
		}
		next := snap(l.Value+step, *l)
		if next != l.Value {
			s.setLevel(i, raw, t, rev, next, now)
		}
	case strings.HasPrefix(what, "activity:") && d == "remote" && slices.Contains(p.Controls, "activities"):
		value := strings.TrimPrefix(what, "activity:")
		if p.hasChoice(value) {
			call("remote.turn_on", map[string]string{"activity": value}, "")
		}
	case strings.HasPrefix(what, "command:") && d == "remote" && slices.Contains(p.Controls, "remote"):
		for _, k := range p.Commands {
			if what == k.ID {
				call("remote.send_command", map[string]string{"command": strings.TrimPrefix(what, "command:")}, "")
				break
			}
		}
	default:
		return false
	}
	return true
}

func (p Placed) validSlider(kind string) bool {
	if p.Level == nil || p.Level.Kind != kind {
		return false
	}
	if !p.NoInline {
		return true
	}
	for _, row := range p.Controls {
		switch row {
		case "brightness", "speed", "position", "slider":
			return true
		}
	}
	return false
}

// A tilt slider and a position slider can share a tile. Dispatch by the
// drawn slider kind, never by domain alone.
func Adjust(i int, entity, kind string, v float64) {
	if s := current.Load(); s != nil {
		s.adjust(i, entity, kind, v, time.Now())
	}
}
func (s *Screen) adjust(i int, entity, kind string, v float64, now time.Time) {
	raw, t, rev, ok := s.tile(i, entity, now)
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	p := describe(t, tileOptions(t), screenLang())
	if p.Passive {
		return
	}
	s.panelControls(&p, i, rev)
	if kind == "" {
		if p.Level != nil {
			kind = p.Level.Kind
		} else if domain(entity) == "media_player" {
			kind = "volume"
		}
	}
	switch {
	case kind == "tilt" && p.Tilt != nil && slices.Contains(p.Controls, "tilt"):
		v = snap(v, *p.Tilt)
		Call(entity, "cover.set_cover_tilt_position", map[string]any{"tilt_position": int(v)})
		s.hold(i, raw, rev, pending{state: t.State, level: &v, tilt: true}, now)
		return
	case kind == "volume" && domain(entity) == "media_player" && p.Volume >= 0 && slices.Contains(p.Controls, "volume"):
		v = min(100, max(0, v))
	case p.validSlider(kind):
		v = snap(v, *p.Level)
		if p.Fan != nil && slices.Contains(p.Controls, "fan-card") {
			v = math.Round(v)
			if v == 0 && p.Fan.Power != "fan:off" {
				return
			}
		}
	default:
		return
	}
	s.setLevel(i, raw, t, rev, v, now)
}

func withTilt(raw json.RawMessage, value float64) json.RawMessage {
	a := attrs(raw)
	a["current_tilt_position"] = value
	b, err := json.Marshal(a)
	if err != nil {
		return raw
	}
	return b
}
