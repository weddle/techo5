//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

const houseFlow = `{"h":7,"p":[550,250,0,0,120,680],"c":64,"f":[430,0,120,250,0,0,0],"d":[{"e":"sensor.kitchen","n":"Kitchen","w":320},{"e":"sensor.heat","n":"Heat","w":234},{"e":"sensor.lights","n":"Lighting","w":78},{"e":"sensor.fan","n":"Air","w":48},{"e":"light.fake","n":"Other"}]}`

func TestTesseraEnergyTodayStatus(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	const none = `{"et":{"k":["solar"],"s":[[null,null]],"u":0}}`
	const zero = `{"et":{"k":["solar"],"s":[[0,null]],"u":0}}`
	const some = `{"et":{"k":["solar"],"s":[[1.25,null]],"u":1.25}}`
	for _, id := range []string{"screen.energy_today", "screen.solar_today"} {
		makeTile := func(x, o string) tessera.Placed {
			return tessera.Place(tessOneControl(id, "ok", "{}", o, x), 4, 3).Pages[0].Tiles[0]
		}
		empty := makeTile(none, "{}")
		hidden := makeTile(none, `{"icon":"none","tap":"none"}`)
		silent := makeTile(none, `{"sub":"none"}`)
		measured := makeTile(zero, "{}")
		populated := makeTile(some, "{}")
		if empty.Face.Energy != nil || !empty.Face.NoReadings || empty.Icon == "" || hidden.Icon != "" || hidden.Taps || silent.Face.NoReadings || measured.Face.NoReadings || measured.Face.Energy == nil || populated.Face.Energy == nil {
			t.Fatalf("%s lost empty or measured state", id)
		}
		for _, size := range []image.Point{{102, 97}, {275, 205}, {550, 82}, {92, 230}, {800, 480}} {
			draw := func(tile tessera.Placed) []byte {
				frame := image.NewRGBA(image.Rectangle{Max: size})
				r := newRenderer(frame)
				p := r.tessPalette()
				r.tessEnergyDay(frame.Bounds(), tile, p, p.card)
				return frame.Pix
			}
			blank := draw(empty)
			if bytes.Equal(blank, draw(hidden)) || bytes.Equal(blank, draw(silent)) || bytes.Equal(blank, draw(measured)) || bytes.Equal(draw(measured), draw(populated)) {
				t.Errorf("%s %v lost badge, status, zero or measured chart", id, size)
			}
		}
	}
}

