package tessera

import (
	"bytes"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

// ActionFeedback describes an outstanding request, never the reported
// state. A positive service reply cannot confirm the state of a device.
type ActionFeedback uint8

const (
	ActionNone ActionFeedback = iota
	ActionPending
	ActionWaiting
	ActionRejected
	ActionUnanswered
	ActionOffline
)

func (f ActionFeedback) provisional() bool {
	return f == ActionPending || f == ActionWaiting
}

const (
	showWaiting  = time.Second
	actionNotice = 4 * time.Second
)

type actionIssue struct {
	kind ActionFeedback
	at   time.Time
}

// A token lives only on the current tile and the matching pending value.
// A newer tap, fresh state, new connection or replaced layout retires it.
// No call data, response payload, or text from HA is retained.
type actionRequest struct {
	peer     uint64
	pair     *rangeChange
	answered atomic.Bool
	issue    atomic.Pointer[actionIssue]
}

// A climate can report its measured temperature between two adjustments
// without changing either target. Keep the live measurements, and allow
// the pair to arrive in two steps. A conflict, a capability change or
// both targets being reported hands the entire range back to HA.
func (q *actionRequest) unchanged(before, after Tile) bool {
	if after.State != before.State {
		return false
	}
	if after.A == nil || q.pair == nil && bytes.Equal(after.A, before.A) {
		return true
	}
	if q.pair == nil {
		return false
	}
	a, b := attrs(before.A), attrs(after.A)
	for _, key := range []string{"min_temp", "max_temp", "target_temp_step", "supported_features"} {
		prev, had := num(a, key)
		cur, has := num(b, key)
		if had != has || prev != cur {
			return false
		}
	}
	if str(a, "temperature_unit") != str(b, "temperature_unit") || str(a, "unit_of_measurement") != str(b, "unit_of_measurement") {
		return false
	}
	lo, _ := num(b, "target_temp_low")
	hi, _ := num(b, "target_temp_high")
	if lo > hi {
		return false
	}
	still := false
	for i, key := range []string{"target_temp_low", "target_temp_high"} {
		prev, had := num(a, key)
		cur, has := num(b, key)
		if !had || !has || cur != prev && cur != q.pair.targets[i] {
			return false
		}
		still = still || cur != q.pair.targets[i]
	}
	return still
}

func (p pending) feedback(t Tile, rev string, now time.Time) ActionFeedback {
	q := p.request
	if q == nil || q != t.request || q.peer != peerChanges.Load() || rev != p.rev || t.Entity != p.entity ||
		string(t.O) != p.options || now.Before(p.at) {
		return ActionNone
	}
	if t.State != p.was || (string(t.A) != p.wasA && !q.unchanged(Tile{State: p.was, A: json.RawMessage(p.wasA)}, t)) {
		return ActionNone
	}
	if issue := q.issue.Load(); issue != nil {
		if now.Before(issue.at.Add(actionNotice)) {
			return issue.kind
		}
		return ActionNone
	}
	switch age := now.Sub(p.at); {
	case age >= pendingFor+actionNotice:
		return ActionNone
	case age >= pendingFor:
		return ActionUnanswered
	case age >= showWaiting:
		return ActionWaiting
	default:
		return ActionPending
	}
}

// request sends a stateful action once. Register it before emission, so a
// fast state packet or service error cannot be overwritten when it returns.
func (s *Screen) request(i int, raw Tile, rev string, c component.Call, p pending, now time.Time) {
	q := &actionRequest{peer: peerChanges.Load(), pair: p.temperatures}
	r := s.recv
	r.mu.Lock()
	if r.active == nil || r.active.Rev != rev || i < 0 || i >= len(r.active.Tiles) {
		r.mu.Unlock()
		return
	}
	t := &r.active.Tiles[i]
	if t.Entity != raw.Entity || t.State != raw.State || !bytes.Equal(t.A, raw.A) || !bytes.Equal(t.O, raw.O) || t.request != raw.request {
		r.mu.Unlock()
		return
	}
	// Only the history switch binds a direct request to a live manager panel.
	if p.grant != 0 && !s.historyPowerLive(i, t, rev, p.grant) {
		r.mu.Unlock()
		return
	}
	// Both endpoints are sent together. A hello or a gap can intervene
	// between reading the controls and reserving this request.
	if change := p.temperatures; change != nil {
		at := time.Now()
		if t.climate != raw.climate || !s.rangeCurrent(t, change.before, at) || !s.preview && r.feedStale(at) {
			r.mu.Unlock()
			return
		}
	} else if t.request != nil && t.request.pair != nil {
		// A different control can replace the preview without confirming it.
		t.climate = nil
	}
	t.request = q
	r.mu.Unlock()
	p = p.on(raw, rev, now)
	p.request = q
	s.mu.Lock()
	s.held[i] = p
	s.mu.Unlock()
	if s.ask != nil {
		c.Reply = func(_ json.RawMessage, err error) {
			if !q.answered.CompareAndSwap(false, true) || err == nil {
				return
			}
			s.fail(i, q, err, time.Now())
		}
		s.ask(c)
	} else {
		component.CallService.Emit(c)
	}
	Changed.Emit(struct{}{})
	s.mark(i, q, showWaiting)
	s.mark(i, q, pendingFor)
	s.mark(i, q, pendingFor+actionNotice)
}

func (s *Screen) fail(i int, q *actionRequest, err error, now time.Time) {
	s.mu.Lock()
	p := s.held[i]
	s.mu.Unlock()
	if p.request != q || now.Before(p.at) || now.Sub(p.at) >= pendingFor {
		return
	}
	kind := ActionRejected
	switch {
	case errors.Is(err, component.ErrNoHomeAssistant):
		kind = ActionOffline
	case errors.Is(err, component.ErrNoAnswer):
		kind = ActionUnanswered
	}
	if q.issue.CompareAndSwap(nil, &actionIssue{kind, now}) {
		Changed.Emit(struct{}{})
		s.mark(i, q, actionNotice)
	}
}

// An expired timer can request a repaint only. It cannot resend an action.
func (s *Screen) mark(i int, q *actionRequest, after time.Duration) {
	time.AfterFunc(after, func() {
		s.mu.Lock()
		same := s.held[i].request == q
		if same && after == pendingFor+actionNotice {
			delete(s.held, i)
		}
		s.mu.Unlock()
		if same && current.Load() == s {
			Changed.Emit(struct{}{})
		}
	})
}
