package tessera

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const eventWait = 8 * time.Second

// Manager detail queries identify an event by source, local date and
// minutes from midnight. Two entries at exactly the same time on the
// same calendar cannot be distinguished. Keep the local detail in that case.
func (a *Agenda) queryRow(c CalendarCursor) (Event, bool) {
	if a == nil || !a.Compact || c.Menu || c.Event == "" {
		return Event{}, false
	}
	for i, e := range a.Events {
		if e.Private || e.Source >= len(a.Sources) || c.Hidden&(1<<e.Source) != 0 || a.EventKey(i) != c.Event {
			continue
		}
		for j, other := range a.Events {
			if j != i && e.Source == other.Source && e.Start == other.Start && e.End == other.End {
				return Event{}, false
			}
		}
		return e, true
	}
	return Event{}, false
}

// Only compact, individually identifiable events need a renewed manager
// link after a timeout. A local, private or empty agenda can still resume.
func (t Tile) hasEventDetail() bool {
	if domain(t.Entity) != "calendar" || t.Slot == nil || t.In != nil || t.Bar != 0 {
		return false
	}
	o := tileOptions(t)
	if o.Display == "watch" || !plan(t, o).detail {
		return false
	}
	a := agendaOf(t.X)
	if a == nil || !a.Compact {
		return false
	}
	for i := range a.Events {
		if _, ok := a.queryRow(CalendarCursor{Event: a.EventKey(i)}); ok {
			return true
		}
	}
	return false
}

// One view of one event. A reply and its contents live only on the open
// panel. They never become tile attributes, calendar feed data or saved state.
type eventRequest struct {
	view   uint32
	peer   uint64
	asked  time.Time
	key    string
	row    Event
	full   *Event
	failed bool
}

func (q *eventRequest) waiting(now time.Time) bool {
	return q.full == nil && !q.failed && now.Sub(q.asked) < eventWait
}

func (s *Screen) requestEvent(panel *panelRef, key string) {
	var request component.Event
	var pending *eventRequest
	s.recv.with(func(l *Layout) {
		s.mu.Lock()
		defer s.mu.Unlock()
		r, now := s.recv, time.Now()
		peer := r.managerLink()
		p := s.panel
		if p == nil || panel != p || p.calendar.Event != key || p.grant == 0 || peer == 0 || p.grant != r.managerGrant(now) ||
			l == nil || l.Rev != p.rev || p.index < 0 || p.index >= len(l.Tiles) {
			return
		}
		t := l.Tiles[p.index]
		if t.Entity != p.entity || domain(t.Entity) != "calendar" || !t.linked || t.Slot == nil || !validTileEntity(t.Entity) || t.State == "unavailable" {
			return
		}
		a := agendaOf(t.X)
		row, ok := a.queryRow(p.calendar)
		if !ok {
			return
		}
		s.eventView++
		if s.eventView == 0 {
			s.eventView++
		}
		pending = &eventRequest{view: s.eventView, peer: peer, asked: now, key: key, row: row}
		p.event = pending
		request = component.Event{Name: "esphome.screen_calendar", Data: map[string]string{
			"inbox": l.Begin.Inbox, "session": r.session, "rev": p.rev, "entity": p.entity,
			"view": strconv.FormatUint(uint64(pending.view), 10), "i": strconv.Itoa(p.index),
			"day": fmt.Sprintf("%04d-%02d-%02d", a.Year, a.Month, a.Day),
			"c":   strconv.Itoa(row.Source), "s": strconv.Itoa(row.Start), "e": strconv.Itoa(row.End),
		}}
	})
	if pending == nil {
		return
	}
	// Retain only the opaque number in the timer, not any event text.
	view := pending.view
	time.AfterFunc(eventWait, func() {
		s.mu.Lock()
		p := s.panel
		due := p != nil && p.event != nil && p.event.view == view && p.event.full == nil && !p.event.failed
		s.mu.Unlock()
		if due {
			Changed.Emit(struct{}{})
		}
	})
	component.Fire.Emit(request)
}

// Compact strings may end with an ellipsis. Later events omit their
// location. Refuse a different title even when the times match.
func compactMatches(short, whole string) bool {
	prefix, cut := strings.CutSuffix(short, "…")
	return short == whole || cut && strings.HasPrefix(whole, prefix)
}

// Called with the receiver locked, after session and revision checks.
func (s *Screen) receiveEvent(raw []byte, grant, peer uint64) bool {
	if grant == 0 || peer == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.panel
	if p == nil || p.grant != grant || p.event == nil {
		return false
	}
	q := p.event
	if q.peer != peer || p.calendar.Event != q.key || !q.waiting(time.Now()) {
		return false
	}
	var answer struct {
		View    uint32
		C, S, E *int
		T, P, N *string
		X       int
	}
	if json.Unmarshal(raw, &answer) != nil || answer.View != q.view || answer.C == nil || answer.S == nil || answer.E == nil ||
		*answer.C != q.row.Source || *answer.S != q.row.Start || *answer.E != q.row.End {
		return false
	}
	if answer.X != 0 || answer.T == nil || answer.P == nil || answer.N == nil || len(*answer.T) > 120 || len(*answer.P) > 96 || len(*answer.N) > 480 ||
		!compactMatches(q.row.Title, *answer.T) || q.row.Location != "" && !compactMatches(q.row.Location, *answer.P) {
		q.failed = true
		return true
	}
	full := q.row
	full.Title, full.Location, full.Note = *answer.T, *answer.P, *answer.N
	q.full = &full
	return true
}

// Revalidate the visible row at draw time as well. A state update, hidden
// calendar or a new connection must never inherit the earlier event's text.
func (p *panelRef) showEvent(panel *Panel, now time.Time) {
	q := p.event
	if q == nil {
		return
	}
	var a *Agenda
	if panel.Tile.Face != nil {
		a = panel.Tile.Face.Agenda
	}
	row, ok := a.queryRow(panel.Calendar)
	if !ok || q.key != panel.Calendar.Event || row != q.row || q.peer != peerEpoch() {
		p.event = nil
		panel.Calendar.Missing = true
		return
	}
	if q.full != nil {
		full := *q.full
		panel.Calendar.Detail = &full
	} else if q.waiting(now) {
		panel.Calendar.Loading = true
	} else {
		q.failed = true
		panel.Calendar.Missing = true
	}
}
