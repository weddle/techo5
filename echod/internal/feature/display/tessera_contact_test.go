//go:build !dot && !spot

package display

import (
	"image"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
)

// Use the same listeners and ordering as Screen.track. ContactUp comes
// before Tap, and only Down(false) ends the gesture.
type contactRig struct {
	*Display
	t         *testing.T
	dashboard *dashboard.Feature
	calls     func() []component.Call
}

func newContactRig(t *testing.T, l *tessera.Layout) *contactRig {
	t.Helper()
	d, f := dashModeRig(t)
	if err := config.Set().Dashboard().Mode(config.DashboardTessera); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Screen().Welcomed(true); err != nil {
		t.Fatal(err)
	}
	tessera.Preview(l, 4, 2)
	d.on, d.view.Phase = true, "idle"
	old := tessAssist
	tessAssist = func() { t.Error("stale contact started Assist") }
	t.Cleanup(func() {
		tessera.Preview(nil, 0, 0)
		tessAssist = old
		touch.Get().SetFollow(false)
		touch.Get().SetHolds(false)
	})
	return &contactRig{d, t, f, tessCalls(t)}
}

func (r *contactRig) show(page string) {
	r.t.Helper()
	if err := r.dashboard.Show(page, "tessera"); err != nil {
		r.t.Fatal(err)
	}
}

func (r *contactRig) paint() {
	s := scene{phase: r.view.Phase, now: time.Now()}
	r.dashScene(&s, false)
	s.popup = r.popupUp()
	r.present(s)
}

func (r *contactRig) present(s scene) {
	r.pressScene(&s, s.now)
	r.r.draw(s)
	r.contextPresented(&s, time.Now())
}

func (r *contactRig) land(p image.Point) {
	r.fingerDown(true)
	r.fingerLanded(touch.Point{X: p.X, Y: p.Y})
	r.panelContact(touch.Contact{Phase: touch.ContactDown, X: p.X, Y: p.Y})
}

func (r *contactRig) lift(p image.Point, k touch.Kind) {
	r.panelContact(touch.Contact{Phase: touch.ContactUp, X: p.X, Y: p.Y})
	r.gesture(touch.Gesture{X: p.X, Y: p.Y, Kind: k})
	r.fingerDown(false)
}

func (r *contactRig) key(ctl string) image.Point {
	r.t.Helper()
	zones, _ := r.r.dash()
	for _, z := range zones {
		if z.ctl == ctl {
			return z.r.Min.Add(z.r.Max).Div(2)
		}
	}
	r.t.Fatalf("missing %q", ctl)
	return image.Point{}
}