func TestTesseraEnergyFlow(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	at := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
	for _, tc := range []struct {
		option string
		moving bool
	}{{`{"size":"full"}`, true}, {`{"size":"full","flow":"dots"}`, true}, {`{"size":"full","flow":"lines"}`, false}} {
		l := tessOneControl("screen.energy", "ok", "{}", tc.option, houseFlow)
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		if tile.Face == nil || tile.Face.Power == nil || (tile.Face.Style != "lines") != tc.moving {
			t.Fatal("missing flow")
		}
		for _, sz := range []image.Point{{800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {192, 256}, {260, 220}, {1920, 240}, {240, 1920}, {240, 240}} {
			box := image.Rectangle{Max: sz}
			bounds := box.Inset(-2)
			r := newRenderer(image.NewRGBA(image.Rectangle{Max: bounds.Size()}))
			box = box.Add(image.Pt(2, 2))
			p := r.tessPalette()
			var keys []string
			var hits []image.Rectangle
			hit := func(b image.Rectangle, key string) {
				if !b.In(box) || min(b.Dx(), b.Dy()) < 30 {
					t.Errorf("%v %s outside %v", sz, key, b)
				}
				for _, other := range hits {
					if b.Overlaps(other) {
						t.Errorf("%v %s overlap", sz, key)
					}
				}
				keys = append(keys, key)
				hits = append(hits, b)
			}
			if !r.tessPowerDiagram(box, tile, p, p.card, at, hit) {
				if min(sz.X, sz.Y) > 240 || max(sz.X, sz.Y) >= 400 {
					t.Errorf("missing diagram at %v", sz)
				}
				continue
			}
			if !slices.Contains(keys, "solar") || !slices.Contains(keys, "storage") || !slices.Contains(keys, "devices") || slices.Contains(keys, "device:light.fake") {
				t.Fatalf("%v targets %v", sz, keys)
			}
			if !tc.moving || sz.X == 800 {
				before := bytes.Clone(r.dst.Pix)
				clear(r.dst.Pix)
				r.tessPowerDiagram(box, tile, p, p.card, at.Add(300*time.Millisecond), func(image.Rectangle, string) {})
				if bytes.Equal(before, r.dst.Pix) == tc.moving {
					t.Errorf("%v flow %s", sz, tc.option)
				}
			}
			for y := 0; y < sz.Y+4; y++ {
				for _, x := range []int{1, sz.X + 2} {
					if r.dst.RGBAAt(x, y).A != 0 {
						t.Fatalf("%v beyond x boundary at %d,%d", sz, x, y)
					}
				}
			}
			for x := 0; x < sz.X+4; x++ {
				for _, y := range []int{1, sz.Y + 2} {
					if r.dst.RGBAAt(x, y).A != 0 {
						t.Fatalf("%v beyond y boundary at %d,%d", sz, x, y)
					}
				}
			}
			if z := r.tessEnergy(box, tile, p, p.card, at); len(z) != 0 {
				t.Fatal("read-only energy tile exposed a control")
			}
		}
		tile.Face.Power.Flows[2] = nil
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
		p := r.tessPalette()
		if r.tessPowerDiagram(r.dst.Bounds(), tile, p, p.card, at, nil) {
			t.Fatal("inferred a route from partial data")
		}
	}
}

func TestTesseraCompactPowerFlow(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	const grid = `{"h":2,"p":[0,480,0,0,0,480],"f":[0,0,0,480,0,0,0],"n":"Hilltop"}`
	const sun = `{"h":1,"p":[1520,0,0,0,0,1520],"f":[1520,0,0,0,0,0,0]}`
	const cell = `{"h":4,"p":[0,0,0,370,0,370],"f":[0,0,0,0,0,370,0],"c":92}`
	at := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
	for _, tc := range []struct{ raw, target string }{{grid, ""}, {sun, "solar"}, {cell, "storage"}} {
		l := tessOneControl("screen.energy", "ok", "{}", `{"flow":"lines"}`, tc.raw)
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		for _, size := range []image.Point{{275, 205}, {162, 150}, {550, 82}, {92, 230}, {1870, 175}, {220, 1850}} {
			b := image.Rectangle{Max: size}.Add(image.Pt(4, 4))
			frame := image.NewRGBA(image.Rectangle{Max: b.Inset(-4).Max})
			r := newRenderer(frame)
			p := r.tessPalette()
			var keys []string
			hit := func(a image.Rectangle, key string) {
				if !a.In(b) || min(a.Dx(), a.Dy()) < 32 {
					t.Errorf("%v: invalid %s node %v", size, key, a)
				}
				keys = append(keys, key)
			}
			if !r.tessPowerDiagram(b, tile, p, p.card, at, hit) {
				t.Errorf("%v: complete single-source flow fell back to totals", size)
				continue
			}
			if tc.target == "" && len(keys) != 0 || tc.target != "" && !slices.Equal(keys, []string{tc.target}) {
				t.Errorf("%v: unexpected source keys %s", size, keys)
			}
			for y := 0; y < frame.Rect.Dy(); y++ {
				for x := 0; x < frame.Rect.Dx(); x++ {
					if !image.Pt(x, y).In(b) && frame.RGBAAt(x, y).A != 0 {
						t.Fatalf("%v: drawing outside card at %d,%d", size, x, y)
					}
				}
			}
			if z := r.tessEnergy(b, tile, p, p.card, at); len(z) != 0 {
				t.Fatalf("%v: passive card exposed %d keys", size, len(z))
			}
		}
	}
}

func TestTesseraCompactPowerReadings(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	const both = `{"h":2,"p":[0,620,140,0,0,480],"f":[0,0,0,480,0,0,0],"n":"Garden"}`
	l := tessOneControl("screen.energy", "ok", "{}", "{}", both)
	tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
	q := tile.Face.Power
	if q == nil || q.Home != "Garden" {
		t.Fatal("lost the house label")
	}
	sources := powerSources(q)
	d := powerDiagram{numbers: tile.Numbers}
	if len(sources) != 2 || sources[0].label(&d) != "→ 620 W" || sources[1].label(&d) != "← 140 W" {
		t.Fatal("combined the two grid directions")
	}
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 303, 233)))
	p := r.tessPalette()
	draw := func() []byte {
		clear(r.dst.Pix)
		r.tessEnergy(r.dst.Bounds(), tile, p, p.card, time.Time{})
		return bytes.Clone(r.dst.Pix)
	}
	before := draw()
	q.Watts[2] = 240
	if bytes.Equal(before, draw()) {
		t.Fatal("lost the smaller export reading")
	}
	q.Flows[3] = nil
	if r.tessPowerDiagram(r.dst.Bounds(), tile, p, p.card, time.Time{}, nil) {
		t.Fatal("drew a route from incomplete measurements")
	}
}

