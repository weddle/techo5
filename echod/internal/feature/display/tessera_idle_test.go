//go:build !dot && !spot

package display

import (
	"image"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func pageOptions(t *testing.T, p config.TesseraNavigation) {
	t.Helper()
	if err := config.Set().Tessera().Navigation(func(n *config.TesseraNavigation) { *n = p }); err != nil {
		t.Fatal(err)
	}
}

func TestTesseraPageOptions(t *testing.T) {
	l := namedTessLayout()
	l.Pages[1].HomeControl = true
	d := dockRig(t, l)
	if err := d.tessShowPage("Comfort"); err != nil {
		t.Fatal(err)
	}
	drawDockScene(t, d)
	dockHit(t, d, "page-home", 0)
	if d.tessShowPage("@next") == nil {
		t.Fatal("unexpected wrapping by default")
	}
	pageOptions(t, config.TesseraNavigation{NoSwipes: true, HideButtons: true, HideHome: true, Loop: true})
	drawDockScene(t, d)
	zones, _ := d.r.dash()
	for _, z := range zones {
		if z.ctl == "page-home" || z.ctl == "page-prev" || z.ctl == "page-dock" || z.ctl == "page-next" {
			t.Errorf("hidden control %s still active", z.ctl)
		}
	}
	if !d.tessNavStart(d.r.w/2, d.r.h-1, false) {
		t.Fatal("could not pull the Dock with buttons hidden")
	}
	d.dashDrag = drawnDrag{at: image.Pt(450, 230), down: true, scrolling: true}
	d.tessRelease(64, 230)
	if d.tessPage != 1 {
		t.Fatal("swipe still enabled")
	}
	if d.tessShowPage("@next") != nil || d.tessPage != 0 || d.tessShowPage("@previous") != nil || d.tessPage != 1 {
		t.Fatal("wrap missed or included a detail")
	}
	if err := d.tessShowPage("Detail"); err != nil {
		t.Fatal(err)
	}
	drawDockScene(t, d)
	key := dockHit(t, d, "page-back", 0)
	if key.r.Min.Y != 0 {
		t.Fatal("missing top Back without a footer")
	}
	d.tessTapZone(key)
	if d.tessPage != 1 {
		t.Fatal("Back left the wrong page")
	}
	v, _ := tessera.Pages()
	v.Pages[1].Excluded = true
	if _, ok := turnPage(v, 0, 1); ok {
		t.Fatal("one-page loop should have no next page")
	}
}

func TestTesseraHomeAfterIdleAndStandby(t *testing.T) {
	l := namedTessLayout()
	l.Begin.Home = 1
	d := dockRig(t, l)
	if d.tessShowPage("@previous") != nil || d.tessPage != 0 {
		t.Fatal("wrong starting page")
	}
	d.tessStandbyHome()
	if d.tessPage != 0 {
		t.Fatal("standby changed the default behavior")
	}
	p := config.TesseraNavigation{AutoHome: true, After: 30, HomeOnStandby: true}
	pageOptions(t, p)
	start := d.dashTouched
	d.tessScene(&scene{now: start.Add(29 * time.Second)})
	if d.tessPage != 0 {
		t.Fatal("early home")
	}
	after := start.Add(30 * time.Second)
	d.tessScene(&scene{now: after, contextSeq: 7})
	if d.tessPage != 0 {
		t.Fatal("changed the underlying temporary context")
	}
	d.dashDrag.down = true
	d.tessScene(&scene{now: after})
	d.dashDrag.down = false
	if d.tessPage != 0 {
		t.Fatal("changed page under a held finger")
	}
	d.dashAlarm = &alarmSheet{auto: true}
	d.tessScene(&scene{now: after})
	d.tessStandbyHome()
	if d.tessPage != 0 || d.dashAlarm == nil {
		t.Fatal("alarm lost priority")
	}
	d.dashAlarm = nil
	d.tessDock.group = 1
	s := scene{now: after}
	d.tessScene(&s)
	if s.tessPage != 1 || d.tessPage != 1 || d.tessDock.group != 0 || len(d.tessTrail) != 0 || !d.dash {
		t.Fatal("did not return to configured Home")
	}
	if d.tessShowPage("Detail") != nil {
		t.Fatal("missing detail")
	}
	d.tessStandbyHome()
	if d.tessPage != 1 || len(d.tessTrail) != 0 {
		t.Fatal("standby ignored configured Home")
	}
	if d.tessShowPage("Detail") != nil {
		t.Fatal("missing detail")
	}
	if err := config.Set().Dashboard().Mode(config.DashboardDrawn); err != nil {
		t.Fatal(err)
	}
	d.dashMedia = &mediaSheet{entity: "media_player.demo"}
	d.tessStandbyHome()
	if d.dashMedia == nil || d.tessPage != 2 {
		t.Fatal("touched a native dashboard")
	}
}

func TestTesseraPageViewAfterIdleReturn(t *testing.T) {
	l := namedTessLayout()
	l.Begin.Home = 1
	d := dockRig(t, l)
	if d.tessShowPage("@previous") != nil {
		t.Fatal("could not leave Home")
	}
	pageOptions(t, config.TesseraNavigation{AutoHome: true, After: 30})
	s := scene{now: d.dashTouched.Add(30 * time.Second)}
	d.tessScene(&s)
	if s.tessPage != 1 || len(s.tessera.Pages[1].Tiles) != 1 || s.tessera.Pages[1].Tiles[0].Entity != "switch.kettle" {
		t.Fatal("auto-home drew the departing page")
	}
}
