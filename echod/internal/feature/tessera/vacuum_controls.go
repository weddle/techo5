package tessera

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// The existing vacuum capabilities include vc.rooms and vc.rt. Keep the native
// ordered room picker and expose routines only for current, linked buttons.
// A routine presses the robot's device button once; it is never a service or
// arbitrary entity supplied by a tap.
func (p *Placed) vacuumLinks(t Tile, o options, a map[string]any) {
	x := attrs(t.X)
	vc, _ := x["vc"].(map[string]any)
	switch o.Controls {
	case "map", "rooms", "routines", "map_rooms", "floor", "floor_wood":
		p.robotTile(t, o, a, x, vc)
	}
	if p.Passive {
		return
	}
	rooms, _ := vc["rooms"].([]any)
	flags, _, _ := VacuumTransport(t.State, a)
	canPick := len(rooms) > 0 && flags&16384 != 0 && (t.State == "idle" || t.State == "docked")
	if t.grant != 0 && t.linked && (t.State == "idle" || t.State == "docked") {
		p.VacuumSettings = vacuumSettings(t, x)
		list, _ := vc["rt"].([]any)
		seen := map[string]bool{}
		for _, item := range list {
			row, _ := item.([]any)
			if len(row) != 2 {
				continue
			}
			id, _ := row[0].(string)
			name, ok := presetWord(row[1])
			if !ok || !validTileEntity(id) || domain(id) != "button" || seen[id] {
				continue
			}
			seen[id] = true
			// Include the name as well as the target and generation. A renamed
			// routine under a finger needs a new confirmation.
			p.Choices = append(p.Choices, Choice{Value: strconv.FormatUint(t.grant, 10) + ":" + id + ":" + name, Label: name})
			if len(p.Choices) >= 24 {
				break
			}
		}
	}
	if !canPick && len(p.Choices) == 0 && len(p.VacuumSettings) == 0 {
		return
	}
	if !slices.Contains(p.Controls, "buttons") {
		p.Controls = append(p.Controls, "buttons")
	}
	if canPick {
		p.addKey("buttons", "vacuum-rooms", "floor-plan", "", "", false)
	}
	if len(p.Choices) > 0 || len(p.VacuumSettings) > 0 {
		p.linkGrant = t.grant
		icon := "format-list-bulleted"
		if len(p.VacuumSettings) > 0 {
			icon = "tune"
		}
		p.addKey("buttons", "vacuum-routines", icon, "", "", false)
	}
}

func (s *Screen) runRoutine(i int, raw Tile, rev string, p Placed, target string, now time.Time) {
	if !p.hasChoice(target) || !s.sure(i, raw, rev, "press:routine:"+target, now) {
		return
	}
	_, t, active, ok := s.tile(i, raw.Entity, time.Now())
	if !ok || active != rev || t.grant == 0 || !t.linked || t.grant != raw.grant || t.State != raw.State || string(t.O) != string(raw.O) || string(t.X) != string(raw.X) {
		return
	}
	_, rest, _ := strings.Cut(target, ":")
	button, _, ok := strings.Cut(rest, ":")
	if ok && domain(button) == "button" && validTileEntity(button) {
		CallSecret(button, "button.press", nil)
	}
}
