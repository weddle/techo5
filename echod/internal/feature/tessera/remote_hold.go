package tessera

import (
	"slices"
	"time"
)

// HoldRemote captures one press on a directional or volume key. Reopening
// even the same card or receiving a replacement map ends this press.
// The display limits and schedules steps, never HA's num_repeats.
func HoldRemote(i int, entity, rev, what string) func() bool {
	s := current.Load()
	if s == nil || domain(entity) != "remote" {
		return nil
	}
	s.mu.Lock()
	ref := s.panel
	s.mu.Unlock()
	if ref == nil || ref.index != i || ref.entity != entity || ref.rev != rev {
		return nil
	}
	raw, t, active, ok := s.tile(i, entity, time.Now())
	if !ok || active != rev || raw.State != "on" || t.State != "on" {
		return nil
	}
	p := describe(t, tileOptions(t), screenLang())
	if !slices.ContainsFunc(p.Commands, func(k ControlKey) bool {
		return k.ID == what && (k.Position < 4 || k.Position == 8 || k.Position == 9)
	}) {
		return nil
	}
	return func() bool {
		if current.Load() != s {
			return false
		}
		now := time.Now()
		a, b, same, ok := s.tile(i, entity, now)
		if !ok || same != rev || a.State != "on" || b.State != "on" || string(a.X) != string(raw.X) || string(a.O) != string(raw.O) {
			return false
		}
		s.mu.Lock()
		open := s.panel == ref
		s.mu.Unlock()
		if !open {
			return false
		}
		s.Control(i, entity, what, now)
		return true
	}
}
