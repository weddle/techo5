package tessera

import (
	"encoding/json"
	"errors"
	"strings"
)

const errSections = errPrefix + "sections"

// A Section describes cells on a page. It never introduces a new tile,
// command or touch target. Contrast can include the cards or just the frame.
type Section struct {
	Col, Row, Cols, Rows  int
	Icon, Title, Summary  string
	Contrast, InvertTiles bool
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
		if flags != 0 && flags != 1 && flags != 3 || !p.valid(9, 9) {
			return badSections
		}
		p.Contrast, p.InvertTiles = flags&1 != 0, flags&2 != 0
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
	return json.Marshal([8]any{p.Col, p.Row, p.Cols, p.Rows, p.Icon, p.Title, p.Summary, flags})
}

func (p Section) valid(cols, rows int) bool {
	return p.Col >= 0 && p.Row >= 0 && p.Cols >= 1 && p.Rows >= 1 &&
		p.Cols <= cols-p.Col && p.Rows <= rows-p.Row &&
		strings.TrimSpace(p.Title) != "" && len(p.Title) <= 48 && len(p.Summary) <= 48 &&
		(!p.InvertTiles || p.Contrast)
}

func (s sections) fits(cols, rows int) bool {
	if len(s) > 16 {
		return false
	}
	for i, p := range s {
		if !p.valid(cols, rows) {
			return false
		}
		for _, q := range s[:i] {
			if q.overlaps(p.Col, p.Row, p.Cols, p.Rows) {
				return false
			}
		}
	}
	return true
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
	for _, v := range msg.T {
		if v == nil || len(*v) > 48 {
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
