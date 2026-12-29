package tessera

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

// A tap uses the meaning sent by the editor. A missing or unsupported explicit
// instruction must never fall through to a tile's normal power action.
type tapPlan struct {
	call                     component.Call
	detail, local, automatic bool
}

func (p tapPlan) active() bool { return p.detail || p.local || p.call.Service != "" }

// A blind toggle can turn a load on. Wait for power feedback before
// offering controls or accepting a press, including on the manager path.
// A never-run button or scene and a cover without position feedback can
// still be operated.
func (t Tile) cannotAct() bool {
	switch t.State {
	case "unavailable":
		return true
	case "", "unknown":
		switch domain(t.Entity) {
		case "light", "switch", "input_boolean", "fan", "automation", "humidifier", "siren":
			return true
		}
	}
	return false
}

func plan(t Tile, o options) tapPlan {
	d := domain(t.Entity)
	if !strings.HasPrefix(t.Entity, "plugin:") && !validTileEntity(t.Entity) {
		return tapPlan{}
	}
	switch {
	case t.Entity == "screen.clock" && t.State != "unavailable" && o.Tap == "none":
		// The built-in clock still offers its local page on a hold.
		// A regular tap stays silent and cannot start Assist.
		return tapPlan{local: true}
	case t.cannotAct(), o.Tap == "none":
		return tapPlan{}
	case d == "sun" && t.State != "above_horizon" && t.State != "below_horizon":
		return tapPlan{}
	case (d == "automation" || d == "script") && t.State != "on" && t.State != "off":
		return tapPlan{}
	case (d == "scene" || d == "button" || d == "input_button") && t.State == "":
		return tapPlan{}
	case len(o.ButtonTap) != 0 || t.Entity == "screen.button":
		return tapPlan{local: t.grant != 0 && (o.validPress(t, false) || o.validPress(t, true))}
	case t.Entity == "screen.clock" && (o.Tap == "" || o.Tap == "auto" || o.Tap == "detail"):
		return tapPlan{detail: true}
	case d == "media_player" && o.Display == "favorite" && o.Tap != "action":
		// The manager owns the playlist and speaker. Never toggle the current player.
		return tapPlan{local: t.grant != 0 && (o.Tap == "" || o.Tap == "auto")}
	case t.liveEnergy(o) != "":
		return tapPlan{detail: true}
	case t.following && (o.Tap == "action" || o.Tap == "toggle"):
		return tapPlan{}
	case o.Tap == "action":
		return tapPlan{call: tileAction(t, o)}
	case o.Tap == "run":
		if d == "automation" {
			return tapPlan{call: component.Call{Service: "automation.trigger"}}
		}
		return tapPlan{}
	case o.Tap == "detail":
		return tapPlan{detail: hasSheet(d) || d == "weather" || d == "calendar" || readable(t.Entity) || historyAllowed(t, o), local: d == "camera"}
	case o.Tap == "toggle":
		if canToggle(d) {
			return tapPlan{call: component.Call{Service: d + ".toggle"}}
		}
		return tapPlan{}
	case o.Tap != "" && o.Tap != "auto":
		return tapPlan{} // e.g. a tap handled by a plugin the screen doesn't run
	}

	if _, ok := PageOf(t.Entity); ok {
		return tapPlan{local: true}
	}
	if _, _, ok := pluginTile(t.Entity); ok {
		return tapPlan{local: true}
	}
	switch {
	case d == "camera" || t.Entity == "screen.settings":
		return tapPlan{local: true}
	case d == "weather" || d == "calendar" || d == "sun" || readable(t.Entity):
		return tapPlan{detail: true}
	case (d == "sensor" || d == "binary_sensor") && historyAllowed(t, o):
		return tapPlan{detail: true}
	case d == "person" && historyAllowed(t, o):
		return tapPlan{local: true} // a hold opens history; never replace a map tap
	case d == "select" || d == "input_select" || d == "input_number" || d == "number" || d == "humidifier" || d == "water_heater":
		return tapPlan{detail: true}
	// Automatic opens the card. A finger on a cover body must never
	// start a motor, nor may opening a player interrupt its music.
	case d == "remote" || d == "media_player" || d == "cover":
		return tapPlan{detail: true}
	case d == "climate" || d == "alarm_control_panel" || d == "vacuum":
		return tapPlan{detail: true}
	case d == "lock" && t.State == "locked" && o.Guard == lockOnly:
		return tapPlan{}
	}
	service, _ := tapService(t.Entity, t.State)
	return tapPlan{call: component.Call{Service: service}, automatic: true}
}

func canToggle(d string) bool {
	switch d {
	case "light", "switch", "input_boolean", "fan", "automation", "humidifier", "siren", "remote", "media_player", "cover", "climate", "script":
		return true
	}
	return false
}

