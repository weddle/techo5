//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
)

func dockRig(t *testing.T, l *tessera.Layout) *Display {
	t.Helper()
	d, _ := dashModeRig(t)
	if err := config.Set().Dashboard().Mode(config.DashboardTessera); err != nil {
		t.Fatal(err)
	}
	tessera.Preview(l, 4, 2)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	if !d.openDashboard() {
		t.Fatal("could not open test dashboard")
	}
	old := tessAssist
	tessAssist = func() { t.Error("navigation started Assist") }
	calls := tessCalls(t)
	t.Cleanup(func() {
		tessAssist = old
		if got := calls(); len(got) != 0 {
			t.Errorf("navigation sent %d service calls", len(got))
		}
	})
	drawDockScene(t, d)
	return d
}

func drawDockScene(t *testing.T, d *Display) {
	t.Helper()
	s := evalDashScene(d)
	if !s.showDash || !s.tessOn {
		t.Fatal("missing dashboard")
	}
	s.now = time.Now()
	d.r.draw(s)
}

func dockDrag(d *Display, a, b image.Point) {
	d.dashGesture(touch.Gesture{Kind: touch.Hold, X: a.X, Y: a.Y, Moved: true})
	d.dashGesture(touch.Gesture{Kind: touch.Drag, X: b.X, Y: b.Y, Moved: true})
	d.dashGesture(touch.Gesture{Kind: touch.Release, X: b.X, Y: b.Y})
}

func dockHit(t *testing.T, d *Display, ctl string, page int) *dashTile {
	t.Helper()
	zones, _ := d.r.dash()
	for i, z := range zones {
		if z.ctl == ctl && z.page == page+1 {
			return &zones[i]
		}
	}
	t.Fatalf("no %q on page index %d", ctl, page)
	return nil
}

func TestTessDockChoicesAndLinks(t *testing.T) {
	l := namedTessLayout()
	l.Pages[1].Dock = new(false)
	l.Pages[2].Dock = new(true)
	l.Pages = append(l.Pages, tessera.Page{P: 3, ID: "ffff123456780001", Title: "Study", Icon: []byte("\"mdi:home\"")})
	l.Begin.Pages = len(l.Pages)
	d := dockRig(t, l)
	meta, _ := tessera.Pages()
	v, _ := tessera.Current()
	for _, p := range []tessera.View{meta, v} {
		if !slices.Equal(tessPageChoices(p, false), []int{0, 1, 3}) || !slices.Equal(tessPageChoices(p, true), []int{0, 3}) {
			t.Fatal("legacy, excluded and hidden pages should have independent visibility")
		}
		*p.Pages[1].Dock = true
	}
	v, _ = tessera.Current()
	if *v.Pages[1].Dock || v.Pages[3].Icon != "home" {
		t.Fatal("page metadata lost or mutated through a view")
	}
	d.tessTap(d.r.w/2, d.r.h-3)
	drawDockScene(t, d)
	if d.tessDock.group != 1 {
		t.Fatal("dots did not open chooser")
	}
	zones, _ := d.r.dash()
	for _, z := range zones {
		if z.tess != 0 || z.adjust != nil || z.ctl == "dock-pick" && (z.page == 2 || z.page == 3) {
			t.Fatalf("leaked target in chooser: %+v", z)
		}
	}
	key := dockHit(t, d, "dock-pick", 3)
	d.tessTap(key.r.Min.X+4, key.r.Min.Y+4)
	if d.tessPage != 3 || d.tessDock.group != 0 {
		t.Fatal("pick did not navigate and close")
	}
	d.tessTapZone(key) // previous frame is still visible
	if err := d.tessShowPage("Comfort"); err != nil || d.tessPage != 1 {
		t.Fatal("hidden page not reachable by name")
	}
	if err := d.tessShowPage("Detail"); err != nil {
		t.Fatal(err)
	}
	drawDockScene(t, d)
	dockDrag(d, image.Pt(560, 210), image.Pt(250, 210))
	if d.tessPage != 2 {
		t.Fatal("detail became a sequential page")
	}
	d.tessTap(160, d.r.h-2)
	if d.tessPage != 1 {
		t.Fatal("Back lost the page used to reach the detail")
	}
}

