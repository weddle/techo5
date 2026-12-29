package tessera

import (
	"encoding/json"
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"
)

// The feed is a bounded snapshot. A date without data outside First..Last
// is not an empty day. A single later event may follow the supplied range.
type Agenda struct {
	Year, Month, Day int
	Events           []Event
	More             int
	Compact          bool
	Incomplete       bool // never report a free room from omitted or invalid rows
	Offline          bool // this view lost its live feed, including while the panel is open
	First, Last      int
	Sources          []CalendarSource
	GridOffset       int
	Grid             []uint8
	Settings         struct {
		Style       string `json:"style"`
		Soon        int    `json:"soon"`
		StartView   string `json:"start_view"`
		WeekStart   string `json:"week_start"`
		Hours       [2]int `json:"hours"`
		WeekNumbers bool   `json:"week_numbers"`
	}
}

type CalendarSource struct {
	Name  string
	Color color.RGBA
}

// Start and End are wall-clock minutes relative to the date supplied by HA.
// An event may start yesterday or end tomorrow.
type Event struct {
	Start, End, Source         int
	Title                      string
	Location, Note             string `json:"-"`
	AllDay, Private, Tentative bool
}

func agendaOf(raw json.RawMessage) *Agenda {
	var x struct {
		Cal struct {
			D, R []int
			C, E [][]json.RawMessage
			G    []json.RawMessage
			M    int
			A    int
			N    string
		}
	}
	if json.Unmarshal(raw, &x) != nil || len(x.Cal.D) < 3 {
		return nil
	}
	d := x.Cal.D
	if d[0] < 1970 || d[0] > 9999 || d[1] < 1 || d[1] > 12 || d[2] < 1 || d[2] > 31 || time.Date(d[0], time.Month(d[1]), d[2], 0, 0, 0, 0, time.UTC).Day() != d[2] {
		return nil
	}
	a := &Agenda{Year: d[0], Month: d[1], Day: d[2], More: max(0, x.Cal.M), Compact: x.Cal.A == 1}
	if r := x.Cal.R; len(r) == 2 && r[0] >= -31 && r[0] <= 0 && r[1] >= 0 && r[1] <= 31 {
		a.First, a.Last = r[0], r[1]
	} else {
		a.Incomplete = true
	}
	for _, row := range x.Cal.C[:min(len(x.Cal.C), 6)] {
		var source CalendarSource
		var rgb uint32
		if len(row) >= 2 {
			_ = json.Unmarshal(row[1], &source.Name)
			if json.Unmarshal(row[0], &rgb) == nil && rgb <= 0xffffff {
				source.Color = color.RGBA{byte(rgb >> 16), byte(rgb >> 8), byte(rgb), 255}
			}
		}
		a.Sources = append(a.Sources, source)
	}
	if g := x.Cal.G; len(g) == 2 && json.Unmarshal(g[0], &a.GridOffset) == nil && a.GridOffset >= -36 && a.GridOffset <= 0 {
		var grid []uint8
		if json.Unmarshal(g[1], &grid) == nil && len(grid) == 42 {
			a.Grid = grid
		}
	}
	for _, row := range x.Cal.E[:min(len(x.Cal.E), 80)] {
		var e Event
		var flags *int
		if len(row) < 5 || json.Unmarshal(row[0], &e.Start) != nil || json.Unmarshal(row[1], &e.End) != nil ||
			json.Unmarshal(row[2], &flags) != nil || flags == nil || json.Unmarshal(row[3], &e.Source) != nil ||
			e.Start < -527040 || e.End > 527040 || e.End <= e.Start || e.Source < 0 || e.Source >= max(1, len(a.Sources)) {
			continue
		}
		e.AllDay, e.Tentative, e.Private = *flags&1 != 0, *flags&2 != 0, *flags&4 != 0
		if !e.Private {
			_ = json.Unmarshal(row[4], &e.Title)
			if len(row) > 5 {
				_ = json.Unmarshal(row[5], &e.Location)
			}
			// n applies to the event in focus at send time. With more
			// than one candidate it cannot safely be tied to a row.
			if len(x.Cal.E) == 1 && a.More == 0 {
				e.Note = x.Cal.N
			}
		}
		a.Events = append(a.Events, e)
	}
	a.Incomplete = a.Incomplete || a.More > 0 || x.Cal.M < 0 || x.Cal.E == nil || len(a.Events) != len(x.Cal.E)
	return a
}

// A key contains only the row identity and its time. No event text is
// retained across frames, and a rescheduled or private row loses focus.
func (a *Agenda) EventKey(i int) string {
	e := a.Events[i]
	if e.Private {
		return ""
	}
	return fmt.Sprintf("panel-cal-item:%d-%d-%d:%d:%d:%d:%d", a.Year, a.Month, a.Day, i, e.Source, e.Start, e.End)
}

type CalendarCursor struct {
	Day              int
	Selected, Menu   bool
	Hidden           uint8
	Event            string
	Detail           *Event `json:"-"`
	Loading, Missing bool
}

// This is entirely local navigation. No key requests unfiltered data
// from HA, writes events or carries any free-form content to a service.
func (p *panelRef) calendarNav(what string) {
	cmd, ok := strings.CutPrefix(what, "panel-cal-")
	if !ok {
		return
	}
	c := &p.calendar
	p.event = nil
	tag, param, _ := strings.Cut(cmd, ":")
	switch tag {
	case "menu":
		c.Menu = true
	case "back":
		c.Menu, c.Event = false, ""
	case "week", "month", "day", "up_next":
		p.mode, c.Menu = tag, false
	case "today":
		c.Selected = false
	case "at", "date":
		n, err := strconv.Atoi(param)
		if err != nil || n < -36 || n > 36 {
			return
		}
		c.Selected, c.Day = true, n
		if tag == "date" {
			p.mode = "day"
		}
	case "source":
		n, err := strconv.Atoi(param)
		if !c.Menu || err != nil || n < 0 || n > 5 {
			return
		}
		c.Hidden ^= 1 << n
	case "item":
		if len(what) > 80 {
			return
		}
		c.Event = what
	default:
		return
	}
	p.page = 0
}
