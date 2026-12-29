//go:build !dot && !spot

package tessera

import (
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const climateBody = `"entity":"climate.demo","state":"heat_cool","a":` + rangeAttrs
const climateTile = climateBody + `,"o":{"controls":"setpoint"}`

func TestClimateRangeRequiresReport(t *testing.T) {
	const id = "climate.demo"
	for _, event := range []string{"expired", "ping", "bar", "partial", "availability", "anonymous", "hello", "restore", "transfer", "overlap", "same targets"} {
		t.Run(event, func(t *testing.T) {
			leave := managerPeer(t)
			s := inputFixture(t, false, climateTile)
			got := recordActions(s)
			r := s.recv
			step := func() *ClimateStep { return s.View(time.Now()).Pages[0].Tiles[0].Comfort.Stepper }
			old := step()
			if old == nil || !OpenPanel(0, id, rev1) {
				t.Fatal("missing initial control")
			}
			send := func(body string) {
				t.Helper()
				if a := r.Receive(packet(int(r.seq)+1, rev1, body)); a.Status != StatusSynced {
					t.Fatalf("update failed: %s", a.Status)
				}
			}
			switch event {
			case "expired", "ping", "bar", "same targets":
				// No frame between the missed heartbeat and its recovery.
				r.feed.until = time.Now()
				switch event {
				case "ping":
					send(`"op":"ping"`)
				case "bar":
					send(`"op":"bar","p":0,"items":[{"k":"clock"}]`)
				case "same targets":
					send(`"op":"state","i":0,` + climateBody)
				}
			case "partial", "availability":
				if event == "availability" {
					send(`"op":"state","i":0,"entity":"climate.demo","state":"unavailable"`)
				}
				send(`"op":"state","i":0,"entity":"climate.demo","state":"heat_cool"`)
			case "anonymous":
				send(`"op":"state","i":0,"state":"heat_cool","a":` + rangeAttrs)
			case "hello":
				hello(t, r)
			case "restore":
				r.Restore(r.Layout())
			case "transfer":
				if a := r.Receive(packet(5, rev2, `"op":"begin","pages":1,"tiles":1`)); a.Status != StatusLoading {
					t.Fatal("replacement layout did not start")
				}
			case "overlap":
				other := overlapPeer(t)
				leave()
				managerPeer(t)
				other()
			}
			if event != "same targets" {
				Control(0, id, "range:low:up")
			}
			PanelNav(0, id, rev1, "panel-close")
			old.Press(0, id, rev1, "range-up")
			if event != "same targets" {
				step().Press(0, id, rev1, "range-up")
			}
			if len(got()) != 0 {
				t.Fatal("cached pair reached Home Assistant")
			}
			switch event {
			case "hello", "restore":
				if event == "restore" {
					hello(t, r)
				}
				// The sender can retain acknowledged states across sessions.
				// Require an actual transfer for the old revision.
				if a := r.Receive(packet(1, rev1, `"op":"begin","pages":1,"tiles":1`)); a.Status != StatusLoading || a.Applied {
					t.Fatalf("reused cached targets: %s", a.Status)
				}
				return
			case "transfer", "overlap":
				return
			case "same targets":
				step().Press(0, id, rev1, "range-up")
			default:
				send(`"op":"state","i":0,` + strings.Replace(climateBody, "24.5", "26.5", 1))
				step().Press(0, id, rev1, "range-up")
				if len(got()) == 1 && got()[0].Templates["target_temp_high"] != "{{ 26.5 }}" {
					t.Fatal("fresh high target overwritten")
				}
			}
			if len(got()) != 1 {
				t.Fatal("a fresh pair did not restore controls")
			}
		})
	}
}

func TestClimateRangePanelOnly(t *testing.T) {
	managerPeer(t)
	s := inputFixture(t, false, climateBody+`,"o":{"tap":"detail","inline":"none"}`)
	got := recordActions(s)
	const id = "climate.demo"
	if !OpenPanel(0, id, rev1) || s.View(time.Now()).Panel.Tile.Comfort.Stepper != nil {
		t.Fatal("missing detail-only card")
	}
	s.recv.feed.until = time.Now()
	if c := s.View(time.Now()).Panel.Tile.Comfort; c.Low == nil || c.High == nil || c.Range != nil {
		t.Fatal("expired pair should be read-only")
	}
	PanelNav(0, id, rev1, "panel-high")
	Control(0, id, "range:high:down")
	if len(got()) != 0 {
		t.Fatal("expired low endpoint reused")
	}
	if a := s.recv.Receive(packet(5, rev1, `"op":"state","i":0,`+strings.Replace(climateBody, "18.5", "20.5", 1))); a.Status != StatusSynced {
		t.Fatal(a.Status)
	}
	Control(0, id, "range:high:down")
	if len(got()) != 1 || got()[0].Templates["target_temp_low"] != "{{ 20.5 }}" || got()[0].Templates["target_temp_high"] != "{{ 24 }}" {
		t.Fatal("a fresh detail-only pair should be usable")
	}
}

func TestClimateRangeSessionAtReservation(t *testing.T) {
	s := inputFixture(t, false, climateTile)
	r := s.recv
	r.connected = func() bool { return true }
	r.noteReading("commit", time.Now())
	got := recordActions(s)
	chip := s.View(time.Now()).Pages[0].Tiles[0].Comfort.Stepper
	waiting, done := make(chan struct{}), make(chan struct{})
	r.connected = func() bool {
		select {
		case <-waiting:
		default:
			s.mu.Lock()
			close(waiting)
		}
		return true
	}
	go func() {
		chip.Press(0, "climate.demo", rev1, "range-up")
		close(done)
	}()
	select {
	case <-waiting:
	case <-done:
		t.Fatal("press missed the feed check")
	}
	renewed := make(chan struct{})
	go func() {
		hello(t, r)
		close(renewed)
	}()
	select {
	case <-renewed:
	case <-time.After(3 * time.Second):
		t.Error("a press blocked the receiver")
	}
	s.mu.Unlock()
	<-renewed
	<-done
	if len(got()) != 0 {
		t.Fatal("a new session intervened before reservation")
	}
}

func TestClimateRangeUnconfirmed(t *testing.T) {
	const id = "climate.demo"
	for _, reason := range []string{"accepted", "no reply", "no answer", "navigation", "superseded"} {
		t.Run(reason, func(t *testing.T) {
			managerPeer(t)
			s := inputFixture(t, false, climateTile)
			got := recordActions(s)
			if !OpenPanel(0, id, rev1) {
				t.Fatal("no range panel")
			}
			first := time.Now()
			if reason == "accepted" || reason == "no reply" {
				first = first.Add(-pendingFor - time.Second)
			}
			s.Control(0, id, "range:low:up", first)
			if len(got()) != 1 || got()[0].Templates["target_temp_low"] != "{{ 19 }}" {
				t.Fatal("initial low adjustment missing")
			}
			switch reason {
			case "accepted":
				got()[0].Reply(nil, nil)
			case "no answer":
				got()[0].Reply(nil, component.ErrNoAnswer)
			case "navigation":
				got()[0].Reply(nil, nil)
				CancelPending()
				if !OpenPanel(0, id, rev1) {
					t.Fatal("could not reopen panel")
				}
			case "superseded":
				Control(0, id, "mode:heat")
				if len(got()) != 2 || got()[1].Service != "climate.set_hvac_mode" {
					t.Fatal("mode control did not supersede the range preview")
				}
			}
			count := len(got())
			PanelNav(0, id, rev1, "panel-high")
			Control(0, id, "range:high:down")
			PanelNav(0, id, rev1, "panel-close")
			s.View(time.Now()).Pages[0].Tiles[0].Comfort.Stepper.Press(0, id, rev1, "range-down")
			if len(got()) != count {
				t.Fatal("a high adjustment reused the unconfirmed low")
			}
			// Even an unchanged pair is authoritative once explicitly
			// reported after local feedback has ended.
			if a := s.recv.Receive(packet(5, rev1, `"op":"state","i":0,`+climateBody)); a.Status != StatusSynced {
				t.Fatal(a.Status)
			}
			s.View(time.Now()).Pages[0].Tiles[0].Comfort.Stepper.Press(0, id, rev1, "range-down")
			if len(got()) != count+1 || got()[count].Templates["target_temp_low"] != "{{ 18.5 }}" || got()[count].Templates["target_temp_high"] != "{{ 24 }}" {
				t.Fatal("a full report did not restore the pair")
			}
		})
	}
}

func TestClimateRangeRepeatedEntity(t *testing.T) {
	const id = "climate.demo"
	for _, conflict := range []string{"different", "unavailable", "partial", "pending"} {
		t.Run(conflict, func(t *testing.T) {
			managerPeer(t)
			r, _ := newTestReceiver(t)
			hello(t, r)
			for n, body := range []string{
				`"op":"begin","pages":2,"tiles":2`,
				`"op":"page","p":0`, `"op":"page","p":1`,
				`"op":"tile","i":0,"slot":0,` + climateTile,
				`"op":"tile","i":1,"slot":8,` + climateTile,
				`"op":"commit"`,
			} {
				a := r.Receive(packet(n+1, rev1, body))
				if n < 5 && a.Status != StatusLoading || n == 5 && a.Status != StatusSynced {
					t.Fatal(a.Status)
				}
			}
			s := newScreen(r, grid{columns: 4, rows: 2})
			old := current.Swap(s)
			t.Cleanup(func() { current.Store(old) })
			got := recordActions(s)
			step := func(page int) *ClimateStep {
				return s.view(time.Now(), page).Pages[page].Tiles[0].Comfort.Stepper
			}
			send := func(body string) {
				t.Helper()
				if a := r.Receive(packet(int(r.seq)+1, rev1, `"op":"state",`+body)); a.Status != StatusSynced {
					t.Fatal(a.Status)
				}
			}
			oldStep := step(0)
			if oldStep == nil {
				t.Fatal("matching reports disabled the grid")
			}
			updated := strings.Replace(climateBody, "24.5", "25", 1)
			switch conflict {
			case "different":
				send(`"i":1,` + updated)
			case "unavailable":
				send(`"i":1,"entity":"climate.demo","state":"unavailable","a":{}`)
			case "partial":
				send(`"i":1,"entity":"climate.demo","state":"heat_cool"`)
			case "pending":
				step(1).Press(1, id, rev1, "range-switch")
				step(1).Press(1, id, rev1, "range-up")
				if len(got()) != 1 || got()[0].Templates["target_temp_high"] != "{{ 25 }}" {
					t.Fatal("missing initial high adjustment")
				}
				got()[0].Reply(nil, nil)
			}
			count := len(got())
			oldStep.Press(0, id, rev1, "range-up")
			step(0).Press(0, id, rev1, "range-up")
			if !OpenPanel(0, id, rev1) {
				t.Fatal("missing detail")
			}
			Control(0, id, "range:low:up")
			if len(got()) != count {
				t.Fatal("a conflicting tile on a hidden page was ignored")
			}
			send(`"i":1,` + updated)
			send(`"i":0,` + strings.Replace(updated, `"current_temperature":21`, `"current_temperature":22`, 1))
			Control(0, id, "range:low:up")
			if len(got()) != count+1 || got()[count].Templates["target_temp_high"] != "{{ 25 }}" {
				t.Fatal("matching endpoints did not restore the controls")
			}
		})
	}
}
