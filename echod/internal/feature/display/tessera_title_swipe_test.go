//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraSwipeBesideInlineControl(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	for _, c := range []struct{ entity, state, attrs, mode, key string }{
		{"number.level", "30", `{"min":0,"max":100,"step":1}`, "stepper", "up"},
		{"water_heater.tank", "eco", `{"min_temp":90,"max_temp":140,"temperature":120,"target_temp_step":1,"operation_list":["eco","off"],"supported_features":15}`, "setpoint_mode", "down"},
		{"fan.den", "on", `{"percentage":40,"percentage_step":10,"supported_features":1}`, "speed", "slider"},
		{"light.den", "on", `{"brightness":125}`, "brightness", "slider"},
	} {
		t.Run(c.entity, func(t *testing.T) {
			l := tessLayout()
			l.Begin.Tiles = 1
			l.Tiles = tessOneControl(c.entity, c.state, c.attrs, `{"size":"wide","controls":"`+c.mode+`"}`, "").Tiles
			l.Tiles[0].Slot = new(2)
			tessera.Preview(l, 4, 3)
			t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
			calls := tessCalls(t)
			v, _ := tessera.Current()
			r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
			d := &Display{r: r, poke: make(chan struct{}, 1)}
			r.tesseraPage(v, true, 0, d.dashAdjust, time.Now())
			zones, _ := r.dash()
			var body, key *dashTile
			for i := range zones {
				z := &zones[i]
				if z.tess != 1 {
					continue
				}
				switch z.ctl {
				case "":
					body = z
				case c.key:
					key = z
				}
			}
			if body == nil || key == nil || c.key == "slider" && key.adjust == nil {
				t.Fatalf("missing inline %s or title", c.key)
			}
			at := image.Pt(body.r.Min.X+body.r.Dx()/6, body.r.Min.Y+body.r.Dy()/2)
			if z := d.tileAt(at.X, at.Y); z == nil || z.ctl != "" || z.tess != 1 {
				t.Fatal("expected tile title")
			}
			d.tessHold(at.X, at.Y)
			d.tessMove(at.X-55, at.Y)
			d.tessMove(at.X-185, at.Y)
			d.tessRelease(at.X-185, at.Y)
			if n := len(calls()); n != 0 || d.tessPage != 1 {
				t.Fatalf("title swipe sent %d commands, page=%d", n, d.tessPage)
			}
			d.tessNavigate(0, v.Rev, false)
			pt := key.r.Min.Add(key.r.Max).Div(2)
			if c.key == "slider" {
				d.tessHold(pt.X, pt.Y)
				d.tessMove(pt.X+30, pt.Y)
				d.tessMove(pt.X+70, pt.Y)
				d.tessRelease(pt.X+70, pt.Y)
			} else {
				d.tessTap(pt.X, pt.Y)
			}
			if n := len(calls()); n != 1 || d.tessPage != 0 {
				t.Fatalf("using the control sent %d commands, page=%d", n, d.tessPage)
			}
		})
	}
}
