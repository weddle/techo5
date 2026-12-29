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

func TestTesseraGlowOneInk(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	b := image.Rect(0, 0, 300, 220)
	r := newRenderer(image.NewRGBA(b))
	p := r.tessPalette()
	tile := tessera.Placed{Entity: "light.desk", Name: "Light", Value: "On", On: true,
		Lamp: &tessera.Lamp{Brightness: 50, Dim: true, Auto: true}}
	r.card(b, p.rad, p.card)
	r.tessGlow(b, tile, p, p.card, dashAdjusting{})
	fill := r.dst.RGBAAt(20, 95)
	if fill.R < 210 || fill.G < 160 || colorContrast(rgb(0x141518), fill) < 4.5 {
		t.Errorf("dim or unreadable lamp fill %v", fill)
	}
	if edge := r.dst.RGBAAt(149, 95); edge.B <= fill.B || r.dst.RGBAAt(150, 95) != p.card {
		t.Errorf("missing or misplaced highlight at half brightness")
	}
	tile.Lamp.Brightness = 25
	r.card(b, p.rad, p.card)
	r.tessGlow(b, tile, p, p.card, dashAdjusting{})
	for _, area := range []image.Rectangle{image.Rect(0, 100, 75, 215), image.Rect(75, 100, 300, 215)} {
		seen := false
		for y := area.Min.Y; y < area.Max.Y && !seen; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				if r.dst.RGBAAt(x, y) == p.text {
					seen = true
					break
				}
			}
		}
		if !seen {
			t.Errorf("lost the shared percentage ink in %v", area)
		}
	}
}

func TestTesseraLampVisualMissing(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	b := image.Rect(0, 0, 360, 200)
	r := newRenderer(image.NewRGBA(b))
	p := r.tessPalette()
	tile := tessera.Placed{Entity: "light.desk", Value: "On", On: true, Level: &tessera.Level{Kind: "brightness", Max: 100},
		Lamp: &tessera.Lamp{Brightness: -1, Dim: true, Auto: true}}
	r.card(b, p.rad, p.card)
	r.tessGlow(b, tile, p, p.card, dashAdjusting{})
	if r.dst.RGBAAt(320, 70) != p.card {
		t.Error("a missing level lit the whole tile")
	}
	draw := func(level int) uint32 {
		clear(r.dst.Pix)
		tile.Lamp.Brightness = level
		z := r.tessControl("brightness", b, tile, p, p.card, dashAdjusting{}, 1)
		if len(z) != 1 || z[0].adjust == nil || z[0].adjust.Kind != "brightness" {
			t.Fatal("lost a supported dimmer")
		}
		return crc32.ChecksumIEEE(r.dst.Pix)
	}
	if draw(-1) == draw(0) {
		t.Error("missing brightness shown as zero")
	}
	clear(r.dst.Pix)
	track := r.standingDimmer(b, lampRow{value: -1}, p, tile.Numbers)
	x := track.Min.X + track.Dx()/2
	if r.dst.RGBAAt(x, track.Max.Y-2) != r.dst.RGBAAt(x, track.Min.Y+track.Dy()/2) {
		t.Error("missing brightness has a thumb")
	}
}

func TestTesseraLampVisualHeading(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	b := image.Rect(0, 0, 618, 478)
	r := newRenderer(image.NewRGBA(b))
	p := r.tessPalette()
	l := tessOneControl("light.demo", "on", `{"brightness":128}`, `{"size":"square","controls":"toggle"}`, "")
	tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
	keys := r.tessTile(b, tile, p, dashAdjusting{}, time.Time{})
	if len(keys) != 1 || keys[0].ctl != "power" || !keys[0].r.In(b) {
		t.Fatal("lost the power key")
	}
	// Suppressing just the status icon isolates its painted bounds
	// without depending on a specific theme or text face.
	lit := r.dst
	r.dst = image.NewRGBA(b)
	tile.Icon = ""
	r.tessTile(b, tile, p, dashAdjusting{}, time.Time{})
	var bulb image.Rectangle
	for y := b.Min.Y; y < 140; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if lit.RGBAAt(x, y) != r.dst.RGBAAt(x, y) {
				bulb = bulb.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if bulb.Dx() < 128 || bulb.Dx() > 200 || (bulb.Min.X+bulb.Max.X)/2 != b.Dx()/2 {
		t.Fatalf("expected a large centered bulb above the power key, got %v", bulb)
	}
}

func TestTesseraLampVisualTrack(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 640, 160)))
	p := r.tessPalette()
	tile := tessera.Placed{Entity: "light.desk", On: true,
		Level: &tessera.Level{Kind: "brightness", Max: 100, Step: 1},
		Lamp:  &tessera.Lamp{Dim: true, Auto: true}}
	for _, tc := range []struct{ row, travel image.Rectangle }{
		// Short rows have the number to the right. Tall ones stack it.
		{image.Rect(9, 15, 219, 61), image.Rect(32, 15, 125, 61)},
		{image.Rect(9, 15, 579, 110), image.Rect(29, 70, 560, 110)},
	} {
		for _, pct := range []int{-1, 0, 50, 100} {
			clear(r.dst.Pix)
			tile.Lamp.Brightness = pct
			keys := r.tessControl("brightness", tc.row, tile, p, p.card, dashAdjusting{}, 1)
			if len(keys) != 1 || keys[0].r != tc.row || keys[0].tessTrack != tc.travel {
				t.Fatalf("reading %d has wrong target or travel in %v", pct, tc.row)
			}
			if pct < 0 {
				continue
			}
			x := tc.travel.Min.X + (tc.travel.Dx()-1)*pct/100
			y := tc.travel.Min.Y + tc.travel.Dy()/2
			if keys[0].tessSlide(image.Point{}, x, y) != float64(pct) || r.dst.RGBAAt(x, y) != p.active {
				t.Errorf("thumb and mapped reading disagree at %d%% in %v", pct, tc.row)
			}
		}
	}
}

