//go:build !dot && !spot

package display

import (
	"hash/crc32"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraSunpath(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	l := tessOneControl("sun.sun", "above_horizon", "{}", `{"size":"full","display":"sunpath"}`, `{"rise":"06:00","set":"18:00"}`)
	noon := time.Date(2026, 12, 29, 12, 0, 0, 0, time.FixedZone("local", 4*3600))
	for _, size := range []image.Point{{618, 478}, {385, 192}, {235, 86}, {454, 53}, {240, 942}, {1280, 720}} {
		b := image.Rectangle{Max: size}.Add(image.Pt(10, 10))
		r := newRenderer(image.NewRGBA(b.Inset(-10)))
		p := r.tessPalette()
		for _, bg := range []string{"", "purple"} {
			l.Begin.Clock24h = bg == ""
			tile := tessera.Place(l, 1, 1).Pages[0].Tiles[0]
			tile.Background = bg
			card, ink := p.card, sunInk()
			if bg != "" {
				card = lerp(card, swatches[bg], .24)
				ink = swatches[bg]
			}
			ink = tessLegible(ink, card, p)
			// The warm part of the arch should reach the marker and no
			// further. The night-time track must not indicate a live sun.
			render := func(when time.Time, state string) (int, int) {
				clear(r.dst.Pix)
				tile.State = state
				if z, ok := r.tessFace(b, tile, p, card, when); !ok || len(z) != 0 {
					t.Fatalf("%v dropped sun path or added controls", size)
				}
				edge, painted := -1, 0
				for y := r.dst.Rect.Min.Y; y < r.dst.Rect.Max.Y; y++ {
					for x := r.dst.Rect.Min.X; x < r.dst.Rect.Max.X; x++ {
						c := r.dst.RGBAAt(x, y)
						if c.A == 0 {
							continue
						}
						if !image.Pt(x, y).In(b) {
							t.Fatalf("%v paint outside sun tile", size)
						}
						if c == ink {
							edge = max(edge, x)
						}
						painted++
					}
				}
				return edge, painted
			}
			dawn, bare := render(noon.Add(-7*time.Hour), "below_horizon")
			am, morning := render(noon.Add(-3*time.Hour), "above_horizon")
			mid, day := render(noon, "above_horizon")
			pm, late := render(noon.Add(3*time.Hour), "above_horizon")
			if !(dawn < 0 && am > 0 && mid > am && pm > mid && morning > bare && day > morning && late > day) {
				t.Errorf("%v %s sun and elapsed fill: edges %d,%d,%d,%d pixels %d,%d,%d,%d", size, bg, dawn, am, mid, pm, bare, morning, day, late)
			}
			if b.Dy() >= 86 && (mid < b.Min.X+b.Dx()/2 || mid > b.Min.X+b.Dx()*3/5 || day-bare < b.Dx()*b.Dy()/12) {
				t.Errorf("%v daylight not centered or arch too shallow", size)
			}
			if edge, _ := render(noon, "below_horizon"); edge != -1 {
				t.Errorf("%v showed a daytime marker below the horizon", size)
			}
		}
	}
}

func TestTesseraSunpathMissingEvents(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 640, 480)))
	p := r.tessPalette()
	for _, tc := range []struct{ rise, set, state string }{
		{"", "17:00", "above_horizon"}, {"7:30", "17:00", "below_horizon"}, {"07:30", "", "above_horizon"}, {"07:30", "24:00", "below_horizon"},
		{"17:00", "07:30", "above_horizon"}, {"07:30", "07:30", "above_horizon"}, {"07:30", "17:00", "unknown"},
	} {
		tile := tessera.Placed{Entity: "sun.sun", State: tc.state, Cols: 2, Rows: 1, Face: &tessera.Face{Kind: "sun", Style: "sunpath", Rise: tc.rise, Set: tc.set}}
		if _, ok := r.tessFace(r.dst.Bounds(), tile, p, p.card, time.Time{}); ok {
			t.Errorf("%+v should use ordinary entity text", tc)
		}
	}
}

func TestTesseraSunpathLabels(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 640, 480)))
	p := r.tessPalette()
	at := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
	render := func(sub string, h24 bool) [3]uint32 {
		l := tessOneControl("sun.sun", "above_horizon", "{}", `{"size":"wide","display":"sunpath","sub":"`+sub+`"}`, `{"rise":"07:30","set":"17:00"}`)
		l.Begin.Clock24h = h24
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		clear(r.dst.Pix)
		if _, ok := r.tessFace(r.dst.Rect, tile, p, p.card, at); !ok {
			t.Fatal("lost path")
		}
		top, bottom := r.dst.PixOffset(0, 74), r.dst.PixOffset(0, 406)
		return [3]uint32{crc32.ChecksumIEEE(r.dst.Pix[:top]), crc32.ChecksumIEEE(r.dst.Pix[top:bottom]), crc32.ChecksumIEEE(r.dst.Pix[bottom:])}
	}
	auto := render("auto", true)
	if got := render("none", true); got != auto {
		t.Fatal("duplicated event times in the title")
	}
	if got := render("text:Afternoon", true); got[0] == auto[0] || got[1] != auto[1] || got[2] != auto[2] {
		t.Error("custom subtitle should affect only the title")
	}
	if got := render("auto", false); got[0] != auto[0] || got[1] != auto[1] || got[2] == auto[2] {
		t.Error("clock preference should affect only the axis labels")
	}
}
