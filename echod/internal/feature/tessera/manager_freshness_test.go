package tessera

import (
	"fmt"
	"testing"
	"time"
)

func TestManagerIgnoresUnmatchedActivity(t *testing.T) {
	managerPeer(t)
	r, _ := newTestReceiver(t)
	r.managerEnabled(true)
	s := managerFixture(t, r, rev1)
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	events := managerEvents(t)
	grant := func() uint64 { return s.View(time.Now()).Pages[0].Tiles[1].PressGrant }
	original := grant()
	if original == 0 {
		t.Fatal("missing initial grant")
	}

	seq := 7 // managerFixture ended with a commit
	until := r.feed.until
	for _, age := range []time.Duration{time.Minute, 2 * managerGrace} {
		seen := time.Now().Add(-age)
		r.manager.seen = seen
		for _, op := range []string{"history", "options", "calendar_event", "browse", "energy", "future"} {
			for _, rev := range []string{rev1, rev2} {
				if op == "future" && rev != rev1 {
					continue // an unknown revision calls for a resend
				}
				seq++
				msg := packet(seq, rev, fmt.Sprintf(`"op":%q,"view":17`, op))
				for range 2 { // identical retry is acknowledged too
					a := r.Receive(msg)
					if a.Status != StatusSynced || a.Seq != uint32(seq) || a.Rev != rev1 {
						t.Fatalf("%s disrupted the committed layout", op)
					}
					if r.manager.seen != seen || r.manager.generation != original || r.feed.until != until {
						t.Fatalf("%s changed a lease with no matching request", op)
					}
				}
			}
		}
	}
	if grant() != 0 {
		t.Fatal("expired grant reappeared")
	}

	// A real heartbeat can resume a previously committed session, with
	// a fresh grant. A press from before expiry stays invalid.
	a := r.Receive(packet(seq+1, rev1, `"op":"ping"`))
	next := grant()
	if a.Status != StatusSynced || !a.Applied || next == 0 || next == original {
		t.Fatal("valid ping did not renew the live session")
	}
	Press(1, "media_player.demo", rev1, original, false)
	if len(events()) != 0 {
		t.Fatal("ping rearmed an earlier frame")
	}
	Press(1, "media_player.demo", rev1, next, false)
	if len(events()) != 1 {
		t.Fatal("fresh callback unavailable")
	}
}

func TestManagerOnlyMatchedHistoryRefreshesLiveLease(t *testing.T) {
	managerPeer(t)
	s := inputFixture(t, true, `"entity":"sensor.demo","state":"on","a":{},"o":{"history_hours":1}`)
	r := s.recv
	if !OpenPanel(0, "sensor.demo", rev1) {
		t.Fatal("missing history panel")
	}
	seen := time.Now().Add(-time.Minute)
	r.manager.seen = seen
	gen, until := r.manager.generation, r.feed.until
	send := func(seq, view int) {
		t.Helper()
		body := fmt.Sprintf(`"op":"history","entity":"sensor.demo","hours":1,"view":%d,`+demoTimeline, view)
		if a := r.Receive(packet(seq, rev1, body)); a.Status != StatusSynced {
			t.Fatal("history interrupted the session")
		}
	}
	send(5, 17)
	if r.manager.seen != seen {
		t.Fatal("unrelated view renewed the lease")
	}
	send(6, 1)
	if !r.manager.seen.After(seen) || r.manager.generation != gen || r.feed.until != until {
		t.Fatal("matched history should refresh only the current manager lease")
	}
	seen = r.manager.seen
	send(7, 1)
	if r.manager.seen != seen {
		t.Fatal("completed request renewed again")
	}
}
