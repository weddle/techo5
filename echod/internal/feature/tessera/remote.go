package tessera

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// x.keys is a positional wire format with eleven slots. The supplied
// spelling is what HA accepts. Require it to describe this key, without
// inferring a platform, filling holes or accepting arbitrary commands.
var remoteSlots = [...]struct {
	icon  string
	names []string
}{
	{"chevron-up", []string{"up", "UP", "Up", "DPAD_UP"}},
	{"chevron-down", []string{"down", "DOWN", "Down", "DPAD_DOWN"}},
	{"chevron-left", []string{"left", "LEFT", "Left", "DPAD_LEFT"}},
	{"chevron-right", []string{"right", "RIGHT", "Right", "DPAD_RIGHT"}},
	{"check", []string{"select", "ok", "OK", "A", "enter", "ENTER", "CENTER", "DPAD_CENTER"}},
	{"arrow-left", []string{"back", "BACK", "backup", "menu", "cancel", "RETURN_KEY", "B"}},
	{"home", []string{"home", "HOME", "HOME_MENU", "menu", "smartcast", "Nexus", "go_movie_covers"}},
	{"play-pause", []string{"play", "PLAY", "Play", "play_pause", "MEDIA_PLAY_PAUSE"}},
	{"volume-plus", []string{"volume_up", "VOLUME_UP", "vol_up"}},
	{"volume-minus", []string{"volume_down", "VOLUME_DOWN", "vol_down"}},
	{"volume-mute", []string{"MUTE", "MUTE_TOGGLE", "mute_toggle", "volume_mute"}},
}

func remoteCommands(raw any) []ControlKey {
	list, _ := raw.([]any)
	if len(list) != len(remoteSlots) {
		return nil
	}
	var result []ControlKey
	for i, raw := range list {
		command, _ := raw.(string)
		if !slices.Contains(remoteSlots[i].names, command) {
			if i < 5 {
				return nil // incomplete directional pad
			}
			continue
		}
		result = append(result, ControlKey{ID: "command:" + command, Icon: remoteSlots[i].icon, Position: i})
	}
	return result
}

func (p *Placed) remoteData(t Tile, a map[string]any) {
	p.Selected = ""
	if t.State == "on" {
		p.Selected = str(a, "current_activity")
	}
	p.Commands = remoteCommands(attrs(t.X)["keys"])
	if n, ok := presetInt(a, "supported_features", 0, 1<<24); ok && n&remoteActivity != 0 && len(p.Commands) == 0 {
		p.Choices = exactChoices(a["activity_list"], nil, 8)
	}
}

// These actions only exist on a focused remote. The controls from the
// current packet are checked again even on the second press of a held key.
func (s *Screen) remoteControl(i int, raw Tile, rev string, p Placed, what string, now time.Time) {
	if value, ok := strings.CutPrefix(what, "activity:"); ok {
		if slices.Contains(p.Controls, "activities") && p.hasChoice(value) && value != p.Selected {
			CallSecret(p.Entity, "remote.turn_on", map[string]any{"activity": value})
			s.hold(i, raw, rev, pending{state: "on", activity: value}, now)
		}
		return
	}
	if slices.Contains(p.Controls, "remote") {
		for _, k := range p.Commands {
			if k.ID == what {
				CallSecret(p.Entity, "remote.send_command", map[string]any{"command": strings.TrimPrefix(what, "command:")})
				return
			}
		}
	}
}

func withActivity(raw json.RawMessage, value string) json.RawMessage {
	a := attrs(raw)
	a["current_activity"] = value
	if b, err := json.Marshal(a); err == nil {
		return b
	}
	return raw
}
