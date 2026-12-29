//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraTodoPanelTargets(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("todo.notes", "1", `{}`, `{"size":"square"}`, `{"todo":{"v":1,"f":31,"n":1,"d":1,"i":[[7,2,"Shop today",-2],[2,1,"Call"]]}}`)
	v := tessera.Place(l, 4, 2)
	for _, size := range []image.Point{{240, 240}, {1920, 240}, {800, 480}, {1024, 600}, {1280, 800}, {768, 1280}} {
		bounds := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(bounds))
		for _, can := range []bool{false, true} {
			v.Panel = &tessera.Panel{Tile: v.Pages[0].Tiles[0], CanTick: can, CanEdit: can}
			r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
			zones, _ := r.dash()
			seen := map[string]bool{}
			for i, z := range zones {
				if !z.r.In(bounds) || min(z.r.Dx(), z.r.Dy()) < 24 || !z.tessPanel {
					t.Errorf("%v: invalid target %v", size, z.r)
				}
				for _, other := range zones[:i] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%v: overlapping targets", size)
					}
				}
				seen[z.ctl] = true
			}
			if !seen["panel-close"] || seen["edit:tick:7"] != can || seen["edit:untick:2"] != can || seen["edit:start"] != can {
				t.Errorf("%v: wrong permissions %v", size, seen)
			}
		}
	}
}

func TestTesseraListBackgroundOpensOnlyDetails(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	d := &Display{r: r}
	for _, id := range []string{"todo.demo", "vacuum.demo", "light.hall"} {
		for _, tc := range []struct {
			detail bool
			grant  uint64
		}{{true, 0}, {false, 0}, {true, 7}} {
			p := tessera.Placed{Entity: id, Taps: true, Detail: tc.detail, PressGrant: tc.grant}
			z := tessZone(image.Rect(0, 0, 800, 480), p, "revision")
			r.setDash([]dashTile{
				{r: image.Rect(0, 0, 150, 100), tess: 1, ctl: "first"},
				{r: image.Rect(500, 200, 800, 480), tess: 1, ctl: "second"}, z,
			}, 480)
			mid := d.tileAt(280, 140)
			want := tc.detail && tc.grant == 0 && id != "light.hall"
			if mid == nil || (mid.tess == 1) != want || mid.ctl != "" || d.tileAt(60, 60).ctl != "first" {
				t.Errorf("wrong blank hit for %s %#v", id, tc)
			}
		}
	}
}
