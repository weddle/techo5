//go:build !dot && !spot

package display

import (
	"hash/crc32"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraLampReadout(t *testing.T) {
	p := tessera.Placed{Entity: "light.desk", Value: "On · 60%", On: true, Level: &tessera.Level{Kind: "brightness", Value: 60, Max: 100}, Lamp: &tessera.Lamp{Brightness: 60, Dim: true, White: true, NowK: 2700, Auto: true}}
	if lampWords(p, dashAdjusting{}, 180) != "60% · 2700 K" || lampWords(p, dashAdjusting{}, 85) != "60%" {
		t.Fatal("wrong white or narrow reading")
	}
	adj := dashAdjusting{entity: p.Entity, kind: "brightness", value: 35}
	if lampWords(p, adj, 180) != "35% · 2700 K" {
		t.Fatal("no live percentage")
	}
	p.Controls = []string{"brightness", "presets"}
	if lampWords(p, adj, 180) != "2700 K" {
		t.Fatal("duplicate brightness row")
	}
	p.Lamp.Auto = false
	p.Value = "Quiet time"
	if lampWords(p, dashAdjusting{}, 180) != p.Value {
		t.Fatal("overwrote chosen subtitle")
	}
	p.Value = ""
	if lampWords(p, dashAdjusting{}, 180) != "" {
		t.Fatal("overwrote blank subtitle")
	}
}

func TestTesseraGlowClipsAtTheLevel(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 400, 320)))
	p := r.tessPalette()
	tile := tessera.Placed{Entity: "light.one", Name: "Reading light", Value: "On", Icon: "lightbulb", On: true, Face: &tessera.Face{Kind: "glow"},
		Level: &tessera.Level{Kind: "brightness", Max: 100}, Lamp: &tessera.Lamp{Brightness: 42, Dim: true, Auto: true}}
	b := image.Rect(40, 40, 340, 260)
	for _, pct := range []int{0, 1, 42, 49, 50, 99, 100} {
		clear(r.dst.Pix)
		r.tessTile(b, tile, p, dashAdjusting{entity: tile.Entity, kind: "brightness", value: float64(pct)}, time.Time{})
		for y := 0; y < r.h; y++ {
			for x := 0; x < r.w; x++ {
				if !image.Pt(x, y).In(b) && r.dst.RGBAAt(x, y).A != 0 {
					t.Fatalf("glow exceeds cell at %d,%d", x, y)
				}
			}
		}
		for x := b.Min.X + 3; x < b.Max.X-3; x++ {
			fill := r.dst.RGBAAt(x, 134) != p.card
			if fill != (x < b.Min.X+pct*3) {
				t.Fatalf("%d%% fill at %d", pct, x)
			}
		}
	}
}

func TestTesseraLampBadgeModes(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 720, 520)))
	pal := r.palette(dashboard.Theme{})
	for _, size := range []image.Point{{104, 81}, {111, 185}, {235, 87}, {235, 185}, {290, 203}, {604, 432}} {
		b := image.Rectangle{Min: image.Pt(20, 20), Max: size.Add(image.Pt(20, 20))}
		p := tessera.Placed{Entity: "light.desk", Name: "Reading lamp", Icon: "desk-lamp", On: true, Toggle: true,
			Lamp: &tessera.Lamp{Auto: true, Dim: true, Brightness: 60, White: true, Color: true, MinK: 2200, MaxK: 6500}}
		draw := func() uint32 {
			clear(r.dst.Pix)
			r.tessTile(b, p, pal, dashAdjusting{}, time.Time{})
			for y := b.Min.Y - 2; y <= b.Max.Y+1; y++ {
				for _, x := range []int{b.Min.X - 1, b.Max.X} {
					if r.dst.RGBAAt(x, y).A != 0 {
						t.Fatalf("badge exceeds %v", b)
					}
				}
			}
			return crc32.ChecksumIEEE(r.dst.Pix)
		}
		p.Lamp.NowK, p.Kelvin = 2700, 2700
		white := draw()
		p.Lamp.NowK, p.Kelvin, p.HS = 0, 0, &[2]float64{210, 65}
		blue := draw()
		p.On = false
		off := draw()
		if blue == white || off == blue || off == white {
			t.Fatalf("indistinguishable lamp states at %v", b)
		}
	}
}

func TestTesseraGlowPortraitNames(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 600, 1024)))
	box := r.tessGrid(4, 3, r.s(tessDotsH)).box(0, 0, 1, 1)
	cell := r.tessPaint(r.tessScale(box))
	pal := r.tessPalette()
	head := tessBand(box.Inset(box.Dx()/14), 0, 36)
	// Changing the last letter should affect only the second line,
	// beside the bulb and above the brightness readout.
	tail := head
	tail.Min.X += head.Dx() / 3
	tail.Min.Y += head.Dy() / 2
	for _, tc := range []struct {
		name, font  string
		size, level int
	}{
		{"Ambient lamp", "", 125, 80},
		{"Reading lamp", "", 125, 60},
		{"Ambient lamp", "opensans", 100, 80},
	} {
		cell.font, cell.textSize = tc.font, tc.size
		tile := tessera.Placed{Entity: "light.desk", On: true, Icon: "lightbulb",
			Lamp: &tessera.Lamp{Auto: true, Dim: true, Brightness: tc.level}}
		draw := func(name string) *image.RGBA {
			cell.dst = image.NewRGBA(box)
			tile.Name = name
			cell.tessGlow(box, tile, pal, pal.card, dashAdjusting{})
			return cell.dst
		}
		a, b := draw(tc.name), draw(tc.name+"s")
		changed := false
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				if a.RGBAAt(x, y) == b.RGBAAt(x, y) {
					continue
				}
				if !image.Pt(x, y).In(tail) {
					t.Fatalf("%+v name moved outside second line at %d,%d", tc, x, y)
				}
				changed = true
			}
		}
		if !changed {
			t.Fatalf("%+v lamp names lost the last letter", tc)
		}
	}
}
