package tessera

import (
	"fmt"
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
			s.recv.newID = func() string { return session }
			hello(t, s.recv)
			old := current.Swap(s)
			t.Cleanup(func() { current.Store(old) })
			shown := s.View(time.Now())
			tile := shown.Pages[0].Tiles[0]
			a := s.recv.Receive(packet(1, rev1, fmt.Sprintf(`"op":"state","i":0,"state":%q`, tc.after)))
			if a.Status != StatusSynced {
				t.Fatal(a.Status)
			}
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

func TestTesseraContactSession(t *testing.T) {
	r, _, seq := committed(t)
	old := current.Swap(newScreen(r, grid{columns: 4, rows: 2}))
	t.Cleanup(func() { current.Store(old) })
	before := CaptureContact()
	if a := r.Receive(packet(seq+1, rev1, `"op":"state","i":1,"state":"19"`)); a.Status != StatusSynced {
		t.Fatal(a.Status)
	}
	if before != CaptureContact() {
		t.Fatal("an ordinary state update interrupted the touch")
	}
	hello(t, r)
	if before == CaptureContact() {
		t.Fatal("new session inherited the old touch")
	}
}
