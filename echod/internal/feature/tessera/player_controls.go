package tessera

import (
	"encoding/hex"
	"image/color"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// PlayerControls belongs to the exact state shown, never to a speaker
// group, a library entry or a player chosen separately by Music Assistant.
type PlayerControls struct {
	Scope                 uint64
	Seek, Step            bool
	TurnOn, TurnOff       bool
	Assumed               bool
	TilePower, TileVolume bool
	HasMute               bool
	Shuffle               bool
	HasShuffle            bool
	Repeat, Source        string
	Sources               []string
}

var playerFrames atomic.Uint64

func (t Tile) mediaFrame() uint64 {
	if domain(t.Entity) != "media_player" || len(t.A) == 0 {
		return 0
	}
	return playerFrames.Add(1)
}

// Ground colours supplied by Screen Manager. Only a complete pair of RGB
// values is meaningful. Pictures still travel through the existing proxy.
func playerTint(s string) [2]color.RGBA {
	var pair [2]color.RGBA
	if len(s) != 13 || s[6] != ',' {
		return pair
	}
	for i, value := range []string{s[:6], s[7:]} {
		b, err := hex.DecodeString(value)
		if err != nil {
			return [2]color.RGBA{}
		}
		pair[i] = color.RGBA{R: b[0], G: b[1], B: b[2], A: 255}
	}
	return pair
}

// The wire format has no separate identifier for a source. The sender
// clips a UTF-8 label to 48 bytes. Even 45 bytes may be a prefix when
// the next rune uses four bytes. Never send a guess or a shortened name.
func playerSources(x map[string]any) (string, []string) {
	current, _ := x["so"].(string)
	list, _ := x["sl"].([]any)
	names := playerNames(list)
	if len(names) < 2 || !slices.Contains(names, current) {
		return "", nil
	}
	return current, names
}

func playerNames(list []any) []string {
	if len(list) == 0 || len(list) > 16 {
		return nil
	}
	names := make([]string, 0, len(list))
	seen := make([]string, 0, len(list))
	for _, item := range list {
		name, ok := item.(string)
		if !ok || name == "" || len(name) > 44 || strings.Join(strings.Fields(name), " ") != name || !literalText(name) || strings.Contains(name, "://") {
			return nil
		}
		for _, r := range name {
			if !unicode.IsPrint(r) || r == utf8.RuneError {
				return nil
			}
		}
		canonical := norm.NFKC.String(name)
		for _, prior := range seen {
			if strings.EqualFold(canonical, prior) {
				return nil
			}
		}
		seen = append(seen, canonical)
		names = append(names, name)
	}
	return names
}

func (t Tile) playerEligible(o options) bool {
	return t.playerFrame != 0 && t.linked && t.grant != 0 && t.Slot != nil && validTileData(t) &&
		domain(t.Entity) == "media_player" && t.Entity != "media_player.all" && plan(t, o).detail &&
		!o.isPress(t) && !o.Ask && o.Guard == "" && len(o.Act) == 0 && o.Display != "watch" && o.Display != "favorite"
}

func (t Tile) playerControls(o options, a, x map[string]any) *PlayerControls {
	if t.following || !t.playerEligible(o) {
		return nil
	}
	// mf may contain historical features. Only current HA capabilities can
	// justify a command, and an omitted shuffle or repeat value is unknown.
	flags, ok := presetInt(a, "supported_features", 1, 1<<31-1)
	if !ok {
		return nil
	}
	const (
		seek         = 2
		mute         = 8
		turnOn       = 128
		turnOff      = 256
		step         = 1024
		selectSource = 2048
		shuffle      = 32768
		repeat       = 262144
	)
	c := &PlayerControls{Scope: t.playerFrame}
	switch t.State {
	case "playing", "paused":
		dur, hasDur := presetInt(x, "dur", 1, 10_000_000)
		_, hasPos := presetInt(x, "pos", 0, dur)
		c.Seek = flags&seek != 0 && hasDur && hasPos
		fallthrough
	case "idle":
		c.Step = flags&step != 0
		// The level is independent of mute. Require the current HA
		// boolean, even on a player that supports muting.
		_, known := a["is_volume_muted"].(bool)
		c.HasMute = known && flags&mute != 0
		if sh, ok := presetInt(x, "sh", 0, 1); ok && flags&shuffle != 0 {
			c.HasShuffle, c.Shuffle = true, sh == 1
		}
		if rp, _ := x["rp"].(string); flags&repeat != 0 && (rp == "off" || rp == "all" || rp == "one") {
			c.Repeat = rp
		}
	case "off", "standby", "on", "buffering": // power and source selection only
	default:
		return nil
	}
	// A player reporting an assumed state may need either explicit
	// direction. A malformed assumption must never become a toggle.
	raw, supplied := a["assumed_state"]
	if assumed, valid := raw.(bool); !supplied || valid {
		c.Assumed = assumed
		off := t.State == "off" || t.State == "standby"
		c.TurnOn = flags&turnOn != 0 && (off || assumed)
		c.TurnOff = flags&turnOff != 0 && (!off || assumed)
	}
	if flags&selectSource != 0 {
		if m := t.outputs; m != nil {
			c.Source, c.Sources = m.input, slices.Clone(m.inputs)
		} else {
			c.Source, c.Sources = playerSources(x)
		}
	}
	if !c.TurnOn && !c.TurnOff && !c.Seek && !c.Step && !c.HasMute && !c.HasShuffle && c.Repeat == "" && len(c.Sources) == 0 {
		return nil
	}
	// A detail grant alone does not place controls on the tile. Only
	// the selected rows (or a default full player) can host these keys.
	if o.Inline == "" || o.Inline == "auto" {
		switch o.Controls {
		case "volume", "volume_playback":
			c.TilePower, c.TileVolume = true, true
		case "playback":
			c.TilePower = true
		case "":
			if o.Size == "full" && (o.Display == "" || o.Display == "standard" || o.Display == "cover") {
				c.TilePower, c.TileVolume = true, true
			}
		}
	}
	return c
}

// PlayerControl accepts only the current player's specific commands.
// Recheck the complete frame, layout and manager grant even for the same
// entity: a single drag may span a change of track or input.
func PlayerControl(i int, entity, rev string, scope uint64, key string, value int) bool {
	s := current.Load()
	if s == nil || scope == 0 || PanelOpen() {
		return false
	}
	t, _, active, ok := s.tile(i, entity, time.Now())
	if !ok || active != rev || t.playerFrame != scope {
		return false
	}
	a, x := attrs(t.A), attrs(t.X)
	c := t.playerControls(tileOptions(t), a, x)
	if c == nil {
		return false
	}
	if action, inline := strings.CutPrefix(key, "tile:"); inline {
		// The direction of a tile key is fixed at draw time.
		if value != 0 {
			return false
		}
		switch action {
		case "turn_on", "turn_off":
			if !c.TilePower {
				return false
			}
		case "mute", "unmute", "volume_up", "volume_down":
			if !c.TileVolume {
				return false
			}
			if action == "mute" {
				value = 1
			} else if action == "unmute" {
				action = "mute"
			}
		default:
			return false
		}
		key = action
	}
	data := map[string]any{"entity_id": entity}
	var service string
	switch {
	case key == "turn_on" && c.TurnOn && value == 0:
		service = "media_player.turn_on"
	case key == "turn_off" && c.TurnOff && value == 0:
		service = "media_player.turn_off"
	case key == "seek" && c.Seek:
		dur, _ := presetInt(x, "dur", 1, 10_000_000)
		if value < 0 || value > dur {
			return false
		}
		service, data["seek_position"] = "media_player.media_seek", value
	case key == "source" && value >= 0 && value < len(c.Sources) && c.Sources[value] != c.Source:
		service, data["source"] = "media_player.select_source", c.Sources[value]
	case key == "shuffle" && c.HasShuffle:
		service, data["shuffle"] = "media_player.shuffle_set", !c.Shuffle
	case key == "repeat" && c.Repeat != "":
		service = "media_player.repeat_set"
		data["repeat"] = map[string]string{"off": "all", "all": "one", "one": "off"}[c.Repeat]
	case key == "mute" && c.HasMute && (value == 0 || value == 1):
		want := value == 1
		if a["is_volume_muted"] == want {
			return false
		}
		service, data["is_volume_muted"] = "media_player.volume_mute", want
	case key == "volume_up" && c.Step:
		service = "media_player.volume_up"
	case key == "volume_down" && c.Step:
		service = "media_player.volume_down"
	default:
		return false
	}
	latest, _, revision, ok := s.tile(i, entity, time.Now())
	if !ok || current.Load() != s || rev != revision || latest.playerFrame != scope || latest.grant != t.grant || PanelOpen() {
		return false
	}
	CallSecretReply("", service, data, "2025.12", func(error) {})
	return true
}
