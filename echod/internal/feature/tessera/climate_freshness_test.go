//go:build !dot && !spot

package tessera

import (
	"strings"
	"testing"
	"time"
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