func TestTesseraContactCannotChangePages(t *testing.T) {
	for _, scenario := range []string{
		"page", "pending page", "before first paint", "revision", "session",
		"voice", "away and back", "popup", "dock", "clock",
		"before drift", "before slide", "before hold", "during slide",
		"context", "pending context", "pending popup", "pending lamp",
	} {
		t.Run(scenario, func(t *testing.T) {
			l := namedTessLayout()
			r := newContactRig(t, l)
			p := image.Pt(180, 180)
			expected := "light.kitchen"
			switch scenario {
			case "revision", "session", "voice", "away and back", "popup", "pending popup", "during slide":
				expected = "switch.kettle"
			}
			switch scenario {
			case "clock":
			case "during slide", "pending lamp":
				r.show("Home")
			default:
				r.show("Comfort")
			}
			switch scenario {
			case "popup":
				r.popup = &hass.Event{Summary: "Event", Start: time.Now().Add(time.Minute), End: time.Now().Add(time.Hour)}
			case "dock":
				r.tessDock.group = 1
			}
			r.paint()
			if scenario == "popup" && !r.cardAt(p) {
				t.Fatal("event card missing")
			}
			if scenario == "before first paint" {
				r.show("Home")
			}
			r.land(p)
			r.paint()
			end, kind := p, touch.Tap
			move := func(dx int) {
				if kind == touch.Tap {
					r.gesture(touch.Gesture{Kind: touch.Hold, Moved: true, X: p.X, Y: p.Y})
				}
				end, kind = p.Add(image.Pt(dx, 0)), touch.Release
				r.gesture(touch.Gesture{Kind: touch.Drag, X: end.X, Y: end.Y})
			}
			if scenario == "during slide" {
				move(-30)
				move(-90)
				if !r.dashDrag.sliding {
					t.Fatal("slider not started")
				}
			}
			switch scenario {
			case "pending page":
				r.show("Home")
			case "before first paint":
			case "voice":
				r.changed(voice.State{Phase: "listening"})
				r.changed(voice.State{Phase: "idle"})
				r.paint()
			case "away and back":
				r.show("Home")
				r.paint()
				r.show("Comfort")
				r.paint()
			case "popup":
				r.dismissPopup()
				r.paint()
			case "session":
				tessera.Preview(namedTessLayout(), 4, 2)
				r.paint()
			case "revision":
				l.Rev = "abc0123456789abc"
				tessera.Preview(l, 4, 2)
				r.paint()
			case "during slide":
				r.show("Comfort")
				r.paint()
			case "pending popup":
				r.popup = &hass.Event{Summary: "Incoming", Start: time.Now().Add(time.Minute), End: time.Now().Add(time.Hour)}
			case "pending lamp":
				r.openTessLamp(r.tileAt(p.X, p.Y))
				if !r.colorOpen() {
					t.Fatal("did not open light sheet")
				}
			case "context", "pending context":
				result := r.displayRequest(displayRequest{Mode: "tessera", ID: "incoming", Page: "Home", Priority: 90}, time.Now())
				if result.Status != "queued" {
					t.Fatal(result.Status)
				}
				if scenario == "pending context" {
					break
				}
				r.paint()
				if r.contexts.visible == 0 {
					t.Fatal("temporary page not shown")
				}
			default:
				r.show("Home")
				r.paint()
			}
			switch scenario {
			case "before hold":
				r.gesture(touch.Gesture{Kind: touch.Hold, X: p.X, Y: p.Y})
				kind = touch.Release
			case "before drift":
				move(13)
			case "before slide":
				move(30)
				move(90)
			}
			r.lift(end, kind)
			if got := r.calls(); len(got) != 0 || r.colorOpen() != (scenario == "pending lamp") || r.dashDrag.down {
				t.Fatalf("stale contact acted, %v, sheet %t, dragging %t", got, r.colorOpen(), r.dashDrag.down)
			}
			if scenario == "pending popup" {
				r.dismissPopup()
			}
			if scenario == "pending lamp" {
				r.dashColor = nil
			}
			if scenario == "context" && r.contexts.visible == 0 {
				t.Fatal("old contact took over temporary view")
			}
			r.paint()
			r.land(p)
			r.paint()
			r.lift(p, touch.Tap)
			if got := r.calls(); len(got) != 1 || got[0].Data["entity_id"] != expected {
				t.Fatalf("fresh tap sent %v", got)
			}
			if scenario == "context" && (r.contexts.active != 0 || r.tessPage != 0) {
				t.Fatal("fresh contact did not take over temporary view")
			}
		})
	}
}

