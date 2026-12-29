//go:build !dot && !spot

package display

import (
	"image"
	"net"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hapeers"
)

// This is the API's in-memory peer registry. The same address reconnects
// without a redraw, change of panel, or change of layout in between.
func reconnectAlarmPeer(t *testing.T) func() {
	t.Helper()
	addr := &net.TCPAddr{IP: net.IPv4(192, 0, 2, 19)}
	leave := hapeers.Default.Joined(addr)
	t.Cleanup(func() { leave() })
	return func() {
		leave()
		leave = hapeers.Default.Joined(addr)
	}
}

func TestTesseraAlarmDraftPeerChange(t *testing.T) {
	for _, test := range []string{"enter", "automatic", "first-choice", "before-send", "old-frame"} {
		t.Run(test, func(t *testing.T) {
			rejoin := reconnectAlarmPeer(t)
			d, _ := wakeRig(t, true)
			d.on = true
			defer d.alarmDrop()
			calls := 0
			alarmSecret = func(_, _, _ string, _ func(error)) { calls++ }
			alarmLink = func(_, _, _ string) { t.Fatal("unexpected uncoded action") }
			state := "disarmed"
			if test == "automatic" || test == "old-frame" {
				state = "pending"
			}
			l := alarmLayout(map[string]string{house1: state}, nil)
			if test == "automatic" || test == "first-choice" {
				l.Tiles[0].O = []byte(`{"send_after":4}`)
			}
			tessera.Preview(l, 4, 2)
			reconnect := func() {
				// Keep the process-wide display's asynchronous redraw out of
				// this test. Our sheet sees the identical committed layout.
				tessera.Preview(nil, 0, 0)
				rejoin()
				tessera.Preview(l, 4, 2)
			}
			if state == "pending" {
				d.alarmWakeCheck()
			} else {
				d.tessSheet(&dashTile{entity: house1, tess: 1, tessRev: l.Rev})
			}
			s := up(d)
			view := func() *alarmView {
				t.Helper()
				v := d.alarmViewNow()
				if v == nil || !v.keypad || len(v.buttons) == 0 || !v.buttons[0].coded {
					t.Fatal("expected the test keypad")
				}
				return v
			}
			choose := func(v *alarmView) { d.alarmButton(s, v, v.buttons[0], alarmClock()) }
			key := func(v *alarmView) { d.alarmKey(s, v, alarmKeys[0], alarmClock()) }
			if state == "disarmed" && test != "first-choice" {
				choose(view())
			}
			n := 3
			if test == "first-choice" {
				n++ // without a chosen mode, the final digit waits for a choice
			}
			for range n {
				key(view())
			}
			v := view()
			if v.digits != n || calls != 0 {
				t.Fatal("draft was not held")
			}
			if test != "before-send" {
				reconnect()
			}
			switch test {
			case "automatic":
				key(v)
			case "first-choice":
				choose(v)
			case "before-send":
				// The link changes during the last route check, after the
				// original panel data and choice have already been read.
				original := alarmEncrypted
				alarmEncrypted = func() bool {
					alarmEncrypted = original
					reconnect()
					return true
				}
				d.alarmKey(s, v, "enter", alarmClock())
			case "old-frame":
				box := image.Rect(0, 0, 44, 44)
				d.r.setAlarmFor([]mediaZone{{r: box, kind: alarmPartKey}}, box, nil, v.input())
				d.alarmTap(22, 22)
			default:
				d.alarmKey(s, v, "enter", alarmClock())
			}
			fresh := view()
			if calls != 0 || fresh.digits != 0 || len(codeOf(s)) != 0 ||
				state == "disarmed" && fresh.chosen != "" {
				t.Fatal("a previous connection's input survived or was submitted")
			}
			// A fresh choice and keypad on this connection still work.
			if state == "disarmed" && test != "first-choice" {
				choose(fresh)
			}
			for range 4 {
				key(view())
			}
			if test == "first-choice" {
				choose(view())
			} else if !fresh.sends {
				d.alarmKey(s, view(), "enter", alarmClock())
			}
			if calls != 1 || len(codeOf(s)) != 0 {
				t.Fatal("fresh input did not submit exactly once")
			}
		})
	}
}

func TestDrawnAlarmDraftUnaffectedByTesseraPeer(t *testing.T) {
	reconnect := reconnectAlarmPeer(t)
	panel := house("armed_home", "number", true)
	fakeAlarm(t, &panel, true)
	s := &alarmSheet{entity: panel.Entity}
	d := &Display{}
	d.alarmKey(s, s.view(panel, alarmClock()), alarmKeys[0], alarmClock())
	reconnect()
	if v := s.view(panel, alarmClock()); v.digits != 1 {
		t.Fatal("unrelated connection change interrupted the drawn dashboard's keypad")
	}
}