func TestTesseraGlowColorRange(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	b := image.Rect(0, 0, 360, 240)
	r := newRenderer(image.NewRGBA(b))
	p := r.tessPalette()
	for _, tile := range []tessera.Placed{{Kelvin: 2700}, {Kelvin: 5900}, {Color: rgb(0x0000ff)}} {
		tile.On = true
		tile.Lamp = &tessera.Lamp{Dim: true, Auto: true}
		for _, level := range []int{1, 25, 50, 99} {
			tile.Lamp.Brightness = level
			clear(r.dst.Pix)
			r.card(b, p.rad, p.card)
			corner := r.dst.RGBAAt(0, 0)
			r.tessGlow(b, tile, p, p.card, dashAdjusting{})
			edge := (b.Dx()*level + 50) / 100
			fill := r.dst.RGBAAt(1, 100)
			if colorContrast(fill, rgb(0x141518)) < 4.5 || (fill.B > fill.R) != (tile.Color.A != 0) {
				t.Errorf("wrong light color %v at %d%%", fill, level)
			}
			if r.dst.RGBAAt(0, 0) != corner || r.dst.RGBAAt(edge-1, 100) == p.card || r.dst.RGBAAt(edge, 100) != p.card {
				t.Errorf("rounded fill escaped its bounds at %d%%", level)
			}
		}
	}
}

func TestTesseraLampVisualStandingCorners(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	b := image.Rect(0, 0, 640, 600)
	img := image.NewRGBA(b)
	r := newRenderer(img)
	p := r.tessPalette()
	at := r.standingDimmer(b, lampRow{value: 1}, p, tessera.NumberFormat{})
	for _, x := range []int{at.Min.X + 4, at.Max.X - 5} {
		if img.RGBAAt(x, at.Max.Y-2).A != 0 {
			t.Fatal("a low level extends beyond the rounded track")
		}
	}
	if r.dst != img || img.RGBAAt(at.Min.X+at.Dx()/2, at.Max.Y-2) != lerp(p.active, p.card, .2) {
		t.Fatal("lost the low fill or retained its clip")
	}
}

func TestTesseraLampDialGlyph(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	p := r.tessPalette()
	tile := tessera.Placed{On: true, HS: &[2]float64{180, 65},
		Lamp: &tessera.Lamp{Color: true, White: true, MinK: 2200, MaxK: 6200}}
	for _, tc := range []struct{ side, scale int }{{32, 480}, {49, 1024}, {61, 1280}, {92, 1920}, {176, 960}} {
		b := image.Rect(0, 0, tc.side, tc.side)
		cell := r.tessPaint(tc.scale)
		draw := func(icon string) *image.RGBA {
			cell.dst = image.NewRGBA(b)
			tile.Icon = icon
			cell.tessLampBadge(b, tile, p, p.card)
			return cell.dst
		}
		for _, kelvin := range []int{0, 4200} {
			tile.Lamp.NowK = kelvin
			// Leave the dial and marker in place to isolate just the glyph.
			empty := draw("")
			for _, icon := range []string{"floor-lamp", "bicycle", "air-conditioner", "data-matrix-scan"} {
				ink := diffBounds(draw(icon), empty)
				if ink.Empty() || icon == "floor-lamp" && ink.Dy() < min(tc.side/2, 82) {
					t.Errorf("%d px dial, %d K: %s too small at %v", tc.side, kelvin, icon, ink)
				}
				// Even the corners of a square icon must clear the arc and pip.
				x, y := tc.side/2, tc.side/2
				dx := max(x-ink.Min.X, ink.Max.X-x)
				dy := max(y-ink.Min.Y, ink.Max.Y-y)
				radius := tc.side*69/200 + 1
				if dx*dx+dy*dy > radius*radius {
					t.Errorf("%d px dial, %d K: %s reaches into the ring at %v", tc.side, kelvin, icon, ink)
				}
			}
		}
	}
}