func TestTesseraContactKeepsItsPickerChoice(t *testing.T) {
	for _, presented := range []bool{false, true} {
		name := "failed frame"
		if presented {
			name = "presented frame"
		}
		t.Run(name, func(t *testing.T) {
			l := tessOneControl("select.input", "HDMI1", `{"options":["HDMI1","HDMI2","USB","TV"]}`, "{}", "")
			r := newContactRig(t, l)
			r.show("Home")
			if !tessera.OpenPanel(0, l.Tiles[0].Entity, l.Rev) {
				t.Fatal("picker missing")
			}
			r.paint()
			p := r.key("choice:HDMI2")
			r.land(p)
			// Reorder the displayed options without replacing the receiver.
			// Both choices are still valid commands on the same tile.
			s := evalDashScene(r.Display)
			choices := s.tessera.Panel.Tile.Choices
			choices[1], choices[3] = choices[3], choices[1]
			if presented {
				r.present(s)
			} else {
				r.r.draw(s)
			}
			if z := r.tileAt(p.X, p.Y); z == nil || z.ctl != "choice:TV" {
				t.Fatalf("replacement key %v", z)
			}
			r.lift(p, touch.Tap)
			if !presented {
				if got := r.calls(); len(got) != 1 || got[0].Data["option"] != "HDMI2" {
					t.Fatalf("unpresented picker changed a tap, got %v", got)
				}
				return
			}
			if len(r.calls()) != 0 {
				t.Fatal("tap transferred to TV")
			}
			r.land(p)
			r.lift(p, touch.Tap)
			if got := r.calls(); len(got) != 1 || got[0].Data["option"] != "TV" {
				t.Fatalf("fresh choice sent %v", got)
			}
		})
	}
}

func TestTesseraContactFreshGestures(t *testing.T) {
	t.Run("moved and repeated tap", func(t *testing.T) {
		r := newContactRig(t, namedTessLayout())
		r.show("Comfort")
		r.paint()
		p, end := image.Pt(120, 140), image.Pt(133, 140)
		r.land(p)
		r.gesture(touch.Gesture{Kind: touch.Hold, X: p.X, Y: p.Y, Moved: true})
		r.gesture(touch.Gesture{Kind: touch.Drag, X: end.X, Y: end.Y})
		r.paint()
		r.lift(end, touch.Release)
		r.land(p)
		r.lift(p, touch.Tap)
		r.dashGesture(touch.Gesture{Kind: touch.Tap, X: p.X, Y: p.Y})
		if got := r.calls(); len(got) != 3 {
			t.Fatalf("drift, repeated and synthetic taps sent %v", got)
		}
	})
	t.Run("slide", func(t *testing.T) {
		r := newContactRig(t, namedTessLayout())
		r.show("Home")
		r.paint()
		p, end := image.Pt(180, 140), image.Pt(90, 140)
		r.land(p)
		r.gesture(touch.Gesture{Kind: touch.Hold, X: p.X, Y: p.Y, Moved: true})
		for _, x := range []int{150, end.X} {
			r.gesture(touch.Gesture{Kind: touch.Drag, X: x, Y: end.Y})
			r.paint()
		}
		r.lift(end, touch.Release)
		if got := r.calls(); len(got) != 1 || got[0].Service != "light.turn_on" {
			t.Fatalf("level slide sent %v", got)
		}
	})
	t.Run("hold then choose a white", func(t *testing.T) {
		r := newContactRig(t, sheetLayout())
		r.show("Home")
		r.paint()
		p := image.Pt(120, 140)
		r.land(p)
		r.gesture(touch.Gesture{Kind: touch.Hold, X: p.X, Y: p.Y})
		r.paint()
		r.lift(p, touch.Release)
		if !r.colorOpen() || len(r.calls()) != 0 {
			t.Fatal("release acted on newly opened sheet")
		}
		white := lampZone(t, r.Display, colorPartWhite).r
		p = white.Min.Add(white.Max).Div(2)
		r.land(p)
		r.paint()
		r.lift(p, touch.Tap)
		if got := r.calls(); len(got) != 1 || got[0].Service != "light.turn_on" || got[0].Templates["color_temp_kelvin"] == "" {
			t.Fatalf("white tap sent %v", got)
		}
		// Renderer hit boxes can change even when the device never
		// presents the new frame. Do not let a tap dismiss the sheet.
		r.paint()
		r.land(p)
		s := evalDashScene(r.Display)
		s.dashColor, s.lamp = nil, nil
		r.r.draw(s)
		r.lift(p, touch.Tap)
		if !r.colorOpen() || len(r.calls()) != 1 {
			t.Fatal("failed frame redirected a tap")
		}
	})
}

