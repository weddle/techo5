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

func TestTesseraSingleCellKeysAcrossScreens(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	dashboard := tessOneControl("light.hall", "on", `{"brightness":128}`, `{"controls":"presets","presets":[{"b":50},{"b":20,"k":3000},{"b":70,"h":45,"s":80},{"b":40,"rw":[["number.other",50]]}]}`, "")
	robot := tessOneControl("vacuum.kitchen", "idle", `{"supported_features":24592}`, `{"controls":"buttons"}`, `{"vc":{"rooms":[["entry","Entry",0,0]],"rt":[["button.start","Start"]]}}`)
	timer := tessOneControl("timer.tea", "active", `{}`, `{"controls":"buttons"}`, "")
	square := tessOneControl("light.hall", "on", `{"brightness":128}`, `{"size":"square","controls":"brightness_presets","presets":[{"b":50},{"b":20,"k":3000}]}`, "")
	for _, size := range []image.Point{{800, 480}, {1024, 600}, {960, 480}, {1280, 800}, {1920, 1080}, {800, 1280}, {768, 1280}, {240, 1920}, {1920, 240}} {
		bounds := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(bounds))
		for _, tc := range []struct {
			l    *tessera.Layout
			want []string
		}{
			{dashboard, []string{"preset:0", "preset:1", "preset:2", "preset:3"}},
			{robot, []string{"start", "dock", "vacuum-rooms"}},
			{timer, []string{"pause", "cancel"}},
			{square, []string{"slider", "preset:0", "preset:1"}},
		} {
			v := tessera.Place(tc.l, 4, 3)
			r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
			zones, _ := r.dash()
			var body image.Rectangle
			for _, z := range zones {
				if z.tess == 1 && z.ctl == "" {
					body = z.r
				}
			}
			if body.Empty() {
				t.Fatalf("%v missing tile", size)
			}
			keys := map[string]image.Rectangle{}
			for _, z := range zones {
				if z.ctl == "" {
					continue
				}
				if z.r.Empty() || !z.r.In(bounds) || !z.r.In(body) {
					t.Errorf("%v key %s %v outside %v", size, z.ctl, z.r, body)
				}
				for id, box := range keys {
					if z.r.Overlaps(box) {
						t.Errorf("%v %s overlaps %s", size, z.ctl, id)
					}
				}
				keys[z.ctl] = z.r
			}
			for _, id := range tc.want {
				if _, ok := keys[id]; !ok {
					t.Errorf("%v missing %s, keys %v", size, id, keys)
				}
			}
			if _, ok := keys["vacuum-routines"]; ok {
				t.Fatal("unverified robot routine offered")
			}
		}
	}
}

func TestTesseraPresetPhysicalTouch(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("light.demo", "on", `{"brightness":100}`, `{"controls":"presets","presets":[{"b":25,"k":2850},{"b":50,"rw":[["select.other","Choice"]]}]}`, "")
	tessera.Preview(l, 4, 3)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	log := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	v, _ := tessera.Current()
	r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
	zones, _ := r.dash()
	var buttons []image.Rectangle
	for _, z := range zones {
		if z.ctl != "preset:0" && z.ctl != "preset:1" {
			continue
		}
		buttons = append(buttons, z.r)
		pt := z.r.Min.Add(z.r.Max).Div(2)
		d.tessTap(pt.X, pt.Y)
	}
	if len(buttons) != 2 || buttons[0].Max.X >= buttons[1].Min.X {
		t.Fatal("expected two presets separated by a gap")
	}
	x := (buttons[0].Max.X + buttons[1].Min.X) / 2
	y := (buttons[0].Min.Y + buttons[0].Max.Y) / 2
	if z := d.tileAt(x, y); z == nil || z.tess != 0 || z.adjust != nil {
		t.Fatal("the gap between two presets is not inert")
	}
	d.tessTap(x, y)
	d.tessHold(x, y)
	d.tileHeld()
	d.tessRelease(x, y)
	if d.colorOpen() || tessera.PanelOpen() {
		t.Error("held the gap between presets and a sheet opened")
	}
	if c := log(); len(c) != 1 || c[0].Service != "light.turn_on" || c[0].Templates["color_temp_kelvin"] != "{{ 2850 }}" {
		t.Fatalf("disabled preset or body fired: %+v", c)
	}
}

func TestTesseraLampPresetLabels(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 600, 480)))
	pal := r.tessPalette()
	for _, side := range []int{28, 56, 92} {
		draw := func(name string) string {
			clear(r.dst.Pix)
			l := tessOneControl("light.demo", "on", `{"brightness":128,"supported_features":4}`,
				`{"controls":"presets","presets":[{"b":10,"fx":"`+name+`"}]}`, "")
			tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
			b := image.Rect(0, 0, side, side)
			keys := r.tessPresetKeys(b, tile, pal, pal.card)
			if len(keys) != 1 || keys[0].ctl != "preset:0" || keys[0].r != b {
				t.Fatal("the caption changed the preset target")
			}
			return string(r.dst.Pix[:side*r.dst.Stride])
		}
		if draw("Glow") == draw("Wave") {
			t.Errorf("different effects render alike at %d", side)
		}
	}
}
