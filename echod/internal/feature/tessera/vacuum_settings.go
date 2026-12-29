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

// The manager sends at most six translated choices per select and an
// ordered role string for modes (v vacuum, m mop, b both, a automatic).
func vacuumSettings(t Tile, x map[string]any) []VacuumSetting {
	var settings []VacuumSetting
	var modeEntity string
	for _, kind := range []string{"mode", "water"} {
		value, exists := x[kind]
		if !exists {
			continue
		}
		row, _ := value.(map[string]any)
		e, state := str(row, "e"), str(row, "s")
		options, _ := row["o"].([]any)
		labels, _ := row["l"].([]any)
		if domain(e) != "select" || !validTileEntity(e) || e == modeEntity || len(options) < 1 || len(options) > 6 || len(options) != len(labels) {
			return settings
		}
		roles, icon := str(row, "r"), "water-outline"
		if kind == "mode" {
			modeEntity, icon = e, "robot-vacuum"
			if len(roles) != len(options) {
				return nil
			}
		}
		active := -1
		var next []VacuumSetting
		for i, item := range options {
			option, valid := presetWord(item)
			label, ok := presetWord(labels[i])
			if !valid || !ok || slices.Contains(options[:i], item) || kind == "mode" && !slices.Contains([]byte("vmba"), roles[i]) {
				return settings
			}
			if state == option {
				active = i
			}
			key := fmt.Sprintf("vacuum-select:%d:%s:%s:%q:%q:%q", t.grant, kind, e, state, option, label)
			next = append(next, VacuumSetting{Key: key, Label: label, Icon: icon, Active: state == option, entity: e, option: option})
		}
		if active < 0 {
			return settings
		}
		settings = append(settings, next...)
		if kind == "mode" && (roles[active] == 'v' || roles[active] == 'a') {
			break // no water setting for vacuum-only and automatic modes
		}
	}
	return settings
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
