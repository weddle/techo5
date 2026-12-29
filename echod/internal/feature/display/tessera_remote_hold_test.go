//go:build !dot && !spot

package display

import (
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"image"
	"path/filepath"
	"testing"
	"time"
)

func TestTesseraRemoteRepeatStops(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	old := remoteAfter
	t.Cleanup(func() { remoteAfter = old; tessera.Preview(nil, 0, 0) })
	got := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	for _, tc := range []string{"lift", "finger-up", "moved", "sheet", "drawer", "voice", "sleep", "overlay", "card-closed", "card-reopened", "replacement", "lost-lift", "mute"} {
		t.Run(tc, func(t *testing.T) {
			l := tessOneControl("remote.hub", "on", `{}`, `{"tap":"detail"}`, remotePadData)
			tessera.Preview(l, 4, 3)
			if !tessera.OpenPanel(0, "remote.hub", l.Rev) {
				t.Fatal("remote unavailable")
			}
			v, _ := tessera.Current()
			r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
			zones, _ := r.dash()
			cmd := "VOLUME_DOWN"
			if tc == "mute" {
				cmd = "MUTE"
			}
			if tc == "lost-lift" {
				cmd = "DPAD_UP"
			}
			var pt image.Point
			for _, z := range zones {
				if z.ctl == "command:"+cmd {
					pt = z.r.Min.Add(z.r.Max).Div(2)
				}
			}
			if pt == (image.Point{}) {
				t.Fatal("missing command")
			}
			d := &Display{r: r, poke: make(chan struct{}, 1), on: true, dashShowing: true, dashHolds: true}
			d.pageShown = pageID{phase: "idle", dash: true, dashSheet: true}
			d.press = pressState{set: true, down: true, at: pt, page: d.pageShown, seq: 5, since: time.Now()}
			var next func()
			stops := 0
			remoteAfter = func(tick func()) func() {
				next = tick
				return func() { stops++ }
			}
			before := len(got())
			d.tessHold(pt.X, pt.Y)
			d.tileHeld()
			if tc == "mute" {
				d.tessRelease(pt.X, pt.Y)
				if len(got()) != before || next != nil {
					t.Fatal("mute repeated")
				}
				return
			}
			if next == nil || len(got()) != before+1 {
				t.Fatal("hold should send one immediate command")
			}
			next()
			if len(got()) != before+2 {
				t.Fatal("missing second command")
			}
			switch tc {
			case "lift":
				d.tessRelease(pt.X, pt.Y)
			case "finger-up":
				d.fingerDown(false)
			case "moved":
				d.tessMove(pt.X+72, pt.Y)
			case "sheet":
				d.dashFan = &fanSheet{}
			case "drawer":
				d.drawer = true
			case "voice":
				d.pressNow(pageID{phase: "listening"}, time.Now())
			case "sleep":
				d.on = false
			case "overlay":
				d.dashHolds = false
			case "card-closed":
				tessera.PanelNav(0, "remote.hub", l.Rev, "panel-close")
			case "card-reopened":
				tessera.PanelNav(0, "remote.hub", l.Rev, "panel-close")
				tessera.OpenPanel(0, "remote.hub", l.Rev)
			case "replacement":
				tessera.Preview(l, 4, 3)
				tessera.OpenPanel(0, "remote.hub", l.Rev)
			}
			// Even a queued timer firing after Stop cannot send another step.
			tick := next
			next = nil
			tick()
			want := 2
			if tc == "lost-lift" {
				for i := 0; next != nil && i < 10; i++ {
					tick, next = next, nil
					tick()
				}
				want = 5
			}
			if next != nil || len(got()) != before+want || (tc == "lift" && stops != 1) {
				t.Fatalf("unexpected repeat after %s: sent %d", tc, len(got())-before)
			}
			for _, c := range got()[before:] {
				if c.Service != "remote.send_command" || c.Data["command"] != cmd || c.Data["entity_id"] != "remote.hub" || len(c.Data) != 2 || len(c.Templates) != 0 || !c.Secret {
					t.Fatal("wrong held command")
				}
			}
		})
	}
}
