package tessera

import "time"

// A ClimateStep belongs to the pair shown under the finger. HA requires both
// endpoints in one request, so a change at either end invalidates that touch.
// A new room temperature alone leaves the two targets usable.
type ClimateStep struct {
	Low, High   Level
	Cooling     bool
	state, unit string
	source      *byte
	session     uint64
}

func (q *ClimateStep) Same(b *ClimateStep) bool {
	return q == b || q != nil && b != nil && *q == *b
}

func (q *ClimateStep) Target() Level {
	if q.Cooling {
		return q.High
	}
	return q.Low
}

func (q *ClimateStep) CanStep(up bool) bool {
	_, ok := q.next(up)
	return ok
}

func (q *ClimateStep) next(up bool) ([2]float64, bool) {
	l := q.Target()
	next := comfortStep(&l, up)
	v := [2]float64{q.Low.Value, q.High.Value}
	if q.Cooling {
		v[1] = next
	} else {
		v[0] = next
	}
	// A reported maximum need not be an exact step from the minimum.
	// Snapping an already capped value must never reverse the button.
	forward := up && next > l.Value || !up && next < l.Value
	return v, forward && v[0] <= v[1]
}

// Keep the selected end per tile, shared between its chip and the detail
// card. This is UI state only. An identical entity on another tile starts low.
type rangeSelection struct{ entity, rev string }

func (s *Screen) selectHigh(i int, entity, rev string, high bool) {
	if !high {
		delete(s.highTargets, i)
		return
	}
	if s.highTargets == nil {
		s.highTargets = make(map[int]rangeSelection)
	}
	s.highTargets[i] = rangeSelection{entity, rev}
}

func (s *Screen) highSelected(i int, entity, rev string) bool {
	return s.highTargets[i] == (rangeSelection{entity, rev})
}

// The layout is still readable after a lost feed. Its old pair can no
// longer be used to change a setpoint on the grid.
func (s *Screen) showRanges(v *View, feed readingFeed) {
	for _, page := range v.Pages {
		for i := range page.Tiles {
			p := &page.Tiles[i]
			if p.Comfort == nil || p.Comfort.Stepper == nil {
				continue
			}
			if v.FeedStale {
				p.Comfort.Stepper = nil
				continue
			}
			q := p.Comfort.Stepper
			q.source = feed.lifetime
			q.session = s.recv.touchSession.Load()
			q.Cooling = s.highSelected(p.I, p.Entity, v.Rev)
		}
	}
}

func (q *ClimateStep) Press(i int, entity, rev, key string) {
	s := current.Load()
	if s == nil || q == nil {
		return
	}
	now := time.Now()
	raw, t, active, ok := s.tile(i, entity, now)
	if !ok || active != rev {
		return
	}
	p := describe(t, tileOptions(t), screenLang())
	if p.Comfort == nil || p.Comfort.Stepper == nil {
		return
	}
	shown := p.Comfort.Stepper
	r := s.recv
	r.mu.Lock()
	fresh := s.preview || !r.feedStale(now)
	shown.source = r.feed.lifetime
	shown.session = r.touchSession.Load()
	r.mu.Unlock()
	if !fresh {
		return
	}
	s.mu.Lock()
	shown.Cooling = s.highSelected(i, entity, rev)
	if s.panel != nil || !q.Same(shown) {
		s.mu.Unlock()
		return
	}
	if key == "range-switch" {
		s.selectHigh(i, entity, rev, !q.Cooling)
		s.mu.Unlock()
		Changed.Emit(struct{}{})
		return
	}
	s.mu.Unlock()
	if key == "range-up" || key == "range-down" {
		s.requestRange(i, raw, rev, *q, key == "range-up", now)
	}
}

func (s *Screen) requestRange(i int, raw Tile, rev string, q ClimateStep, up bool, now time.Time) {
	values, ok := q.next(up)
	if !ok {
		return
	}
	c := serviceCall(raw.Entity, "climate.set_temperature", map[string]any{"target_temp_low": values[0], "target_temp_high": values[1]})
	s.request(i, raw, rev, c, pending{state: q.state, temperatures: &values}, now)
}