func TestTesseraCompactPowerGrid(t *testing.T) {
	d := powerDiagram{}
	for _, tc := range []struct {
		importW, exportW, home float64
		label                  string
	}{
		{480, 0, 480, "→ 480 W"}, {0, 0, 0, "→ 0 W"}, {0, 1270, 0, "← 1.27 kW"},
	} {
		q := &tessera.Power{Sources: 2, Watts: []float64{0, tc.importW, tc.exportW, 0, 0, tc.home}}
		parts := powerSources(q)
		if len(parts) != 1 || parts[0].sharesHome(tc.home) || parts[0].label(&d) != tc.label {
			t.Errorf("lost grid direction %q", tc.label)
		}
	}
}

func TestTesseraCompactPowerTargets(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	for _, size := range []image.Point{{167, 148}, {129, 127}, {102, 97}, {222, 91}, {102, 222}, {157, 83}} {
		b := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(b))
		p := r.tessPalette()
		q := &tessera.Power{Sources: 7, Watts: []float64{800, 1300, 0, 0, 1100, 1000}}
		if size.Y == 83 {
			// Two grid connections can import and export at once.
			q.Watts[2], q.Watts[5] = 90, 910
		}
		var keys []string
		var last image.Rectangle
		d := powerDiagram{paint: &r.paint, pal: p, base: p.card, hit: func(a image.Rectangle, key string) {
			if !a.In(b) || a.Dx() < 32 || a.Dy() < 30 || a.Overlaps(last) {
				t.Errorf("%v: unusable %s target %v", size, key, a)
			}
			last = a
			keys = append(keys, key)
		}}
		d.summary(b, "Power", q)
		if !slices.Equal(keys, []string{"solar", "storage"}) {
			t.Fatalf("%v: sources %v", size, keys)
		}
	}
}

func TestTesseraPortraitGridCaptions(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	const grid = `{"h":2,"p":[0,480,0,0,0,480],"f":[0,0,0,480,0,0,0],"n":"Garden"}`
	for _, span := range []string{"full", "square"} {
		l := tessOneControl("screen.energy", "ok", "{}", `{"size":"`+span+`","flow":"lines"}`, grid)
		v := tessera.Place(l, 2, 2)
		q := v.Pages[0].Tiles[0].Face.Power
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, 240, 320)))
		draw := func() []byte {
			r.tesseraLayout(v, true, 0, dashAdjusting{}, time.Time{}, image.Rectangle{})
			return bytes.Clone(r.dst.Pix)
		}
		before := draw()
		q.Home = "Loft"
		if bytes.Equal(before, draw()) {
			t.Errorf("%s lost household caption", span)
		}
		q.Home = "Garden"
		for _, i := range []int{1, 5} {
			q.Watts[i] = 530
			if bytes.Equal(before, draw()) {
				t.Errorf("%s lost reading %d", span, i)
			}
			q.Watts[i] = 480
		}
		// Long values need the full caption width outside the circle.
		q.Watts[1] = 987654321000
		large := draw()
		q.Watts[1] = 987654322000
		if bytes.Equal(large, draw()) {
			t.Errorf("%s lost a long import reading", span)
		}
	}
}
