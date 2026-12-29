package tessera

import (
	"strings"
	"time"
)

// Panel is a focused view of one tile. It is local, never serialized, and
// rebuilt from current values on every redraw.
type Panel struct {
	Tile             Placed
	Mode             string
	Calendar         CalendarCursor
	Page             int
	CanEdit, CanTick bool
	Editor           *Editor
	Task             *TaskOption `json:"-"`
	History          *History    `json:"-"`
	HistorySwitch    string      `json:"-"`
	Covers           *CoverPage  `json:"-"`
	Energy           *EnergyView `json:"-"`
	Reading          *BarItem    `json:"-"`
	// Only option pickers use Page as an offset from the opening
	// selection. The painter knows how many choices fit on this display.
	ChoiceStart int `json:"-"`
}

type panelRef struct {
	opening     *byte // stable for touches across redraws, new on reopening
	bar         *BarLink
	index       int
	entity, rev string
	page        int
	choiceStart int
	mode        string
	calendar    CalendarCursor
	event       *eventRequest
	grant       uint64
	draft       *draft
	task        *TaskOption
	energy      *energyPanel
	view        uint32
	asked       time.Time
	history     *History
	cover       coverCursor
}

// LockInfo identifies an already enabled lock tile. Its status panel never
// offers a service key, even if the lock advertises a latch or keypad.
func (p Placed) LockInfo() bool {
	return !p.Gone && !p.Passive && domain(p.Entity) == "lock"
}

