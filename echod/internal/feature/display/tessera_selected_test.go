//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraPickerSelectedPage(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	const attrs = `{"options":["a","b","c","d","e","f","g","h","i","j","k","l","m","n","o","p"]}`
	for _, entity := range []string{"select.room", "input_select.room"} {
		for _, choice := range []string{"l", "unknown-value"} {
			l := tessOneControl(entity, choice, attrs, `{"controls":"stepper"}`, "")
			tessera.Preview(l, 4, 2)
			if !tessera.OpenPanel(0, entity, l.Rev) {
				t.Fatal("no picker")
			}
			v, _ := tessera.Current()
			for _, size := range []image.Point{{1280, 800}, {240, 240}, {240, 1920}, {1920, 240}, {600, 1024}} {
				r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
				r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
				keys, _ := r.dash()
				seen := map[string]bool{}
				for i, z := range keys {
					if !z.tessPanel || min(z.r.Dx(), z.r.Dy()) < tessMinKey || !z.r.In(r.dst.Bounds()) {
						t.Errorf("%v: invalid %q at %v", size, z.ctl, z.r)
					}
					for _, prev := range keys[:i] {
						if prev.r.Overlaps(z.r) {
							t.Errorf("%v: overlapping keys %s and %s", size, z.ctl, prev.ctl)
						}
					}
					seen[z.ctl] = true
				}
				if !seen["panel-close"] || !seen["panel-next"] || seen["panel-prev"] != (choice == "l") || seen["choice:l"] != (choice == "l") || seen["choice:a"] != (choice != "l") {
					t.Errorf("%s at %v: opening for %q shows %v", entity, size, choice, seen)
				}
			}
		}
	}
}
