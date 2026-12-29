//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

const tessTrackFixture = `{"media_title":"One · Two","supported_features":53,"volume_level":0.3}`

func TestTesseraPlayerLayouts(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, options := range []string{`{"controls":"volume_playback","size":"square"}`, `{"size":"full"}`, `{"controls":"playback","size":"tall"}`, `{"display":"cover","size":"single"}`} {
		l := tessOneControl("media_player.den", "playing", tessTrackFixture, options, `{"artist":"Three","dur":180,"pos":6}`)
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		if tessCoverBig(tile) != (tile.Display == "cover") {
			t.Errorf("wrong artwork policy %s", options)
		}
		for _, sz := range []image.Point{{104, 162}, {120, 215}, {130, 128}, {169, 152}, {189, 280}, {315, 320}, {610, 457}, {340, 981}, {1120, 210}, {1248, 721}} {
			box := image.Rectangle{Min: image.Pt(5, 5), Max: sz.Add(image.Pt(5, 5))}
			r := newRenderer(image.NewRGBA(box.Inset(-5)))
			zone := r.tessTile(box, tile, r.tessPalette(), dashAdjusting{}, time.Time{})
			for i, z := range zone {
				if !z.r.In(box) || min(z.r.Dx(), z.r.Dy()) < tessMinKey {
					t.Errorf("%s %v bad target %q %v", options, sz, z.ctl, z.r)
				}
				for _, other := range zone[:i] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%s %v overlapping targets %v and %v", options, sz, z.r, other.r)
					}
				}
			}
		}
	}
}

func TestTesseraPlayerBodyBetweenControls(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, tap := range []string{"auto", "detail", "toggle", "none"} {
		l := tessOneControl("media_player.den", "playing", tessTrackFixture,
			`{"controls":"volume_playback","size":"square","tap":"`+tap+`"}`, `{}`)
		v := tessera.Place(l, 4, 3)
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
		d := &Display{r: r}
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
		zones, _ := r.dash()
		var body image.Rectangle
		for _, z := range zones {
			if z.r.Dx()*z.r.Dy() > body.Dx()*body.Dy() {
				body = z.r
			}
		}
		at := body.Min.Add(body.Max).Div(2)
		key := d.tileAt(at.X, at.Y)
		want := tap == "auto" || tap == "detail"
		if key == nil || key.ctl != "" || key.adjust != nil || (key.tess > 0) != want {
			t.Errorf("tap %s at %v: got %+v", tap, at, key)
		}
	}
}

func TestTesseraPlayerVolumeDoesNotChangeTrack(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	l := tessOneControl("media_player.den", "playing", tessTrackFixture, `{"controls":"volume_playback","size":"square"}`, `{}`)
	tessera.Preview(l, 4, 3)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	calls := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	v, _ := tessera.Current()
	r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
	zones, _ := r.dash()
	for _, z := range zones {
		if z.ctl != "slider" || !z.tessVertical {
			continue
		}
		mid := z.r.Min.Add(z.r.Max).Div(2)
		d.tessHold(mid.X, mid.Y)
		d.tessMove(mid.X, z.r.Min.Y)
		if d.dashAdjust.kind != "volume" || d.dashAdjust.value != 100 || len(calls()) != 0 {
			t.Fatal("wrong preview")
		}
		d.tessRelease(mid.X, z.r.Max.Y-1)
		got := calls()
		if len(got) != 1 || got[0].Service != "media_player.volume_set" || got[0].Templates["volume_level"] != "{{ 0 }}" {
			t.Fatalf("volume release %+v", got)
		}
		return
	}
	t.Fatal("no volume track")
}
