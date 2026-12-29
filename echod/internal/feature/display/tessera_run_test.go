//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraRunCard(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	got := tessCalls(t)
	const entity = "automation.demo"
	l := tessOneControl(entity, "on", "{}", `{"tap":"detail"}`, `{"last":1767301200}`)
	tessera.Preview(l, 4, 3)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	tap := func(ctl string) {
		t.Helper()
		v, _ := tessera.Current()
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
		zones, _ := r.dash()
		for _, z := range zones {
			if z.entity == entity && z.ctl == ctl {
				at := z.r.Min.Add(z.r.Max).Div(2)
				d.tessTap(at.X, at.Y)
				return
			}
		}
		t.Fatalf("missing zone %q", ctl)
	}
	tap("")
	if !tessera.PanelOpen() || len(got()) != 0 {
		t.Fatal("tap must only open the card")
	}
	checkComfortSizes(t, []string{"panel-close", "run:trigger", "run:disable"})
	tap("run:trigger")
	tap("run:disable")
	tap("panel-close")
	if c := got(); len(c) != 2 || c[0].Service != "automation.trigger" || c[1].Service != "automation.turn_off" || tessera.PanelOpen() {
		t.Fatalf("actions %v", c)
	}
}
