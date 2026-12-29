package tessera

import (
	"fmt"
	"slices"
	"time"
)

// A cleaning mode or water setting is one of the device's own selects,
// never a service, template or entity supplied by the touch handler.
type VacuumSetting struct {
	Key, Label, Icon string
	Active           bool
	entity, option   string
}

// A mode can restrict the robot's own suction controls even when the
// linked selects aren't editable. Validate it independently of that grant.
type vacuumSelect struct {
	entity, state, label string
	role                 byte
	choices              []VacuumSetting
}

// The manager sends at most six translated choices per select and an
// ordered role string for modes (v vacuum, m mop, b both, a automatic).
func readVacuumSelect(value any, mode bool) (vacuumSelect, bool) {
	row, _ := value.(map[string]any)
	s := vacuumSelect{entity: str(row, "e"), state: str(row, "s")}
	options, _ := row["o"].([]any)
	labels, _ := row["l"].([]any)
	roles := str(row, "r")
	if domain(s.entity) != "select" || !validTileEntity(s.entity) || len(options) < 1 || len(options) > 6 ||
		len(options) != len(labels) || mode && len(roles) != len(options) {
		return vacuumSelect{}, false
	}
	s.choices = make([]VacuumSetting, 0, len(options))
	for i, item := range options {
		option, valid := presetWord(item)
		label, ok := presetWord(labels[i])
		if !valid || !ok || slices.Contains(options[:i], item) || mode && !slices.Contains([]byte("vmba"), roles[i]) {
			return vacuumSelect{}, false
		}
		if s.state == option {
			s.label = label
			if mode {
				s.role = roles[i]
			}
		}
		s.choices = append(s.choices, VacuumSetting{Label: label, Active: s.state == option, entity: s.entity, option: option})
	}
	return s, s.label != ""
}

func vacuumSettings(t Tile, x map[string]any) []VacuumSetting {
	var settings []VacuumSetting
	var modeEntity string
	for _, kind := range []string{"mode", "water"} {
		value, exists := x[kind]
		if !exists {
			continue
		}
		row, ok := readVacuumSelect(value, kind == "mode")
		if !ok || row.entity == modeEntity {
			return settings
		}
		icon := "water-outline"
		if kind == "mode" {
			modeEntity, icon = row.entity, "robot-vacuum"
		}
		for _, choice := range row.choices {
			choice.Key = fmt.Sprintf("vacuum-select:%d:%s:%s:%q:%q:%q", t.grant, kind, row.entity, row.state, choice.option, choice.Label)
			choice.Icon = icon
			settings = append(settings, choice)
		}
		if row.role == 'v' || row.role == 'a' {
			break // no water setting for vacuum-only and automatic modes
		}
	}
	return settings
}

// Suppress both possible speed lists. Otherwise the sheet can fall back
// to the older fan_speed_list even after the fan row has disappeared.
func clearVacuumSpeeds(a map[string]any) {
	delete(a, "fan_speed_list")
	delete(a, "techo5_fan_speeds")
	delete(a, "techo5_fan_words")
}

func vacuumSuction(x, a map[string]any) {
	delete(a, "techo5_vacuum_mode")
	delete(a, "techo5_vacuum_auto")
	delete(a, "techo5_fan_speeds")
	delete(a, "techo5_fan_words")
	fan, _ := x["fan"].(map[string]any)
	speeds, _ := fan["o"].([]any)
	if value, present := x["mode"]; present {
		mode, ok := readVacuumSelect(value, true)
		if ok {
			a["techo5_vacuum_mode"] = mode.label
			// Describe both automatic adjustments only for a robot that
			// actually reports both. Do not expose either select here.
			if mode.role == 'a' && len(speeds) > 0 {
				water, valid := readVacuumSelect(x["water"], false)
				a["techo5_vacuum_auto"] = valid && water.entity != mode.entity && slices.ContainsFunc(speeds, func(v any) bool {
					_, named := presetWord(v)
					return named
				})
			}
		}
		if !ok || mode.role != 'v' && mode.role != 'b' {
			clearVacuumSpeeds(a)
			return
		}
	}
	if len(speeds) > 0 {
		a["techo5_fan_speeds"] = speeds
		if labels, ok := fan["l"].([]any); ok {
			a["techo5_fan_words"] = labels
		}
	}
}

func (s *Screen) setVacuumOption(i int, raw Tile, rev string, p Placed, key string, now time.Time) {
	for _, setting := range p.VacuumSettings {
		if setting.Key != key {
			continue
		}
		if setting.Active {
			s.drop(i)
			return
		}
		if !s.sure(i, raw, rev, "press:"+key, now) {
			return
		}
		t, _, active, ok := s.tile(i, raw.Entity, time.Now())
		if !ok || active != rev || t.grant == 0 || t.grant != raw.grant || !t.linked || t.State != raw.State || string(t.O) != string(raw.O) || string(t.X) != string(raw.X) {
			return
		}
		CallSecret(setting.entity, "select.select_option", map[string]any{"option": setting.option})
		return
	}
}
