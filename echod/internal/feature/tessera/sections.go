package tessera

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const errSections = errPrefix + "sections"

// A Section describes cells on a page. It never introduces a new tile,
// command or touch target. Contrast can include the cards or just the frame.
type Section struct {
	Col, Row, Cols, Rows  int
	Icon, Title, Summary  string
	Contrast, InvertTiles bool
	Place                 string // console or widgets, never inferred from a title
	Light                 bool
}

type sections []Section

var badSections = errors.New(errSections)

// The manager carries sections in compact arrays. Accept a title alone on
// older layouts. Console and sidebar entries need a separate capability.
func (s *sections) UnmarshalJSON(raw []byte) error {
	var list [][]json.RawMessage
	if json.Unmarshal(raw, &list) != nil || list == nil || len(list) > 16 {
		return badSections
	}
	out := make(sections, len(list))
	for i, fields := range list {
		if len(fields) < 6 || len(fields) > 8 {
			return badSections
		}
		p := &out[i]
		var flags int
		if len(fields[4]) == 0 || (fields[4][0] != '"' && (fields[4][0] < '0' || fields[4][0] > '9')) {
			return badSections
		}
		p.Icon, _ = iconName(fields[4])
		for n, target := range []any{&p.Col, &p.Row, &p.Cols, &p.Rows, nil, &p.Title, &p.Summary, &flags} {
			if n >= len(fields) || target == nil {
				continue
			}
			if string(fields[n]) == "null" || json.Unmarshal(fields[n], target) != nil {
				return badSections
			}
		}
		switch flags {
		case 0, 1, 3:
			p.Contrast, p.InvertTiles = flags&1 != 0, flags&2 != 0
		case 4, 20:
			p.Place, p.Light = "console", flags == 20
		case 8:
			p.Place = "widgets"
		default:
			return badSections
		}
		// A special place has no title, icon or summary. A plain section
		// still needs a real title, even on a receiver supporting places.
		if p.Place != "" && string(fields[4]) != `""` || !p.valid(9, 9) {
			return badSections
		}
	}
	*s = out
	return nil
}

func (p Section) MarshalJSON() ([]byte, error) {
	flags := 0
	if p.Contrast {
		flags = 1
	}
	if p.InvertTiles {
		flags |= 2
	}
	switch p.Place {
	case "console":
		flags = 4
		if p.Light {
			flags |= 16
		}
	case "widgets":
		flags = 8
	}
	return json.Marshal([8]any{p.Col, p.Row, p.Cols, p.Rows, p.Icon, p.Title, p.Summary, flags})
}

func (p Section) valid(cols, rows int) bool {
	if p.Col < 0 || p.Row < 0 || p.Cols < 1 || p.Rows < 1 || p.Cols > cols-p.Col || p.Rows > rows-p.Row {
		return false
	}
	if p.Place != "" {
		return (p.Place == "console" || p.Place == "widgets" && !p.Light) && p.Icon == "" && p.Title == "" && p.Summary == "" && !p.Contrast && !p.InvertTiles
	}
	return !p.Light && strings.TrimSpace(p.Title) != "" && len(p.Title) <= 48 && len(p.Summary) <= 48 && (!p.InvertTiles || p.Contrast)
}

// Places remain opt-in on an experimental receiver. They require both
// names. Never enable them merely because ordinary sections are supported.
func (c Capabilities) places() bool {
	return slices.Contains(c.Features, "sections") && slices.Contains(c.Features, "places")
}
func (s sections) hasPlaces() bool {
	for _, p := range s {
		if p.Place != "" {
			return true
		}
	}
	return false
}

func (s sections) fits(cols, rows int) bool {
	if len(s) > 16 {
		return false
	}
	sidebar, console := 0, -1
	for i, p := range s {
		if !p.valid(cols, rows) {
			return false
		}
		switch p.Place {
		case "widgets":
			if sidebar != 0 || p.Row != 0 || p.Col != 0 || p.Rows != rows || p.Cols >= cols {
				return false
			}
			sidebar = p.Cols
		case "console":
			if console != -1 || p.Row != 0 || p.Col+p.Cols != cols || p.Rows >= rows {
				return false
			}
			console = p.Col
		}
		for _, q := range s[:i] {
			if q.overlaps(p.Col, p.Row, p.Cols, p.Rows) {
				return false
			}
		}
	}
	return console == -1 || console == sidebar
}

func (p Section) overlaps(x, y, w, h int) bool {
	return x < p.Col+p.Cols && p.Col < x+w && y < p.Row+p.Rows && p.Row < y+h
}

// No tile may straddle a boundary. Keep the slot and the page order intact.
func (s sections) allows(x, y, w, h int) bool {
	for _, p := range s {
		if p.overlaps(x, y, w, h) {
			return x >= p.Col && y >= p.Row && x+w <= p.Col+p.Cols && y+h <= p.Row+p.Rows
		}
	}
	return true
}

// Summaries contain resolved states, not entity IDs. Apply a page only
// after validating every field. Live values never trigger a flash write.
func (r *Receiver) sectionSums(raw []byte) string {
	var msg struct {
		P *int
		T []*string
	}
	if json.Unmarshal(raw, &msg) != nil || msg.P == nil || *msg.P < 0 || *msg.P >= len(r.active.Pages) {
		return r.refuse(errSections)
	}
	list := r.active.Pages[*msg.P].Sections
	if len(list) == 0 || len(msg.T) != len(list) {
		return r.refuse(errSections)
	}
	for i, v := range msg.T {
		if v == nil || len(*v) > 48 || list[i].Place != "" && *v != "" {
			return r.refuse(errSections)
		}
	}
	for i, v := range msg.T {
		if list[i].Summary != *v {
			list[i].Summary = *v
			r.shown = true
		}
	}
	return r.set(StatusSynced)
}
