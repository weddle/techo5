//go:build !dot && !spot

package display

import (
	"image"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
)

func TestTesseraPlayerLibraryLabels(t *testing.T) {
	d, v := playerCardSetup(t)
	for _, size := range placeSizes {
		d.r = newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		for _, tc := range []struct {
			browse, music, target, options bool
		}{
			{true, true, true, false}, {true, false, true, false}, {true, true, false, false},
			{false, true, true, false}, {false, false, false, false}, {true, true, true, true},
		} {
			m := d.mediaViewNow()
			m.browsable, m.sheet.options = tc.browse, tc.options
			m.sheet.lists.MusicAssistant = tc.music
			if !tc.target {
				m.sheet.lists.Target = ""
			}
			d.r.tessPlayer(m, v, 0, time.Time{})
			var ma, ha image.Rectangle
			for _, z := range d.r.mediaZones {
				switch z.kind {
				case mediaPartLibrary:
					ma = z.r
				case mediaPartFolders:
					ha = z.r
				default:
					continue
				}
				if z.player != d.dashMedia.opened || z.scope != 0 || !z.r.In(d.r.dst.Rect) {
					t.Fatal("detached key", size, z)
				}
				// The glyph and the words open one and the same destination.
				for _, x := range []int{z.r.Min.X + z.r.Dy()/3, z.r.Max.X - z.r.Dy()/3} {
					hit, _, ok := d.r.mediaAt(x, z.r.Min.Y+z.r.Dy()/2)
					if !ok || hit != z {
						t.Fatal("wrong library", size, z, hit)
					}
				}
				if size.X >= 800 && z.r.Dx() <= z.r.Dy() || size.X <= 320 && z.r.Dx() != z.r.Dy() {
					t.Fatal("wrong label or icon fallback", size, z.r)
				}
			}
			wantMA, wantHA := tc.music && tc.target, tc.browse && !tc.options
			if ma.Empty() == wantMA || ha.Empty() == wantHA {
				t.Fatal("library eligibility", size, tc, ma, ha)
			}
			if wantMA && wantHA && (ma.Overlaps(ha) || ma.Size() != ha.Size()) {
				t.Fatal("library geometry", size, ma, ha)
			}
		}
	}
}

func TestTesseraPlayerLibraryTouch(t *testing.T) {
	d, v := playerCardSetup(t)
	noLibrary(t)
	asked := recordTaps(t)
	draw := func() {
		m := d.mediaViewNow()
		m.browsable = true
		d.r.tessPlayer(m, v, 0, time.Time{})
	}
	target := d.dashMedia.lists.Target
	d.dashMedia.lists.Target = ""
	draw()
	x, y := libMiddle(playerZone(t, d, mediaPartFolders))
	d.tessHold(x, y)
	d.dashMedia.lists.Target = target
	draw()
	d.tessRelease(x, y)
	if d.dashLibrary != nil {
		t.Fatal("a new target inherited a press on Home Assistant")
	}
	slider := sliderTap
	defer func() { sliderTap = slider }()
	var volume []dashboard.Action
	sliderTap = func(a dashboard.Action) { volume = append(volume, a) }
	d.dashMedia.lists.Target = ""
	draw()
	rail := playerZone(t, d, mediaPartVolume).r
	cy := rail.Min.Y + rail.Dy()/2
	d.tessHold(rail.Min.X, cy)
	d.dashMedia.lists.Target = target
	draw()
	d.tessRelease(rail.Max.X-1, cy)
	if len(volume) != 1 || volume[0].Service != "media_player.volume_set" || volume[0].Entity != d.dashMedia.entity {
		t.Fatal("a new library interrupted volume", volume)
	}
	lib := playerZone(t, d, mediaPartLibrary)
	x = lib.r.Max.X - lib.r.Dy()/2
	d.tessHold(x, y)
	d.tessMove(0, 0)
	d.tessRelease(x, y)
	if d.dashLibrary != nil {
		t.Fatal("a cancelled press opened a library")
	}
	d.tessHold(x, y)
	d.tessRelease(x, y)
	if d.dashLibrary == nil || d.dashLibrary.target != target || d.dashLibrary.from != "media_player.den" || len(asked()) != 0 {
		t.Fatal("Music Assistant label did not open its own target")
	}
}
