package tessera

import "time"

// Panel is a focused view of one tile. It is local, never serialized, and
// rebuilt from current values on every redraw.
type Panel struct {
	Tile             Placed
	Page             int
	CanEdit, CanTick bool
	Editor           *Editor
}

type panelRef struct {
	index       int
	entity, rev string
	page        int
	grant       uint64
	draft       *draft
}

func panelRows(p Placed) []string {
	if p.Passive {
		return nil
	}
	if readable(p.Entity) {
		return []string{"document"}
	}
	switch domain(p.Entity) {
	case "select", "input_select":
		if len(p.Choices) > 0 {
			return []string{"stepper"}
		}
	case "number", "input_number":
		if p.Level != nil {
			return []string{"stepper", "slider"}
		}
	case "light":
		if len(p.Presets) > 0 {
			return []string{"brightness", "presets", "toggle"}
		}
		if p.Level != nil {
			return []string{"brightness", "toggle"}
		}
	case "vacuum":
		if len(p.Choices) > 0 || len(p.VacuumSettings) > 0 {
			return []string{"routines"}
		}
	case "timer":
		if len(p.Keys["buttons"]) > 0 {
			return []string{"buttons"}
		}
	case "remote":
		return []string{"toggle", "activities", "remote"}
	case "cover":
		if len(p.Keys["buttons"])+len(p.Keys["tilt"]) == 0 && p.Level == nil && p.Tilt == nil {
			return nil
		}
		return []string{"buttons", "position", "tilt", "tilt-buttons"}
	case "humidifier":
		return []string{"toggle", "setpoint", "slider", "mode"}
	case "water_heater":
		return []string{"setpoint", "mode"}
	}
	return nil
}

func PanelOpen() bool {
	s := current.Load()
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.panel != nil
}

// OpenPanel is called only for a detail or a long press that didn't already
// open one of the dashboard's own color, fan, climate, media or alarm sheets.
func OpenPanel(i int, entity, rev string) bool {
	s := current.Load()
	if s == nil {
		return false
	}
	_, t, active, ok := s.tile(i, entity, time.Now())
	if !ok || active != rev {
		return false
	}
	p := describe(t, tileOptions(t), screenLang())
	if len(panelRows(p)) == 0 {
		return false
	}
	s.mu.Lock()
	if s.held[i].confirm || len(s.held[i].rooms) > 0 {
		delete(s.held, i)
	}
	s.panel = &panelRef{index: i, entity: entity, rev: rev, grant: p.linkGrant}
	s.mu.Unlock()
	Changed.Emit(struct{}{})
	return true
}

func (s *Screen) panelControls(p *Placed, i int, rev string) bool {
	s.mu.Lock()
	ref := s.panel
	s.mu.Unlock()
	if ref == nil {
		return false
	}
	if ref.index != i || ref.entity != p.Entity || ref.rev != rev || ref.grant != p.linkGrant {
		p.Controls = nil
		p.Level = nil
		return false
	}
	p.Controls = panelRows(*p)
	return true
}

func (s *Screen) panelView(v *View) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ref := s.panel
	if ref == nil {
		return
	}
	if ref.rev == v.Rev {
		for _, page := range v.Pages {
			for _, p := range page.Tiles {
				if p.I == ref.index && p.Entity == ref.entity && ref.grant == p.linkGrant {
					p.Controls = panelRows(p)
					if len(p.Controls) > 0 {
						if p.linkGrant != 0 && domain(p.Entity) == "todo" && p.Face != nil {
							p.input = p.Face.Document.todoInput()
						}
						v.Panel = &Panel{Tile: p, Page: ref.page, CanEdit: p.input.max > 0, CanTick: p.input.tick}
						if d := ref.draft; d != nil {
							if d.rules == p.input && d.original == p.State {
								copy := d.Editor
								v.Panel.Editor = &copy
							} else {
								ref.draft = nil
							}
						}
						return
					}
				}
			}
		}
	}
	s.panel = nil
}

// PanelNav changes only screen-local state. It never dispatches to HA.
func PanelNav(i int, entity, rev, what string) {
	s := current.Load()
	if s == nil {
		return
	}
	s.mu.Lock()
	if p := s.panel; p != nil && p.index == i && p.entity == entity && p.rev == rev {
		switch what {
		case "panel-close":
			if s.held[i].confirm {
				delete(s.held, i)
			}
			s.panel = nil
		case "panel-prev":
			if s.held[i].confirm {
				delete(s.held, i)
			}
			p.page = max(p.page-1, 0)
		case "panel-next":
			if s.held[i].confirm {
				delete(s.held, i)
			}
			p.page++
		}
	}
	s.mu.Unlock()
	Changed.Emit(struct{}{})
}
