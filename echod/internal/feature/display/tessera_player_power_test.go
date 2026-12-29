//go:build !dot && !spot

package display

import (
	"image"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraPlayerPowerLayouts(t *testing.T) {
	d, v := playerCardSetup(t)
	tile := &v.Pages[0].Tiles[0]
	c := &tessera.PlayerControls{Scope: 42, Seek: true, HasMute: true, Step: true, HasShuffle: true, Repeat: "all", Source: "Line in", Sources: []string{"Line in", "TV"}}
	live := *tile
	live.Media.Controls = c
	live.Media.Outputs = &tessera.SpeakerMenu{Scope: 42, Title: "Den and kitchen", Rows: []tessera.Speaker{{Name: "Kitchen"}}}
	for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {600, 1024}, {1920, 1080}} {
		d.r = newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		for _, off := range []bool{false, true} {
			for _, assumed := range []bool{false, true} {
				*tile = live
				state := *live.Media
				tile.Media = &state
				controls := *c
				state.Controls = &controls
				controls.TurnOn, controls.TurnOff = off || assumed, !off || assumed
				if off {
					tile.Volume, tile.On, tile.State = -1, false, "off"
					state.Title, state.Artist, state.Album, state.State = "", "", "", "Off"
					state.Duration, state.Position = 0, -1
					state.Previous, state.Play, state.Next = false, false, false
					controls.Step, controls.HasMute, controls.HasShuffle, controls.Repeat = false, false, false, ""
				}
				mv := d.mediaViewNow()
				mv.browsable = true
				d.r.tessPlayer(mv, v, 0, time.Time{})
				checkPlayerLayout(t, d.r)
				for _, k := range []int{mediaPartOptions, mediaPartLibrary, mediaPartFolders, mediaPartOutputs, mediaPartInputs} {
					playerZone(t, d, k)
				}
				power := 0
				for _, z := range d.r.mediaZones {
					switch z.kind {
					case mediaPartTurnOn, mediaPartTurnOff:
						power++
						if z.scope != controls.Scope || z.player != mv.sheet.opened || (z.kind == mediaPartTurnOn && !controls.TurnOn) || (z.kind == mediaPartTurnOff && !controls.TurnOff) {
							t.Fatal("unscoped or wrong power key", sz, z)
						}
					case mediaPartNone, mediaPartPlay, mediaPartPrev, mediaPartNext, mediaPartVolume, mediaPartMute:
						if off {
							t.Fatal("transport or slider remained after power down", sz, z)
						}
					}
				}
				if power != 1 && !assumed || power != 2 && assumed {
					t.Fatal("missing power key", sz, off, assumed, power)
				}
			}
		}
	}
}

func TestTesseraPlayerPowerHandler(t *testing.T) {
	d, v := playerCardSetup(t)
	m := d.dashMedia
	old := playerControl
	t.Cleanup(func() { playerControl = old })
	var got string
	playerControl = func(i int, entity, rev string, scope uint64, key string, value int) bool {
		if i != 0 || entity != m.entity || rev != v.Rev || scope != 39 || value != 0 {
			t.Fatal("power command escaped its frame")
		}
		got = key
		return true
	}
	for k, want := range map[int]string{mediaPartTurnOn: "turn_on", mediaPartTurnOff: "turn_off"} {
		z := mediaZone{kind: k, scope: 39, player: m.opened, r: image.Rect(0, 0, 50, 50)}
		got = ""
		d.playerTap(m, z, image.Pt(50, 25))
		if got != "" {
			t.Fatal("outside button")
		}
		d.playerTap(m, z, image.Pt(25, 25))
		if got != want {
			t.Fatal("wrong power direction", got)
		}
	}
}