// The options for Perform action follow Tessera core/actions.py. Only direct
// operations on this tile's own entity are accepted. In particular a tile is
// not a generic Home Assistant service proxy, and cannot supply a new target,
// a stored unlock code, or a template for Home Assistant to execute.
var tileActions = map[string]string{
	"automation.trigger":                "skip_condition",
	"automation.turn_on":                "",
	"automation.turn_off":               "stop_actions",
	"button.press":                      "",
	"input_button.press":                "",
	"scene.turn_on":                     "transition",
	"script.turn_on":                    "",
	"script.turn_off":                   "",
	"light.turn_on":                     "brightness brightness_pct color_temp_kelvin rgb_color hs_color xy_color effect transition flash",
	"light.turn_off":                    "transition flash",
	"fan.turn_on":                       "percentage preset_mode",
	"fan.turn_off":                      "",
	"fan.set_percentage":                "percentage",
	"fan.set_preset_mode":               "preset_mode",
	"fan.set_direction":                 "direction",
	"fan.oscillate":                     "oscillating",
	"remote.turn_on":                    "activity",
	"remote.turn_off":                   "",
	"remote.send_command":               "command device num_repeats delay_secs hold_secs",
	"switch.turn_on":                    "",
	"switch.turn_off":                   "",
	"input_boolean.turn_on":             "",
	"input_boolean.turn_off":            "",
	"input_number.set_value":            "value",
	"number.set_value":                  "value",
	"select.select_option":              "option",
	"input_select.select_option":        "option",
	"timer.start":                       "duration",
	"timer.pause":                       "",
	"timer.cancel":                      "",
	"timer.finish":                      "",
	"climate.turn_on":                   "",
	"climate.turn_off":                  "",
	"climate.set_temperature":           "temperature target_temp_low target_temp_high hvac_mode",
	"climate.set_hvac_mode":             "hvac_mode",
	"climate.set_preset_mode":           "preset_mode",
	"climate.set_fan_mode":              "fan_mode",
	"climate.set_swing_mode":            "swing_mode",
	"humidifier.turn_on":                "",
	"humidifier.turn_off":               "",
	"humidifier.set_humidity":           "humidity",
	"humidifier.set_mode":               "mode",
	"media_player.turn_on":              "",
	"media_player.turn_off":             "",
	"media_player.media_play_pause":     "",
	"media_player.media_play":           "",
	"media_player.media_pause":          "",
	"media_player.media_stop":           "",
	"media_player.media_previous_track": "",
	"media_player.media_next_track":     "",
	"media_player.volume_up":            "",
	"media_player.volume_down":          "",
	"media_player.volume_set":           "volume_level",
	"media_player.volume_mute":          "is_volume_muted",
	"media_player.select_source":        "source",
	"vacuum.start":                      "",
	"vacuum.stop":                       "",
	"vacuum.pause":                      "",
	"vacuum.return_to_base":             "",
	"vacuum.locate":                     "",
	"vacuum.set_fan_speed":              "fan_speed",
	"cover.open_cover":                  "",
	"cover.stop_cover":                  "",
	"cover.close_cover":                 "",
	"cover.set_cover_position":          "position",
	"cover.open_cover_tilt":             "",
	"cover.stop_cover_tilt":             "",
	"cover.close_cover_tilt":            "",
	"cover.set_cover_tilt_position":     "tilt_position",
	"lock.lock":                         "",
	"lock.unlock":                       "",
}

