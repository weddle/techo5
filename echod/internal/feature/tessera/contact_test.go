package tessera

import (
	"testing"
	"time"
)

func TestTesseraTapChangedBeforeFrame(t *testing.T) {
	for _, tc := range []struct {
		entity, before, after, service string
		same                           bool
	}{
		{"timer.tea", "active", "paused", "timer.start", false},
		{"timer.tea", "idle", "active", "timer.pause", false},
		{"lock.entry", "locked", "unlocked", "lock.lock", false},
		{"switch.desk", "on", "off", "switch.toggle", true},
		{"timer.tea", "idle", "paused", "timer.start", true},
	} {
		t.Run(tc.entity+"/"+tc.before, func(t *testing.T) {
			got := calls(t)
			s := screenOf(t, [5]string{tc.entity, tc.before, "{}", "{}", ""})
			old := current.Swap(s)
			t.Cleanup(func() { current.Store(old) })
			shown := s.View(time.Now())
			tile := shown.Pages[0].Tiles[0]
			s.recv.with(func(l *Layout) { l.Tiles[0].State = tc.after })
			TapShown(tile.I, tile.Entity, shown.Rev, tile.TapService)
			if !tc.same {
				if len(got()) != 0 {
					t.Fatalf("stale command emitted %v", got())
				}
				shown = s.View(time.Now())
				tile = shown.Pages[0].Tiles[0]
				TapShown(tile.I, tile.Entity, shown.Rev, tile.TapService)
			}
			if c := got(); len(c) != 1 || c[0].Service != tc.service {
				t.Fatalf("expected %s once, got %v", tc.service, c)
			}
		})
	}
}
