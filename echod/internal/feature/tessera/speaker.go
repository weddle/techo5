package tessera

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"
)

// A speaker is a manager choice, never a service destination. Only a
// fresh report for the same tile can supply an actionable name and level.
type SpeakerMenu struct {
	Scope uint64
	Title string
	Rows  []Speaker
}

type Speaker struct {
	Name   string
	Active bool
	Change SpeakerAction
	Level  int // -1 if no volume control is reported
}

type SpeakerAction uint8

const (
	SpeakerPick SpeakerAction = iota + 1
	SpeakerJoin
	SpeakerLeave
	SpeakerVolume
)

type playerOutputs struct {
	title, input string
	rows         []Speaker
	inputs       []string
}

// A group report replaces both legacy source fields. Keep all secondary
// names off the serializable tile, even if the packet is unusable. A
// partial update cannot restore direct control of a followed player.
func (t *Tile) takeOutputs(linked bool) {
	if domain(t.Entity) != "media_player" {
		return
	}
	t.outputs = nil
	if t.playerFrame != 0 {
		t.following = false
	}
	var x map[string]json.RawMessage
	if json.Unmarshal(t.X, &x) != nil || x["sf"] == nil && x["sv"] == nil && x["in"] == nil && x["ic"] == nil && x["ct"] == nil {
		return
	}
	t.following = t.following || x["ct"] != nil
	if linked && t.playerFrame != 0 && t.linked && t.Slot != nil {
		t.outputs = readOutputs(x, t.Entity)
		if t.outputs == nil {
			t.playerFrame = 0
		}
	}
	for _, key := range []string{"so", "sl", "sf", "sv", "in", "ic", "ct"} {
		delete(x, key)
	}
	t.X, _ = json.Marshal(x)
}

func readOutputs(x map[string]json.RawMessage, entity string) *playerOutputs {
	m := &playerOutputs{}
	if raw := x["ct"]; raw != nil {
		var target string
		if json.Unmarshal(raw, &target) != nil || !validTileEntity(target) || domain(target) != "media_player" || target == entity || target == "media_player.all" {
			return nil
		}
	}
	if raw := x["so"]; raw != nil {
		var caption string
		if json.Unmarshal(raw, &caption) == nil && len(caption) <= 48 && literalText(caption) && !strings.Contains(caption, "://") && strings.IndexFunc(caption, func(r rune) bool { return !unicode.IsPrint(r) }) < 0 {
			m.title = caption
		}
	}
	if x["in"] != nil || x["ic"] != nil {
		var inputs []any
		if json.Unmarshal(x["in"], &inputs) != nil || len(inputs) < 1 || len(inputs) > 16 {
			return nil
		}
		m.inputs = playerNames(inputs)
		invalid := x["ic"] != nil && (json.Unmarshal(x["ic"], &m.input) != nil || !slices.Contains(m.inputs, m.input))
		if invalid || len(m.inputs) == 1 && m.inputs[0] == m.input {
			m.inputs, m.input = nil, ""
		}
	}
	if x["sl"] == nil && x["sf"] == nil && x["sv"] == nil {
		return m
	}
	var list []any
	var flags, levels []*int
	if json.Unmarshal(x["sl"], &list) != nil || len(list) < 1 || len(list) > 16 ||
		json.Unmarshal(x["sf"], &flags) != nil || len(flags) != len(list) ||
		x["sv"] != nil && (json.Unmarshal(x["sv"], &levels) != nil || len(levels) != len(list)) {
		return nil
	}
	// Bit 0 marks a selected destination. Bit 1 allows grouping.
	// A selected standalone output cannot leave a group of one.
	active := 0
	for _, f := range flags {
		if f == nil || *f < 0 || *f > 3 {
			return nil
		}
		if *f == 3 {
			active++
		}
	}
	for i, name := range playerNames(list) {
		bits := *flags[i]
		row := Speaker{Name: name, Active: bits&1 != 0, Level: -1}
		if levels != nil {
			if levels[i] == nil || *levels[i] < -1 || *levels[i] > 100 || !row.Active && *levels[i] >= 0 {
				return nil
			}
			row.Level = *levels[i]
		}
		switch {
		case bits == 0:
			row.Change = SpeakerPick
		case bits == 2:
			row.Change = SpeakerJoin
		case bits == 3 && active > 1:
			row.Change = SpeakerLeave
		}
		m.rows = append(m.rows, row)
	}
	return m
}

func (t Tile) speakerMenu(o options) *SpeakerMenu {
	m := t.outputs
	if m == nil || len(m.rows) == 0 && m.title == "" || !t.playerEligible(o) {
		return nil
	}
	switch t.State {
	case "playing", "paused", "idle", "buffering", "on", "standby", "off":
		return &SpeakerMenu{Scope: t.playerFrame, Title: m.title, Rows: slices.Clone(m.rows)}
	}
	return nil
}
