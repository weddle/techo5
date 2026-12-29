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
