//go:build !dot && !spot

package display

import (
	"image"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraSpeakerLayout(t *testing.T) {
	d, layout := playerCardSetup(t)
	player := layout.Pages[0].Tiles[0].Media
	player.Controls = &tessera.PlayerControls{Scope: 15, Seek: true, HasShuffle: true, Step: true, HasMute: true, Repeat: "all", Source: "Phono", Sources: []string{"Phono", "Aux"}}
	menu := &tessera.SpeakerMenu{Scope: 15, Title: "Den + 1", Rows: []tessera.Speaker{
		{Name: "Den", Change: tessera.SpeakerLeave, Active: true, Level: 0},
		{Name: "Study", Change: tessera.SpeakerLeave, Active: true, Level: 100},
		{Name: "Guest speaker", Change: tessera.SpeakerJoin, Level: -1},
	}}
	for len(menu.Rows) < 16 {
		menu.Rows = append(menu.Rows, tessera.Speaker{Name: "Radio " + strconv.Itoa(len(menu.Rows)), Change: tessera.SpeakerPick, Level: -1})
	}
	player.Outputs = menu
	for _, sz := range append(placeSizes, image.Pt(1920, 240), image.Pt(240, 1920)) {
		d.r = newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		v := d.mediaViewNow()
		v.browsable = true
		draw := func() {
			d.r.tessPlayer(v, layout, 0, time.Time{})
			checkPlayerLayout(t, d.r)
		}
		draw()
		for _, kind := range []int{mediaPartOutputs, mediaPartInputs, mediaPartOptions, mediaPartLibrary, mediaPartFolders, mediaPartVolume, mediaPartSeek} {
			playerZone(t, d, kind)
		}
		v.folder = &tessera.BrowsePage{ID: 9, Page: 1, Pages: 3, Count: 15, Items: []tessera.BrowseItem{{Play: true, Title: "Song"}}}
		draw()
		if playerZone(t, d, mediaPartOutputs).scope != menu.Scope {
			t.Fatal("unbound folder destination")
		}
		v.sheet.outputScope = menu.Scope
		actions, rails := map[int]int{}, map[int]int{}
		for page := 0; page < 16; page++ {
			v.sheet.outputPage = page
			draw()
			next := false
			for _, z := range d.r.mediaZones {
				if z.scope != menu.Scope || z.player != v.sheet.opened || z.id != v.sheet.outputID() {
					t.Fatalf("%v detached row %+v", sz, z)
				}
				switch z.kind {
				case mediaPartDone:
				case mediaPartOutputPage:
					next = next || z.index == page+1
				case mediaPartOutputPick, mediaPartOutputJoin, mediaPartOutputLeave:
					if actions[z.index] != 0 {
						t.Fatal("duplicate row", z)
					}
					actions[z.index] = z.kind
				case mediaPartOutputVolume:
					if z.position(z.r.Min.X) != 0 || z.position(z.r.Max.X-1) != 100 {
						t.Fatal("wrong volume bounds", z)
					}
					rails[z.index]++
				default:
					t.Fatal("other control over manager speaker list", z)
				}
			}
			if !next {
				break
			}
		}
		if len(rails) != 2 || rails[0] != 1 || rails[1] != 1 || len(actions) != 16 || actions[0] != mediaPartOutputLeave || actions[1] != mediaPartOutputLeave || actions[2] != mediaPartOutputJoin || actions[3] != mediaPartOutputPick {
			t.Fatalf("%v rows %v volume rails %v", sz, actions, rails)
		}
		v.sheet.outputScope++
		draw()
		if len(d.r.mediaZones) != 1 || d.r.mediaZones[0].kind != mediaPartDone {
			t.Fatal("stale list actionable")
		}
	}
}

func TestTesseraSpeakerClippedAndFollowed(t *testing.T) {
	d, layout := playerCardSetup(t)
	d.r = newRenderer(image.NewRGBA(image.Rect(0, 0, 240, 240)))
	tile := &layout.Pages[0].Tiles[0]
	tile.Controls = nil
	tile.Volume = -1
	p := tile.Media
	p.Following = true
	p.Outputs = &tessera.SpeakerMenu{Scope: 5, Title: "Other room", Rows: []tessera.Speaker{{Name: strings.Repeat("W", 44), Change: tessera.SpeakerLeave, Level: 20, Active: true}}}
	v := d.mediaViewNow()
	d.r.tessPlayer(v, layout, 0, time.Time{})
	checkPlayerLayout(t, d.r)
	for _, z := range d.r.mediaZones {
		if z.kind != mediaPartDone && z.kind != mediaPartOutputs {
			t.Fatalf("followed speaker leaked direct key %+v", z)
		}
	}
	v.sheet.outputScope = 5
	d.r.tessPlayer(v, layout, 0, time.Time{})
	if len(d.r.mediaZones) != 1 || d.r.mediaZones[0].kind != mediaPartDone {
		t.Fatal("clipped speaker label actionable")
	}
}
