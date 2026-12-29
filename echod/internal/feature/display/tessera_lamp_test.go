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
