//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraNarrowPicker(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	l := tessOneControl("select.source", "b", `{"options":["a","b","c","d","e","f","g","h","i"]}`, `{"controls":"stepper"}`, `{"ol":["First","First","3","4","5","6","7","8","9"]}`)
	for _, size := range []image.Point{{240, 240}, {240, 1280}, {1920, 240}, {768, 1280}, {1024, 600}} {
		tessera.Preview(l, 4, 2)
		if !tessera.OpenPanel(0, l.Tiles[0].Entity, l.Rev) {
			t.Fatal("no picker")
		}
		bounds := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(bounds))
		v, _ := tessera.Current()
		r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
		zones, _ := r.dash()
		seen := map[string]bool{}
		for i, z := range zones {
			if !z.r.In(bounds) || min(z.r.Dx(), z.r.Dy()) < 24 || !z.tessPanel {
				t.Errorf("%v: invalid key %s %v", size, z.ctl, z.r)
			}
			for _, other := range zones[:i] {
				if z.r.Overlaps(other.r) {
					t.Errorf("%v: overlapping choices", size)
				}
			}
			seen[z.ctl] = true
		}
		if !seen["choice:a"] || !seen["choice:b"] || !seen["panel-close"] || !seen["panel-next"] {
			t.Errorf("%v: missing keys %v", size, seen)
		}
	}
	p := tessera.Placed{ControlData: tessera.ControlData{Selected: "a", Choices: []tessera.Choice{{Value: "a", Label: "First"}}}}
	if a, b, label := tessChoiceStep(p); !strings.HasPrefix(a, "disabled:") || !strings.HasPrefix(b, "disabled:") || label != "First" {
		t.Error("one-item stepper is active")
	}
	p.Choices = append(p.Choices, tessera.Choice{Value: "b"}, tessera.Choice{Value: "c"})
	if a, b, _ := tessChoiceStep(p); a != "choice:c" || b != "choice:b" {
		t.Error("stepper did not wrap")
	}
}