func TestTesseraContactPartialCard(t *testing.T) {
	for _, scenario := range []string{"outside", "inside", "replacement"} {
		t.Run(scenario, func(t *testing.T) {
			r := newContactRig(t, namedTessLayout())
			r.show("Comfort")
			event := func(title string) *hass.Event {
				return &hass.Event{Summary: title, Start: time.Now().Add(time.Minute), End: time.Now().Add(time.Hour)}
			}
			r.popup = event("First")
			r.paint()
			p := image.Pt(180, 180)
			if scenario == "outside" {
				p.X = 100
			}
			if r.cardAt(p) != (scenario != "outside") {
				t.Fatal("wrong card bounds")
			}
			dismissed := make(chan string, 1)
			send := sendPopupDismissed
			sendPopupDismissed = func(id string) { dismissed <- id }
			t.Cleanup(func() { sendPopupDismissed = send })
			r.land(p)
			if scenario == "replacement" {
				r.popup = event("Next")
			}
			r.paint()
			card := r.popup
			r.lift(p, touch.Tap)
			if r.popup == nil {
				select {
				case id := <-dismissed:
					if id != popupMatch(*card) {
						t.Fatal("wrong calendar event")
					}
				case <-time.After(2 * time.Second):
					t.Fatal("missing dismissal")
				}
			}
			if (r.popup == nil) != (scenario == "inside") {
				t.Fatal("only a fresh tap on the card should dismiss it")
			}
			if calls := r.calls(); scenario == "outside" {
				if len(calls) != 1 || calls[0].Data["entity_id"] != "switch.kettle" {
					t.Fatalf("tap on uncovered tile sent %v", calls)
				}
			} else if len(calls) != 0 {
				t.Fatal("tap on card reached underlying tile")
			}
		})
	}
}

func TestTesseraContactBeforeNextFrame(t *testing.T) {
	t.Run("same service and revision, new parameters", func(t *testing.T) {
		old := tessOneControl("light.desk", "on", "{}", `{"tap":"action","act":{"s":"light.turn_on","d":[["effect","Night"]]}}`, "")
		next := tessOneControl("light.desk", "on", "{}", `{"tap":"action","act":{"s":"light.turn_on","d":[["effect","Party"]]}}`, "")
		r := newContactRig(t, old)
		r.show("Home")
		r.paint()
		p := image.Pt(120, 140)
		if z := r.tileAt(p.X, p.Y); z == nil || z.tessService != "light.turn_on" {
			t.Fatal("missing action")
		}
		tessera.Preview(next, 4, 2)
		r.land(p)
		r.lift(p, touch.Tap)
		if got := r.calls(); len(got) != 0 {
			t.Fatalf("used replacement parameters %v", got)
		}
		r.paint()
		r.land(p)
		r.lift(p, touch.Tap)
		if got := r.calls(); len(got) != 1 || got[0].Data["effect"] != "Party" {
			t.Fatalf("replacement tap sent %v", got)
		}
	})
	t.Run("reopened picker", func(t *testing.T) {
		l := tessOneControl("select.input", "HDMI1", `{"options":["HDMI1","HDMI2","TV"]}`, "{}", "")
		r := newContactRig(t, l)
		r.show("Home")
		open := func() {
			if !tessera.OpenPanel(0, l.Tiles[0].Entity, l.Rev) {
				t.Fatal("missing picker")
			}
		}
		open()
		r.paint()
		p := r.key("choice:HDMI2")
		tessera.PanelNav(0, l.Tiles[0].Entity, l.Rev, "panel-close")
		open()
		r.land(p)
		r.lift(p, touch.Tap)
		if len(r.calls()) != 0 {
			t.Fatal("touch on old picker reached a new one")
		}
		r.paint()
		r.land(p)
		r.lift(p, touch.Tap)
		if got := r.calls(); len(got) != 1 || got[0].Data["option"] != "HDMI2" {
			t.Fatalf("fresh picker sent %v", got)
		}
	})
}
