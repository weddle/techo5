//go:build !dot && !spot

package tessera

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

func TestTesseraDirectConfirmationBoundary(t *testing.T) {
	for _, change := range []string{"connection", "hello", "permission", "no intervening frame", "unchanged"} {
		t.Run(change, func(t *testing.T) {
			got := calls(t)
			leave := managerPeer(t)
			r, _ := newTestReceiver(t)
			hello(t, r)
			for i, msg := range []string{
				`"op":"begin","pages":1,"tiles":1`,
				`"op":"page","p":0,"title":"Home"`,
				`"op":"tile","i":0,"slot":0,"entity":"lock.front","state":"locked"`,
				`"op":"commit"`,
			} {
				if a := r.Receive(packet(i+1, rev1, msg)); i == 3 && a.Status != StatusSynced {
					t.Fatal(a.Status)
				}
			}
			s := newScreen(r, grid{columns: 4, rows: 2})
			now := time.Now()
			armed := func() bool { return s.View(now).Pages[0].Tiles[0].Confirm }
			s.Tap(0, "lock.front", now)
			if !armed() || len(got()) != 0 {
				t.Fatal("expected an initial confirmation")
			}
			switch change {
			case "connection":
				leave()
				managerPeer(t)
			case "hello", "no intervening frame":
				hello(t, r)
			case "permission":
				r.managerEnabled(true)
			case "unchanged":
				r.Receive(packet(5, rev1, `"op":"ping"`))
			}
			now = now.Add(time.Second)
			if change != "unchanged" {
				if change != "no intervening frame" && armed() {
					t.Error("confirmation crossed the boundary")
				}
				s.Tap(0, "lock.front", now)
				if !armed() || len(got()) != 0 {
					t.Fatal("a first tap after reconnect confirmed an earlier action")
				}
			}
			now = now.Add(time.Second)
			s.Tap(0, "lock.front", now)
			if armed() || len(got()) != 1 {
				t.Fatal("a pair in the same session should act once")
			}
		})
	}
}

func TestTesseraConfirmationWindow(t *testing.T) {
	const entity = "lock.front"
	for _, tc := range []struct {
		after time.Duration
		want  bool
	}{
		{600 * time.Millisecond, true},
		{4*time.Second - time.Nanosecond, true},
		{4 * time.Second, false},
	} {
		t.Run(tc.after.String(), func(t *testing.T) {
			got := calls(t)
			s := screenOf(t, [5]string{entity, "locked", "{}", "{}", ""})
			first := time.Now()
			s.Tap(0, entity, first)
			for _, gap := range []time.Duration{0, 100 * time.Millisecond, 600*time.Millisecond - time.Nanosecond} {
				at := first.Add(gap)
				s.Tap(0, entity, at)
				if len(got()) != 0 || !s.View(at).Pages[0].Tiles[0].Confirm {
					t.Fatalf("contact at %v consumed the first tap", gap)
				}
			}
			at := first.Add(tc.after)
			s.Tap(0, entity, at)
			if !tc.want {
				if len(got()) != 0 || !s.View(at).Pages[0].Tiles[0].Confirm {
					t.Fatal("a bounce extended the original deadline")
				}
				at = at.Add(600 * time.Millisecond)
				s.Tap(0, entity, at)
			}
			if c := got(); len(c) != 1 || c[0].Service != "lock.unlock" || s.View(at).Pages[0].Tiles[0].Confirm {
				t.Fatal("a deliberate confirmation must act exactly once")
			}
		})
	}
}

func TestTesseraConfirmEnergyTakesFocus(t *testing.T) {
	got := calls(t)
	keyedLampPeer(t, 1)
	r := lampReceiver(t)
	r.managerEnabled(true)
	hello(t, r)
	for i, msg := range []string{
		`"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":4`,
		`"op":"page","p":0,"title":"Home"`,
		`"op":"tile","i":0,"slot":0,"entity":"lock.front","state":"locked","a":{},"o":{}`,
		`"op":"tile","i":1,"slot":1,"entity":"light.desk","state":"on","a":{"brightness":128},"o":{}`,
		`"op":"tile","i":2,"slot":4,"entity":"screen.energy","state":"ok","a":{},"o":{},"x":` + houseFlow,
		`"op":"tile","i":3,"slot":2,` + demoTodo,
		`"op":"commit"`,
	} {
		rc := r.Receive(packet(i+1, rev1, msg))
		if i < 6 && rc.Status != StatusLoading || i == 6 && rc.Status != StatusSynced {
			t.Fatalf("bad fixture packet %d %s", i, rc.Status)
		}
	}
	s := current.Load()
	now := time.Now()
	raw := r.Layout().Tiles[1]
	level := 75.
	s.hold(1, raw, rev1, pending{level: &level, state: "on"}, now)
	s.Tap(0, "lock.front", now)
	var sent []string
	t.Cleanup(component.Fire.Listen(func(e component.Event) { sent = append(sent, e.Name) }))
	v := s.View(now)
	grant := v.Pages[0].Tiles[2].EnergyLink()
	if !v.Pages[0].Tiles[0].Confirm || grant == 0 || OpenEnergy(2, "screen.energy", rev1, grant+1, "") || !s.View(now).Pages[0].Tiles[0].Confirm {
		t.Fatal("invalid opening changed focus")
	}
	if !OpenEnergy(2, "screen.energy", rev1, grant, "") {
		t.Fatal("energy panel unavailable")
	}
	PanelNav(2, "screen.energy", rev1, cardEnergy(t, s).Key("back"))
	v = s.View(now)
	if v.Panel != nil || v.Pages[0].Tiles[0].Confirm || v.Pages[0].Tiles[1].Level.Value != level {
		t.Fatal("focus must clear only confirmations")
	}
	s.Tap(0, "lock.front", now)
	if len(got()) != 0 || len(sent) != 1 || sent[0] != "esphome.screen_energy" || !s.View(now).Pages[0].Tiles[0].Confirm {
		t.Fatal("stale confirmation or unexpected event")
	}
	// The inline Add shortcut enters an editor without going through OpenPanel.
	grant, add, _ := v.Pages[0].Tiles[3].TaskAccess()
	if !add || grant == 0 {
		t.Fatal("missing task permission")
	}
	Task(3, "todo.notes", rev1, "edit:start", grant)
	v = s.View(now)
	if v.Panel == nil || v.Panel.Editor == nil || v.Pages[0].Tiles[0].Confirm || v.Pages[0].Tiles[1].Level.Value != level || len(sent) != 1 || len(got()) != 0 {
		t.Fatal("editor did not break the pair of taps")
	}
}
