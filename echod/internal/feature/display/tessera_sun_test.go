//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraSunCard(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	got := tessCalls(t)
	const id = "sun.sun"
	for _, x := range []string{"", `{"rise":"07:14","set":"19:40"}`, `{"rise":"","set":"19:40"}`} {
		l := tessOneControl(id, "above_horizon", "{}", `{"display":"sunpath"}`, x)
		tessera.Preview(l, 4, 3)
		if !tessera.OpenPanel(0, id, l.Rev) {
			t.Fatal("missing sun card")
		}
		checkComfortSizes(t, []string{"panel-close"})
		tessera.PanelNav(0, id, l.Rev, "panel-close")
	}
	if len(got()) != 0 {
		t.Fatal("unexpected service")
	}
}

func TestTesseraSunHorizon(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 640, 480)))
	pal := r.tessPalette()
	// The event times can belong to different days. Use state even
	// when it disagrees with the frame time.
	at := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
	for _, tc := range []struct {
		state, sub, x, want string
	}{
		{"above_horizon", "auto", `{"rise":"07:30","set":"17:00"}`, tr("tessera_above_horizon")},
		{"below_horizon", "", `{"rise":"07:30","set":"17:00"}`, tr("tessera_below_horizon")},
		{"below_horizon", "none", `{"rise":"07:30","set":"17:00"}`, ""},
		{"above_horizon", "text:Midday", `{"rise":"07:30","set":"17:00"}`, ""},
		{"unknown", "auto", `{"rise":"07:30","set":"17:00"}`, ""},
		{"above_horizon", "auto", `{"rise":"","set":"17:00"}`, ""},
	} {
		l := tessOneControl("sun.sun", tc.state, "{}", `{"size":"square","display":"standard","sub":"`+tc.sub+`"}`, tc.x)
		l.Begin.Clock24h = true
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		if tile.Face == nil || tile.Face.Horizon != tc.want {
			t.Fatalf("%v: face %+v", tc, tile.Face)
		}
		if tc.want != "" && tile.Value != "07:30 – 17:00" {
			t.Fatalf("lost times: %q", tile.Value)
		}
		for _, bounds := range []image.Rectangle{r.dst.Rect, image.Rect(0, 0, 188, 103)} {
			_, drawn := r.tessFace(bounds, tile, pal, pal.card, at)
			if drawn != (tc.want != "" && bounds == r.dst.Rect) {
				t.Fatalf("%v on %v: unexpected horizon=%v", tc, bounds, drawn)
			}
		}
	}
}