func panelRows(p Placed) []string {
	if p.Passive {
		return nil
	}
	if p.LockInfo() {
		return []string{"lock-status"}
	}
	if p.Entity == "screen.clock" {
		return []string{"clock"}
	}
	if p.Run != nil {
		return []string{"run-card"}
	}
	if p.energy != "" {
		return []string{"energy"}
	}
	if readable(p.Entity) {
		return []string{"document"}
	}
	switch domain(p.Entity) {
	case "calendar":
		if p.Face != nil && p.Face.Agenda != nil {
			return []string{"calendar"}
		}
	case "sun":
		return []string{"sun"}
	case "weather":
		return []string{"weather"}
	case "climate", "water_heater", "humidifier":
		if p.Comfort != nil {
			if domain(p.Entity) == "humidifier" {
				return []string{"comfort-card", "slider"}
			}
			return []string{"comfort-card"}
		}
	case "fan":
		if p.Fan != nil {
			return []string{"fan-card", "slider"}
		}
	case "sensor", "binary_sensor", "switch", "input_boolean", "person":
		if p.linkGrant != 0 {
			return []string{"history"}
		}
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
		if p.group == nil && len(p.Keys["buttons"])+len(p.Keys["tilt"]) == 0 && p.Level == nil && p.Tilt == nil {
			if p.Detail && p.Display != "watch" && p.CoverInfo != nil {
				return []string{"cover-status"}
			}
			return nil
		}
		return []string{"buttons", "position", "tilt", "tilt-buttons"}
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
// open one of the dashboard's own color, media or alarm sheets.
func OpenPanel(i int, entity, rev string) bool {
	s := current.Load()
	if s == nil {
		return false
	}
	_, t, active, ok := s.tile(i, entity, time.Now())
	if !ok || active != rev {
		return false
	}
	o := tileOptions(t)
	p := describe(t, o, screenLang())
	if domain(entity) == "calendar" && !p.Passive {
		p.Face = faceOf(t, o)
	}
	if p.energy != "" {
		return OpenEnergy(i, entity, rev, p.linkGrant, "")
	}
	if len(panelRows(p)) == 0 {
		return false
	}
	s.mu.Lock()
	s.clearConfirmationsLocked()
	if len(s.held[i].rooms) > 0 {
		delete(s.held, i)
	}
	s.panel = &panelRef{index: i, entity: entity, rev: rev, grant: p.linkGrant}
	// Record the index once. A new state may move the tick while the
	// panel is open, but it must not move the keys to another page.
	if d := domain(entity); d == "select" || d == "input_select" {
		for j, choice := range p.Choices {
			if choice.Value == p.Selected {
				s.panel.choiceStart = j
				break
			}
		}
	}
	if p.Comfort != nil && p.Comfort.High != nil && s.highSelected(i, entity, rev) {
		s.panel.mode = "high"
	}
	if p.group != nil {
		s.panel.cover = coverCursor{scope: coverScopes.Add(1), token: p.group.token}
	}
	if p.Face != nil && p.Face.Agenda != nil {
		s.panel.mode = p.Face.Agenda.Settings.StartView
	}
	if p.Weather != nil && o.Display == "hourly" {
		s.panel.mode = "hours"
	}
	s.mu.Unlock()
	if historyAllowed(t, o) {
		hours := 24
		if o.HistoryHours == 1 {
			hours = 1
		}
		s.requestHistory(i, entity, rev, hours)
	}
	Changed.Emit(struct{}{})
	return true
}

func (s *Screen) panelControls(p *Placed, i int, rev string) bool {
	s.mu.Lock()
	ref := s.panel
	inGroup := ref != nil && ref.cover.member != 0
	high := ref != nil && ref.mode == "high"
	s.mu.Unlock()
	if inGroup {
		// A touch on the parent must not survive opening a member.
		p.Controls, p.Keys, p.Level, p.Tilt = nil, nil, nil, nil
		return false
	}
	if ref == nil {
		return false
	}
	if ref.index != i || ref.entity != p.Entity || ref.rev != rev || ref.grant != p.linkGrant {
		p.Controls = nil
		p.Level = nil
		return false
	}
	p.Controls = panelRows(*p)
	if p.Comfort != nil && p.Comfort.Range != nil {
		p.Comfort.Range.Cooling = high
	}
	return true
}

func (s *Screen) panelViewLocked(v *View, now time.Time, feed readingFeed) {
	if len(s.tasks) > 0 {
		s.taskView(v, now)
	}
	ref := s.panel
	if ref == nil {
		return
	}
	if ref.bar != nil {
		if !ref.bar.show(v) {
			s.panel = nil
		}
		return
	}
	if ref.rev == v.Rev {
		for _, page := range v.Pages {
			for _, p := range page.Tiles {
				if p.I == ref.index && p.Entity == ref.entity && ref.grant == p.linkGrant {
					p.input = p.input.onFeed(feed)
					p.Controls = panelRows(p)
					if len(p.Controls) > 0 {
						if p.linkGrant != 0 && domain(p.Entity) == "todo" && p.Face != nil {
							p.input = p.Face.Document.todoInput()
						}
						v.Panel = &Panel{Tile: p, Page: ref.page, ChoiceStart: ref.choiceStart, Mode: ref.mode, Calendar: ref.calendar, CanEdit: p.input.max > 0, CanTick: p.input.tick}
						ref.showEvent(v.Panel, now)
						if !ref.cover.show(v.Panel) {
							v.Panel, s.panel = nil, nil
							return
						}
						if card := ref.energy; card != nil {
							if card.root != p.energy {
								v.Panel, s.panel = nil, nil
								return
							}
							copy := card.EnergyView
							if !v.FeedStale {
								copy.Equipment = card.equipment(now)
							}
							v.Panel.Energy = &copy
						} else if p.energy != "" {
							v.Panel, s.panel = nil, nil
							return
						}
						if h := ref.history; h != nil {
							if h.Loading && now.Sub(ref.asked) >= historyTimeout {
								ref.history = &History{Hours: h.Hours, TimedOut: true}
							}
							v.Panel.History = ref.history
							if key := p.historySwitch; key != nil && !v.FeedStale && !p.Feedback.provisional() {
								v.Panel.HistorySwitch = key.ID
							}
						}
						if ref.task != nil {
							if p.Face == nil || !ref.sameTask(p.Face.Document) {
								ref.task, ref.draft = nil, nil
							} else if ref.draft == nil {
								offer := *ref.task
								v.Panel.Task = &offer
							} else {
								p.input = taskTitleRules()
							}
						}
						if d := ref.draft; d != nil {
							if d.fits(p) {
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

// PanelNav navigates locally. History, energy and a compact calendar event
// can request additional data from the opted-in manager.
func PanelNav(i int, entity, rev, what string) {
	s := current.Load()
	if s == nil {
		return
	}
	if strings.HasPrefix(what, "panel-energy:") {
		s.navigateEnergy(i, entity, rev, what)
		return
	}
	switch what {
	case "panel-history-1":
		s.requestHistory(i, entity, rev, 1)
		return
	case "panel-history-24":
		s.requestHistory(i, entity, rev, 24)
		return
	case "panel-history-168":
		s.requestHistory(i, entity, rev, 168)
		return
	}
	var selected *panelRef
	s.mu.Lock()
	if p := s.panel; p != nil && p.index == i && p.entity == entity && p.rev == rev {
		if domain(entity) == "todo" && (p.task != nil || p.draft != nil) {
			// A nested keyboard or action sheet owns Back and all taps.
			if what == "panel-close" {
				p.task, p.draft = nil, nil
			}
			s.mu.Unlock()
			Changed.Emit(struct{}{})
			return
		}
		switch what {
		case "panel-low", "panel-high":
			if domain(entity) == "climate" {
				p.mode = what[len("panel-"):]
				s.selectHigh(i, entity, rev, p.mode == "high")
			}
		case "panel-weather-days", "panel-weather-hours":
			if domain(entity) == "weather" {
				p.mode, p.page = what[len("panel-weather-"):], 0
			}
		case "panel-close":
			if s.held[i].confirm {
				delete(s.held, i)
			}
			s.panel = nil
		case "panel-prev":
			if s.held[i].confirm {
				delete(s.held, i)
			}
			p.page = max(p.page-1, -p.choiceStart)
		case "panel-next":
			if s.held[i].confirm {
				delete(s.held, i)
			}
			p.page++
		default:
			if domain(entity) == "calendar" {
				p.calendarNav(what)
				if p.calendar.Event != "" && p.calendar.Event == what {
					selected = p
				}
			}
		}
	}
	s.mu.Unlock()
	if selected != nil {
		s.requestEvent(selected, what)
	}
	Changed.Emit(struct{}{})
}