func TestTessDockNavigationAndInterruption(t *testing.T) {
	l := namedTessLayout()
	l.Begin.Home = 1
	d := dockRig(t, l)
	if err := d.tessShowPage("@previous"); err != nil {
		t.Fatal(err)
	}
	drawDockScene(t, d)
	bottom := image.Pt(d.r.w/2, d.r.h-1)
	inside := bottom.Sub(image.Pt(0, 170))
	up := func() { dockDrag(d, bottom, inside); drawDockScene(t, d) }
	up()
	if d.tessDock.group != 1 || d.tessPage != 0 {
		t.Fatal("bottom swipe did not open over the current page")
	}
	d.tessTap(96, 92) // backdrop over a real light
	if d.tessDock.group != 0 || d.tessPage != 0 {
		t.Fatal("backdrop selected a destination")
	}
	drawDockScene(t, d)
	up()
	up()
	if d.tessDock.group != 0 || d.tessPage != 1 {
		t.Fatal("second swipe missed configured Home")
	}
	up()
	dockDrag(d, inside, bottom)
	if d.tessDock.group != 0 || d.tessPage != 1 {
		t.Fatal("downward drag failed to dismiss")
	}
	drawDockScene(t, d)
	up()
	late := dockHit(t, d, "dock-pick", 0)
	l.Rev = "abababababababab"
	tessera.Preview(l, 4, 2)
	d.tessTapZone(late)
	drawDockScene(t, d)
	if d.tessPage != 1 || d.tessDock.group != 0 {
		t.Fatal("old chooser survived replacement")
	}
	up()
	if err := d.tessShowPage("@home"); err != nil || d.tessDock.group != 0 {
		t.Fatal("explicit page selection did not close chooser")
	}
	drawDockScene(t, d)
	up()
	d.dashGesture(touch.Gesture{Kind: touch.Hold, X: bottom.X, Y: bottom.Y, Moved: true})
	d.changed(voice.State{Phase: "listening"})
	d.dashGesture(touch.Gesture{Kind: touch.Release, X: inside.X, Y: inside.Y})
	if d.tessDock.group != 0 || d.tessPage != 1 {
		t.Fatal("preempted gesture acted under voice")
	}
}

func TestTessDockChooserHasASharedButton(t *testing.T) {
	for _, size := range []image.Point{{240, 240}, {800, 480}, {1280, 800}, {600, 1024}, {1920, 1080}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		v := tessera.View{Pages: make([]tessera.PageView, 3)}
		pal := r.tessPalette()
		fillCanvas(r.dst, pal.bg)
		h, zones := r.tessFooter(v, 0, pal, nil)
		x, y := size.X/2, size.Y-h+max(5, h/4)
		if r.dst.RGBAAt(x, y) == pal.bg || !slices.ContainsFunc(zones, func(z dashTile) bool {
			return z.ctl == "page-dock" && image.Pt(x, y).In(z.r)
		}) {
			t.Fatalf("%v missing chooser background or target", size)
		}
		for i := range v.Pages {
			v.Pages[i].Dock = new(false)
		}
		fillCanvas(r.dst, pal.bg)
		_, zones = r.tessFooter(v, 0, pal, nil)
		if r.dst.RGBAAt(x, y) != pal.bg || slices.ContainsFunc(zones, func(z dashTile) bool { return z.ctl == "page-dock" }) {
			t.Fatalf("%v individual dots still look or act like a chooser", size)
		}
	}
}

func TestTessDockRepeatAndNoDock(t *testing.T) {
	l := namedTessLayout()
	l.Pages = append(l.Pages, tessera.Page{P: 3, ID: "aaaa123456780001", Title: "Study"})
	l.Begin.Pages = len(l.Pages)
	d := dockRig(t, l)
	now := time.Now()
	d.tessDockTap(dockHit(t, d, "page-next", 1), now)
	drawDockScene(t, d)
	d.tessDockTap(dockHit(t, d, "page-dock", 1), now.Add(699*time.Millisecond))
	if d.tessPage != 3 || d.tessDock.group != 0 {
		t.Fatal("quick press opened chooser while advancing")
	}
	drawDockScene(t, d)
	d.tessDockTap(dockHit(t, d, "page-dock", 3), now.Add(1399*time.Millisecond))
	if d.tessDock.group != 1 {
		t.Fatal("chooser still unavailable after pause")
	}
	for i := range l.Pages {
		l.Pages[i].Dock = new(false)
	}
	l.Rev = "cdcdcdcdcdcdcdcd"
	tessera.Preview(l, 4, 2)
	drawDockScene(t, d)
	d.tessTapZone(dockHit(t, d, "", 1))
	if d.tessPage != 1 || d.tessDock.group != 0 {
		t.Fatal("direct dot fallback failed")
	}
	drawDockScene(t, d)
	dockDrag(d, image.Pt(430, d.r.h-1), image.Pt(430, d.r.h-200))
	if d.tessPage != 0 || d.tessDock.group != 0 {
		t.Fatal("all hidden should return home")
	}
}

