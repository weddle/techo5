//go:build !dot && !spot

package display

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
)

func TestTesseraConfirmCannotCrossOverlay(t *testing.T) {
	for _, kind := range []string{"media", "lamp", "drawer", "cue", "volume", "view", "speaking"} {
		t.Run(kind, func(t *testing.T) {
			l := sheetLayout()
			l.Tiles[1].Entity, l.Tiles[1].State, l.Tiles[1].A = "media_player.den", "playing", []byte(tessTrackFixture)
			d := dockRig(t, l)
			check := func(want bool) {
				t.Helper()
				v, on := tessera.Current()
				if !on || v.Pages[0].Tiles[2].Confirm != want {
					t.Fatalf("want confirmation %v", want)
				}
			}
			tessera.Tap(2, "lock.front")
			check(true)
			s := scene{now: time.Now(), phase: "idle"}
			switch kind {
			case "media":
				// Install the sheet directly to avoid any media discovery.
				d.dashMedia = &mediaSheet{opened: &sheetOrigin{tile: 2, rev: l.Rev}, entity: "media_player.den", volume: -1}
			case "lamp":
				d.openTessLamp(&dashTile{entity: "light.desk", tess: 1, tessRev: l.Rev})
			case "drawer":
				s.showDrawer = true
			case "cue":
				d.changed(voice.State{Phase: "listening"})
				s.cue = "listening"
			case "volume":
				s.showVolume = true
			case "view":
				s.showWeather = true
			case "speaking":
				s.phase = "speaking"
			}
			d.dashScene(&s, false)
			if kind == "media" && s.dashMedia == nil || kind == "lamp" && s.dashColor == nil {
				t.Fatal("sheet did not take focus")
			}
			check(false)
			d.dashMedia, d.dashColor = nil, nil
			evalDashScene(d)
			tessera.Tap(2, "lock.front")
			check(true)
		})
	}
}

func TestTesseraConfirmSurvivesOwnPanelRedraw(t *testing.T) {
	l := tessOneControl("cover.entry", "closed", `{"device_class":"garage","supported_features":15,"current_position":0}`, `{}`, "")
	d := dockRig(t, l)
	if !tessera.OpenPanel(0, "cover.entry", l.Rev) {
		t.Fatal("missing access cover controls")
	}
	tessera.Control(0, "cover.entry", "open")
	for range 3 {
		s := evalDashScene(d)
		if s.tessera.Panel == nil || !s.tessera.Panel.Tile.Confirm {
			t.Fatal("redraw lost the panel's own confirmation")
		}
	}
	d.changed(voice.State{Phase: "listening"})
	s := scene{phase: "idle", cue: "listening"}
	d.dashScene(&s, false)
	v, _ := tessera.Current()
	if v.Panel == nil || v.Panel.Tile.Confirm {
		t.Fatal("voice cue must disarm the cover without dismissing its panel")
	}
	tessera.Control(0, "cover.entry", "open")
	d.changed(voice.State{Phase: "thinking"})
	s = scene{phase: "idle", cue: "thinking"}
	d.dashScene(&s, false)
	if s.tessera.Panel == nil || !s.tessera.Panel.Tile.Confirm {
		t.Fatal("same cue redraw consumed a new confirmation")
	}
}
