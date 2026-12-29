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
	report      *rangeReport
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

// A range with missing or malformed endpoints still rules out a scalar
// temperature. Apply the same limits to live reports and painted controls.
func climateTargets(a map[string]any, state string, bits int, scalar *Level) (low, high *Level, paired bool) {
	_, haveLow := a["target_temp_low"]
	_, haveHigh := a["target_temp_high"]
	if !(haveLow || haveHigh) || state != "heat_cool" && scalar != nil && bits&climateTarget != 0 {
		return nil, nil, false
	}
	if _, explicit := a["supported_features"]; explicit && bits&climateRange == 0 {
		return nil, nil, true
	}
	l, okLow := num(a, "target_temp_low")
	h, okHigh := num(a, "target_temp_high")
	lo, hasMin := num(a, "min_temp")
	hi, hasMax := num(a, "max_temp")
	step, ok := num(a, "target_temp_step")
	if !ok {
		step = .5
		if str(a, "temperature_unit") == "°F" {
			step = 1
		}
	}
	low = &Level{Kind: "low", Value: l, Min: lo, Max: hi, Step: step}
	if !okLow || !okHigh || !hasMin || !hasMax || l > h || h > hi || !validTarget(a, low) {
		return nil, nil, true
	}
	return low, &Level{Kind: "high", Value: h, Min: lo, Max: hi, Step: step}, true
}

// A complete live report owns the two endpoints. Keep its identity across
// room-temperature updates but never across a gap, even for identical values.
type rangeReport struct {
	peer        uint64
	state, unit string
	low, high   Level
}

func (t *Tile) reportRange(full bool) {
	if domain(t.Entity) != "climate" {
		return
	}
	if full && t.State != "off" && hvacMode(t.State) {
		a := attrs(t.A)
		bits, valid := comfortFeatures(a)
		low, high, _ := climateTargets(a, t.State, bits, level("climate", t.State, a))
		if valid && low != nil {
			next := rangeReport{peerChanges.Load(), t.State, str(a, "temperature_unit"), *low, *high}
			if t.climate == nil || *t.climate != next {
				t.climate = &next
			}
			return
		}
	}
	t.forgetRange()
}

func (t *Tile) forgetRange() {
	t.climate = nil
	if t.request != nil && t.request.pair != nil {
		t.request = nil
	}
}

// Called with Receiver.mu held, separately from the manager callback grant.
func (s *Screen) rangeCurrent(t *Tile) bool {
	r := s.recv
	return s.preview || r.session != "" && r.pending == nil && !r.active.refresh && !r.active.relink &&
		t.climate != nil && t.climate.peer == peerChanges.Load()
}

// The layout stays readable after losing a feed. Bind controls only to
// the exact reports that produced this frame, before dropping Receiver.mu.
func (s *Screen) bindRanges(v *View, session uint64) {
	for _, page := range v.Pages {
		for i := range page.Tiles {
			p := &page.Tiles[i]
			if p.Comfort == nil || p.Comfort.Stepper == nil {
				continue
			}
			t := &s.recv.active.Tiles[p.I]
			if v.FeedStale || !s.rangeCurrent(t) {
				p.Comfort.Stepper = nil
				continue
			}
			q := p.Comfort.Stepper
			q.source = s.recv.feed.lifetime
			q.report = t.climate
			q.session = session
		}
	}
}

func (s *Screen) showRanges(v *View) {
	for _, page := range v.Pages {
		for i := range page.Tiles {
			p := &page.Tiles[i]
			if p.Comfort != nil && p.Comfort.Stepper != nil {
				p.Comfort.Stepper.Cooling = s.highSelected(p.I, p.Entity, v.Rev)
			}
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
	shown.report = raw.climate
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