func TestTessDockOverflow(t *testing.T) {
	l := namedTessLayout()
	for len(l.Pages) < 18 {
		i := len(l.Pages)
		l.Pages = append(l.Pages, tessera.Page{P: i, ID: fmt.Sprintf("%016x", i+100), Title: fmt.Sprintf("Room %d", i)})
	}
	l.Begin.Pages = len(l.Pages)
	d := dockRig(t, l)
	d.tessTap(d.r.w/2, d.r.h-1)
	drawDockScene(t, d)
	here := dockHit(t, d, "dock-pick", 0)
	before := evalDashScene(d)
	dockDrag(d, image.Pt(690, 360), image.Pt(260, 360))
	if d.tessDock.group != 2 || d.tessPage != 0 {
		t.Fatal("horizontal gesture changed the dashboard")
	}
	after := evalDashScene(d)
	if pageOf(&before) == pageOf(&after) {
		t.Fatal("a press survived the change of chooser group")
	}
	d.tessTapZone(here)
	if d.tessDock.group != 2 {
		t.Fatal("stale target selected after horizontal gesture")
	}
	drawDockScene(t, d)
	d.tessTapZone(dockHit(t, d, "dock-prev", 0))
	if d.tessDock.group != 1 {
		t.Fatal("previous group key failed")
	}
	if err := d.tessShowPage("18"); err != nil {
		t.Fatal(err)
	}
	drawDockScene(t, d)
	d.tessTap(d.r.w/2, d.r.h-1)
	drawDockScene(t, d)
	dockHit(t, d, "dock-pick", 17)
}

func TestTessDockFits(t *testing.T) {
	for _, size := range []image.Point{{240, 240}, {240, 640}, {320, 240}, {600, 1024}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {2560, 720}} {
		for n := 1; n <= 32; n++ {
			l := dockLayout(size.X, size.Y, n)
			if l.box.Min.Y < 28 || !l.box.In(image.Rectangle{Max: size}) {
				t.Fatalf("drawer outside %v for %d pages: %+v", size, n, l)
			}
			for k := 0; k < min(n, l.capacity()); k++ {
				r := l.card(k, min(n, l.capacity()))
				if r.Dx() < 44 || r.Dy() < 44 || !r.In(l.box) || r.Max.Y > l.box.Max.Y-l.controls {
					t.Fatalf("invalid target on %v with %d pages: %v", size, n, r)
				}
			}
		}
	}
}

// The native bezel and running timers stay ahead of page navigation.
// Neither the chooser nor the bare bottom margin owns a dashboard control.
func TestTesseraDetailHidesHandleTap(t *testing.T) {
	l := tessOneControl("number.level", "20", `{"min":0,"max":100}`, `{}`, `{}`)
	d := dockRig(t, l)
	if !tessera.OpenPanel(0, l.Tiles[0].Entity, l.Rev) {
		t.Fatal("missing detail")
	}
	drawDockScene(t, d)
	x, y := d.r.s(dashHandleIn), d.r.h/2
	if !d.handleTapped(x, y, false) {
		t.Fatal("expected a blank margin at the dashboard handle position")
	}
	d.dashGesture(touch.Gesture{Kind: touch.Tap, X: x, Y: y})
	if !d.dash || !tessera.PanelOpen() {
		t.Fatal("tap on a hidden handle left the detail")
	}
}

func TestTessDockGesturePriority(t *testing.T) {
	l := namedTessLayout()
	l.Tiles[0] = sheetLayout().Tiles[1]
	l.Tiles[0].I = 0
	d := dockRig(t, l)
	bottom := image.Pt(d.r.w/2, d.r.h-1)
	d.r.setDash([]dashTile{{r: image.Rect(0, d.r.h-36, d.r.w, d.r.h), tess: 1, ctl: "brightness"}}, d.r.h)
	if d.tessNavStart(bottom.X, bottom.Y, false) {
		t.Fatal("inline control was claimed by navigation")
	}
	if err := d.tessShowPage("Comfort"); err != nil {
		t.Fatal(err)
	}
	if !d.openClimate("climate.hall", "") {
		t.Fatal("missing thermostat")
	}
	drawDockScene(t, d)
	dockDrag(d, bottom, bottom.Sub(image.Pt(0, 170)))
	if d.tessPage != 0 || d.tessDock.group != 0 || d.colorOpen() {
		t.Fatal("swipe over a card did not return Home")
	}
	drawDockScene(t, d)
	d.tessTap(bottom.X, bottom.Y)
	s := evalDashScene(d)
	s.now, s.timers = time.Now(), dashTimerList(1)
	d.r.draw(s)
	plan := d.r.planDashTimers(s, d.r.footAt)
	if len(plan.chips) != 1 || plan.bounds.Max.Y >= d.r.footAt {
		t.Fatal("timer overlaps chooser")
	}
	type start struct {
		at   image.Point
		edge int
	}
	for _, c := range []start{
		{image.Pt(2, 200), edgeLeft},
		{image.Pt(d.r.w-2, 200), edgeRight},
		{image.Pt(d.r.w/2, 2), edgeTop},
		{plan.bounds.Min.Add(plan.bounds.Size().Div(2)), edgeTimers},
	} {
		d.dashGesture(touch.Gesture{Kind: touch.Hold, X: c.at.X, Y: c.at.Y, Moved: true})
		if d.dashEdge != c.edge {
			t.Fatalf("contact at %v started on %d, want %d", c.at, d.dashEdge, c.edge)
		}
		d.dashGesture(touch.Gesture{Kind: touch.Release, X: c.at.X, Y: c.at.Y - 80})
	}
	if d.tessDock.group == 0 {
		t.Fatal("reserved gesture leaked through to chooser")
	}
}

