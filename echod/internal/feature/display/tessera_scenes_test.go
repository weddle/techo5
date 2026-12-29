//go:build !dot && !spot

package display

import (
	"hash/crc32"
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraSkyBounds(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	animated := weatherAnimation.Load()
	t.Cleanup(func() { weatherAnimation.Store(animated) })
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 480)))
	p := r.palette(dashboard.Theme{})
	at := time.Date(2026, 12, 29, 10, 30, 0, 0, time.UTC)
	b := image.Rect(60, 32, 164, 113)
	tile := tessera.Placed{Entity: "weather.example", Name: "Outside", Value: "46°F · Rainy", Icon: "weather-rainy", Face: &tessera.Face{Kind: "sky", Rise: "06:00", Set: "19:00"}}
	for _, motion := range []bool{true, false} {
		weatherAnimation.Store(motion)
		for _, state := range strings.Fields("rainy pouring cloudy lightning lightning-rainy clear-night snowy snowy-rainy sunny fog windy hail exceptional") {
			tile.State = state
			clear(r.dst.Pix)
			r.tessSky(b, tile, p, at)
			if r.dst.RGBAAt(110, 75).A == 0 {
				t.Fatal(state)
			}
			for y := 0; y < 192; y++ {
				for x := 0; x < 236; x++ {
					if !image.Pt(x, y).In(b) && r.dst.RGBAAt(x, y).A != 0 {
						t.Fatalf("%s leaked at %d %d", state, x, y)
					}
				}
			}
		}
	}
}

func TestTesseraSkyReadings(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	animated := weatherAnimation.Load()
	t.Cleanup(func() { weatherAnimation.Store(animated) })
	weatherAnimation.Store(false)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 480, 260)))
	p := r.tessPalette()
	b := r.dst.Rect.Inset(12)
	day := time.Date(2026, 6, 5, 12, 0, 0, 0, time.UTC)
	night := day.Add(11 * time.Hour)
	num := func(x float64) *float64 { return &x }
	frame := func(state string, a *tessera.Air, at time.Time) uint32 {
		clear(r.dst.Pix)
		// Keep the labels empty so only a change in the picture can pass.
		v := tessera.Placed{State: state, Face: &tessera.Face{Kind: "sky", Air: a}}
		r.tessSky(b, v, p, at)
		return crc32.ChecksumIEEE(r.dst.Pix)
	}
	rain := frame("rainy", nil, day)
	fine := &tessera.Air{Rain: num(.2)}
	mid := frame("rainy", &tessera.Air{Rain: num(.5)}, day)
	if rain == mid || mid == frame("rainy", fine, day) || rain != frame("rainy", &tessera.Air{Rain: num(0)}, day) {
		t.Error("expected fine drops, mixed rain and ordinary rain without an amount")
	}
	// These cover readings draw the same number of clouds. Only a
	// daytime shower should add sunlight on the clearer side.
	clearer, cloudier := &tessera.Air{Cloud: num(59)}, &tessera.Air{Cloud: num(60)}
	if frame("rainy", clearer, day) == frame("rainy", cloudier, day) ||
		frame("rainy", clearer, night) != frame("rainy", cloudier, night) ||
		frame("pouring", clearer, day) != frame("pouring", cloudier, day) {
		t.Error("sun through the wrong rain")
	}
	if rain != frame("rainy", &tessera.Air{Cloud: num(-1)}, day) || rain == frame("rainy", &tessera.Air{Cloud: num(0)}, day) {
		t.Error("invalid cloud report confused with a clear sky")
	}
	for _, at := range []time.Time{day, night} {
		if frame("cloudy", nil, at) == frame("exceptional", nil, at) {
			t.Error("missing dust tint")
		}
		if c := r.dst.RGBAAt(120, 130); c.R <= c.B || colorContrast(rgb(0xffffff), c) < 4.5 {
			t.Errorf("expected a warm, readable sky, got %v", c)
		}
	}
	sun := frame("sunny", nil, day)
	hot := &tessera.Air{Celsius: num(28)}
	if frame("sunny", &tessera.Air{Celsius: num(27), UV: num(5)}, day) != sun ||
		frame("sunny", hot, day) == sun || frame("sunny", &tessera.Air{UV: num(6)}, day) == sun ||
		frame("sunny", hot, night) != frame("sunny", nil, night) || frame("rainy", hot, day) != rain {
		t.Error("the stronger sun needs heat or UV and a sunny day")
	}
	for state, a := range map[string]*tessera.Air{"rainy": fine, "sunny": hot} {
		for _, motion := range []bool{false, true} {
			weatherAnimation.Store(motion)
			if changed := frame(state, a, day) != frame(state, a, day.Add(time.Second)); changed != motion {
				t.Errorf("%s does not respect motion=%v", state, motion)
			}
		}
	}
}

func TestTesseraLightsAndWindows(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 480)))
	p := r.palette(dashboard.Theme{})
	b := image.Rect(0, 0, 260, 180)
	for _, kind := range []string{"glow", "window"} {
		tile := tessera.Placed{Entity: "demo", On: true, Level: &tessera.Level{Kind: "brightness", Value: 10, Max: 100}, Face: &tessera.Face{Kind: kind}}
		if kind == "window" {
			tile.Level.Kind = "position"
			tile.Face.Window = &tessera.Window{Kind: "curtain", Closes: "sides", Position: 10, Tilt: -1}
		}
		paint := func(adj dashAdjusting) uint32 {
			clear(r.dst.Pix)
			if kind == "glow" {
				r.tessGlow(b, tile, p, p.card, adj)
			} else {
				r.tessWindow(b, tile, p, p.card, time.Time{}, adj)
			}
			return crc32.ChecksumIEEE(r.dst.Pix)
		}
		initial := paint(dashAdjusting{})
		if initial == paint(dashAdjusting{entity: "demo", kind: tile.Level.Kind, value: 92}) ||
			initial != paint(dashAdjusting{entity: "elsewhere", kind: tile.Level.Kind, value: 92}) {
			t.Fatal(kind, "drag feedback")
		}
	}
}
