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