func TestTessDockIncludesOtherPagesDuringPull(t *testing.T) {
	l := namedTessLayout()
	d := dockRig(t, l)
	if s := evalDashScene(d); len(s.tessera.Pages[1].Tiles) != 0 {
		t.Error("ordinary dashboard prepared a hidden page")
	}
	x, y := d.r.w/2, d.r.h-1
	d.dashGesture(touch.Gesture{Kind: touch.Hold, X: x, Y: y, Moved: true})
	d.dashGesture(touch.Gesture{Kind: touch.Drag, X: x, Y: y - 36, Moved: true})
	pull := evalDashScene(d)
	if pull.tessDock == 0 || pull.tessDockOffset <= 0 || len(pull.tessera.Pages[1].Tiles) != 1 {
		t.Fatal("in-flight Dock lost a thumbnail")
	}
	d.dashGesture(touch.Gesture{Kind: touch.Release, X: x, Y: y - 200})
	up := evalDashScene(d)
	if up.tessDock != 1 || up.tessDockOffset != 0 || len(up.tessera.Pages[1].Tiles) != 1 || up.tessera.Pages[1].Tiles[0].I != 2 {
		t.Fatal("open Dock lost a thumbnail")
	}
	d.r.draw(up)
	d.tessTapZone(dockHit(t, d, "dock-pick", 1))
	s := evalDashScene(d)
	if s.tessPage != 1 || s.tessDock != 0 || len(s.tessera.Pages[1].Tiles) != 1 || len(s.tessera.Pages[0].Tiles) != 0 {
		t.Fatal("selection did not return to a single page")
	}
}

// A real pull can draw several partial frames. The preview does not
// steal that contact, and the next contact starts on the open Dock.
func TestTessDockContactsAcrossPreview(t *testing.T) {
	for _, size := range []image.Point{{showWide, showHigh}, {480, 800}} {
		t.Run(size.String(), func(t *testing.T) {
			l := namedTessLayout()
			for len(l.Pages) < 8 {
				i := len(l.Pages)
				l.Pages = append(l.Pages, tessera.Page{P: i, ID: fmt.Sprintf("%016x", 100+i), Title: fmt.Sprintf("Room %d", i)})
			}
			l.Begin.Pages = len(l.Pages)
			r := newContactRig(t, l)
			r.r = newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
			r.show("Comfort")
			r.paint()
			drag := func(from, to image.Point) {
				r.land(from)
				r.gesture(touch.Gesture{Kind: touch.Hold, X: from.X, Y: from.Y, Moved: true})
				for _, p := range []image.Point{from.Add(to).Div(2), to} {
					r.gesture(touch.Gesture{Kind: touch.Drag, X: p.X, Y: p.Y})
					r.paint()
				}
				r.lift(to, touch.Release)
				r.paint()
			}
			bottom := image.Pt(size.X/2, size.Y-2)
			drag(bottom, size.Div(2))
			if r.tessDock.group != 1 || r.tessPage != 1 {
				t.Fatal("first pull missed Dock")
			}
			if size.Y > size.X { // seven visible pages need two groups here
				y := size.Y - 110
				drag(image.Pt(3*size.X/4, y), image.Pt(size.X/4, y))
				if r.tessDock.group != 2 || r.tessPage != 1 {
					t.Fatal("sideways swipe missed the next group")
				}
			}
			drag(bottom, size.Div(2))
			if r.tessDock.group != 0 || r.tessPage != 0 || len(r.calls()) != 0 {
				t.Fatal("second pull missed Home or touched a tile")
			}
		})
	}
}
