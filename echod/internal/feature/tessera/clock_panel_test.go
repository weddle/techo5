package tessera

import (
	"testing"
	"time"
)

func TestClockPanelOnlyTheBuiltin(t *testing.T) {
	const clock = "screen.clock"
	s := screenOf(t, [5]string{clock, "ok", "{}", "{}", ""},
		[5]string{clock, "ok", "{}", `{"tap":"detail"}`, ""},
		[5]string{clock, "ok", "{}", `{"tap":"none"}`, ""},
		[5]string{clock, "unavailable", "{}", "{}", ""},
		[5]string{"screen.nightstand", "ok", "{}", "{}", ""},
		[5]string{"screen.unsupported", "ok", "{}", `{"tap":"detail"}`, ""})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	got := calls(t)
	now := time.Now()
	for i, p := range s.View(now).Pages[0].Tiles {
		if s.Tap(i, p.Entity, now) != (i < 2) {
			t.Errorf("%d wrong tap", i)
		}
		if OpenPanel(i, p.Entity, "other") || OpenPanel(i, p.Entity, rev1) != (i < 3) {
			t.Errorf("%d wrong hold", i)
		}
		PanelNav(i, p.Entity, rev1, "panel-close")
	}
	if len(got()) != 0 {
		t.Fatal("clock detail called a service")
	}
}
