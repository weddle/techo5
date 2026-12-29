//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraSliderAxes(t *testing.T) {
	a := dashboard.Adjust{Value: 50, Min: 10, Max: 90, Step: 5}
	for _, vertical := range []bool{false, true} {
		for _, reverse := range []bool{false, true} {
			z := dashTile{r: image.Rect(0, 0, 100, 200), adjust: &a, tessVertical: vertical, tessReverse: reverse}
			at := image.Pt(50, 100)
			expect := 70.
			if reverse {
				expect = 30
			}
			if got := z.tessSlide(at, 75, 50); got != expect {
				t.Errorf("relative %t/%t: %v", vertical, reverse, got)
			}
			z.tessTrack = image.Rect(10, 20, 91, 181)
			if got := z.tessSlide(at, 70, 60); got != expect {
				t.Errorf("absolute %t/%t: %v", vertical, reverse, got)
			}
			high, low := 90., 10.
			if reverse {
				high, low = low, high
			}
			if z.tessSlide(at, 1000, -1000) != high || z.tessSlide(at, -1000, 1000) != low {
				t.Error("failed to clamp track")
			}
			other := z
			other.tessVertical = !vertical
			if z.sameTessZone(&other) {
				t.Error("incompatible gesture targets")
			}
		}
	}
}

func TestTesseraVerticalSlideRelease(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("input_number.volume", "50", `{"min":0,"max":100,"step":5}`, `{"controls":"slider"}`, "")
	tessera.Preview(l, 4, 2)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	got := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	a := dashboard.Adjust{Entity: "input_number.volume", Kind: "value", Min: 0, Max: 100, Step: 5, Value: 50}
	box := image.Rect(100, 100, 200, 301)
	z := dashTile{r: box, tess: 1, tessRev: l.Rev, entity: a.Entity, ctl: "slider", adjust: &a, tessVertical: true, tessTrack: box}
	r.setDash([]dashTile{z}, 480)
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	d.tessHold(150, 200)
	d.tessMove(185, 201)
	if !d.dashDrag.scrolling || d.dashDrag.sliding {
		t.Fatal("lateral swipe set a vertical slider")
	}
	d.tessRelease(185, 201)
	d.tessHold(150, 200)
	d.tessMove(150, 150)
	if d.dashAdjust.value != 75 || len(got()) != 0 {
		t.Error("wrong preview or eager write")
	}
	d.tessRelease(150, 120)
	if c := got(); len(c) != 1 || c[0].Service != "input_number.set_value" || c[0].Templates["value"] != "{{ 90 }}" {
		t.Errorf("release %+v", c)
	}
}
