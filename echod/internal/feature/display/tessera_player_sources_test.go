//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraPlayerSourcePages(t *testing.T) {
	d, v := playerCardSetup(t)
	c := &tessera.PlayerControls{Scope: 73, Source: "Speaker", Sources: []string{"Speaker", "Bluetooth", "レコード"}}
	for len(c.Sources) < 16 {
		c.Sources = append(c.Sources, fmt.Sprintf("Input %d", len(c.Sources)+1))
	}
	v.Pages[0].Tiles[0].Media.Controls = c
	draw := func() {
		mv := d.mediaViewNow()
		mv.browsable = true
		d.r.tessPlayer(mv, v, 0, time.Time{})
		checkPlayerLayout(t, d.r)
	}
	tap := func(z mediaZone) {
		mid := z.r.Min.Add(z.r.Max).Div(2)
		d.tessTap(mid.X, mid.Y)
	}
	old := playerControl
	defer func() { playerControl = old }()
	chosen := -1
	playerControl = func(i int, entity, rev string, scope uint64, key string, n int) bool {
		if i != 0 || entity != "media_player.den" || rev != v.Rev || scope != c.Scope || key != "source" || chosen != -1 {
			t.Fatalf("misrouted source %s %d", key, n)
		}
		chosen = n
		return true
	}
	for _, sz := range placeSizes {
		d.r = newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		draw()
		tap(playerZone(t, d, mediaPartInputs))
		seen := map[int]bool{}
		for page := 0; page < 16; page++ {
			draw()
			var next, pick mediaZone
			for _, z := range d.r.mediaZones {
				switch z.kind {
				case mediaPartDone:
				case mediaPartSourcePage:
					if z.index == page+1 {
						next = z
					}
				case mediaPartSource:
					if z.index == 0 || seen[z.index] || z.scope != c.Scope {
						t.Fatal("current, duplicate or stale choice", z)
					}
					seen[z.index] = true
					pick = z
				default:
					t.Fatal("other controls exposed over source menu", z)
				}
			}
			if next.kind == 0 {
				if len(seen) != 15 || pick.index != 15 {
					t.Fatal("missing input", sz, seen)
				}
				tap(pick)
				break
			}
			tap(next)
			// The next frame may not have drawn yet. A second tap on this
			// page is no longer a selection on the new one.
			if pick.scope != 0 {
				tap(pick)
			}
			if chosen != -1 {
				t.Fatal("previous page accepted")
			}
		}
		if chosen != 15 || d.dashMedia.sourceScope != 0 {
			t.Fatal("selection", sz, chosen)
		}
		chosen = -1
	}
}

func TestTesseraPlayerSourcesStaleAndClipped(t *testing.T) {
	d, v := playerCardSetup(t)
	d.r = newRenderer(image.NewRGBA(image.Rect(0, 0, 240, 240)))
	c := &tessera.PlayerControls{Scope: 7, Source: "TV", Sources: []string{"TV", strings.Repeat("W", 44), "Bluetooth"}}
	v.Pages[0].Tiles[0].Media.Controls = c
	draw := func() { d.r.tessPlayer(d.mediaViewNow(), v, 0, time.Time{}) }
	draw()
	tap := func(k int) { z := playerZone(t, d, k); p := z.r.Min.Add(z.r.Max).Div(2); d.tessTap(p.X, p.Y) }
	old := playerControl
	defer func() { playerControl = old }()
	playerControl = func(int, string, string, uint64, string, int) bool { t.Fatal("stale action"); return false }
	tap(mediaPartInputs)
	for _, kind := range []int{mediaPartVolume, mediaPartLibrary, mediaPartPlay, mediaPartFolders} {
		if d.dashMedia.canUse(kind) {
			t.Fatal("old player controls survived source change")
		}
	}
	draw()
	z := playerZone(t, d, mediaPartSource)
	if z.index != 2 {
		t.Fatal("ambiguous label available")
	}
	at := z.r.Min.Add(z.r.Max).Div(2)
	d.tessHold(at.X, at.Y)
	c.Scope++
	c.Sources[2] = "New source"
	draw()
	d.tessRelease(at.X, at.Y)
	if len(d.r.mediaZones) != 1 || d.r.mediaZones[0].kind != mediaPartDone {
		t.Fatal("stale menu still active")
	}
	tap(mediaPartDone)
	draw()
	playerZone(t, d, mediaPartInputs)
	playerZone(t, d, mediaPartLibrary)
}