func tileAction(t Tile, o options) component.Call {
	var act struct {
		S    string
		D, T [][]string
	}
	if len(o.Act) == 0 || len(o.Act) > 800 {
		return component.Call{}
	}
	dec := json.NewDecoder(strings.NewReader(string(o.Act)))
	dec.DisallowUnknownFields()
	if dec.Decode(&act) != nil || len(act.D)+len(act.T) > 8 {
		return component.Call{}
	}
	d := domain(t.Entity)
	if !strings.HasPrefix(act.S, d+".") {
		return component.Call{}
	}
	switch act.S {
	case "input_number.increment", "input_number.decrement",
		"input_select.select_next", "input_select.select_previous", "input_select.select_first", "input_select.select_last",
		"select.select_next", "select.select_previous", "select.select_first", "select.select_last":
		// These actions need only the tile's target. Let HA use its current
		// step, limits and full option order, even when the list on the
		// wire is truncated. The screen waits for the resulting state.
		if o.Ask || o.isPress(t) || t.State == "" || t.State == "unknown" {
			return component.Call{}
		}
		if d == "input_number" {
			if value, err := strconv.ParseFloat(t.State, 64); err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
				return component.Call{}
			}
		}
		// The sender emits just {"s":...}. Match the complete shape so
		// duplicate, null or extra fields cannot be silently discarded.
		// In particular, omitting a requested cycle=false would wrap.
		var compact bytes.Buffer
		if json.Compact(&compact, o.Act) != nil || compact.String() != `{"s":"`+act.S+`"}` {
			return component.Call{}
		}
		return component.Call{Service: act.S, Secret: true}
	}
	fields, ok := tileActions[act.S]
	if !ok && !(act.S == d+".toggle" && canToggle(d)) {
		return component.Call{}
	}
	if act.S == "lock.unlock" && (o.Guard == lockOnly || t.State != "locked") {
		return component.Call{}
	}
	call := component.Call{Secret: true, Service: act.S, Data: map[string]string{}, Templates: map[string]string{}}
	for i, pairs := range [][][]string{act.D, act.T} {
		for _, pair := range pairs {
			if len(pair) != 2 {
				return component.Call{}
			}
			k, v := pair[0], pair[1]
			if k == "" || strings.ContainsAny(k, " \t\n\r") || !strings.Contains(" "+fields+" ", " "+k+" ") || len(v) > 400 {
				return component.Call{}
			}
			_, plain := call.Data[k]
			_, typed := call.Templates[k]
			if plain || typed {
				return component.Call{}
			}
			if i == 0 {
				if !literalText(v) {
					return component.Call{}
				}
				call.Data[k] = v
			} else {
				value, ok := typedLiteral(v)
				if !ok {
					return component.Call{}
				}
				call.Templates[k] = value
			}
		}
	}
	return call
}

func literalText(v string) bool {
	return !strings.Contains(v, "{{") && !strings.Contains(v, "{%") && !strings.Contains(v, "{#") && !strings.ContainsRune(v, 0)
}

// The manager encodes non-string data as a JSON string containing JSON.
// Parse *both* layers as data. Regenerate the constant from decoded values,
// rejecting arbitrary expressions, objects, null or nested lists.
func typedLiteral(v string) (string, bool) {
	const prefix, suffix = "{{ ", " | from_json }}"
	if !strings.HasPrefix(v, prefix) || !strings.HasSuffix(v, suffix) {
		return "", false
	}
	var raw string
	var value any
	if json.Unmarshal([]byte(v[len(prefix):len(v)-len(suffix)]), &raw) != nil ||
		json.Unmarshal([]byte(raw), &value) != nil {
		return "", false
	}
	switch x := value.(type) {
	case bool, float64:
	case []any:
		if len(x) > 32 {
			return "", false
		}
		for _, item := range x {
			switch f := item.(type) {
			case string:
				if !literalText(f) {
					return "", false
				}
			case float64:
			default:
				return "", false
			}
		}
	default:
		return "", false
	}
	b, err := json.Marshal(value)
	if err != nil {
		return "", false
	}
	quoted, _ := json.Marshal(string(b))
	return prefix + string(quoted) + suffix, true
}

// An entity ID names one target, never a comma-separated list.
func validTileEntity(entity string) bool {
	d, id, ok := strings.Cut(entity, ".")
	if !ok || d == "" || id == "" {
		return false
	}
	for _, part := range []string{d, id} {
		for _, c := range part {
			if c != '_' && !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') {
				return false
			}
		}
	}
	return true
}

// Touchable rechecks a drawn hit zone against the active revision, including
// a long press, a camera shortcut or a plugin handled by the display itself.
func Touchable(i int, entity, rev string) bool {
	s := current.Load()
	if s == nil {
		// A renderer preview can still navigate its local pages.
		_, ok := PageOf(entity)
		return ok
	}
	_, t, active, ok := s.tile(i, entity, time.Now())
	if !ok || active != rev {
		return false
	}
	o := tileOptions(t)
	p := plan(t, o)
	return p.active() || p.automatic || (t.grant != 0 && len(o.ButtonHold) != 0 && o.validPress(t, true))
}

// MediaKeys only routes playback keys that still belong to this player.
func MediaKeys(i int, entity, key string) bool {
	s := current.Load()
	if s == nil || domain(entity) != "media_player" {
		return false
	}
	_, t, _, ok := s.tile(i, entity, time.Now())
	if !ok {
		return false
	}
	p := describe(t, tileOptions(t), screenLang())
	return p.Media.Allows(key) && slices.Contains(p.Controls, "playback")
}

// CanHold prevents a native sheet from replacing an explicit hold intended
// for the screen manager.
func CanHold(i int, entity, rev string) bool {
	s := current.Load()
	if s == nil || !Touchable(i, entity, rev) {
		return false
	}
	_, t, active, ok := s.tile(i, entity, time.Now())
	return ok && active == rev && len(tileOptions(t).ButtonHold) == 0
}
