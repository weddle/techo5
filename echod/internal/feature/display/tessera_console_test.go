//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func consolePoint(track image.Rectangle, f float64) image.Point {
	x, y := dialFor(track).point(f)
	return image.Pt(int(x), int(y))
}

func TestTesseraConsoleTargets(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "settings"))
	p := tessera.PageView{Sections: []tessera.Section{{Col: 1, Cols: 3, Rows: 1, Place: "console"}}}
	level := &tessera.Level{Kind: "brightness", Value: 60, Max: 100, Step: 1}
	for i, c := range []*tessera.Instrument{
		{Scope: 7, Button: "off", Icon: "power", Level: level},
		{Scope: 8, Level: &tessera.Level{Kind: "temperature", Value: 19, Min: 10, Max: 30, Step: .5}},
		{Scope: 9, Button: "start", Icon: "play"},
	} {
		id := []string{"light.desk", "climate.room", "vacuum.floor"}[i]
		p.Tiles = append(p.Tiles, tessera.Placed{I: i, Col: i + 1, Cols: 1, Rows: 1, Entity: id, Name: "Studio", Taps: true, Detail: true, Level: c.Level, Instrument: c})
	}
	v := tessera.View{Rev: "demo", Pages: []tessera.PageView{p}, Columns: 4, Rows: 3}
	for _, sz := range placeSizes {
		frame := image.NewRGBA(image.Rectangle{Max: sz})
		r := newRenderer(frame)
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
		d := Display{r: r}
		zs, _ := r.dash()
		for _, body := range zs {
			if body.tess != 0 || body.tessRev != v.Rev || body.r.Empty() {
				continue
			}
			for x := body.r.Min.X; x < body.r.Max.X; x++ {
				tile := d.tileAt(x, body.r.Max.Y-max(2, body.r.Dy()/10))
				if tile == nil || tile.ctl != "" || tile.adjust != nil || tile.tess != 0 {
					t.Fatalf("active caption %v x=%d %+v", sz, x, tile)
				}
			}
		}
		var keys, rings int
		for _, z := range zs {
			if z.tess == 0 {
				continue
			}
			if !z.r.In(frame.Bounds()) {
				t.Fatalf("outside screen %v %+v", sz, z)
			}
			center := z.r.Min.Add(z.r.Max).Div(2)
			if z.ctl != tessMore && z.tessGrant != p.Tiles[z.tess-1].Instrument.Scope {
				t.Fatal("control scope", sz, z.ctl)
			}
			switch {
			case z.ctl == tessMore:
				if z.adjust != nil || !z.sameTessZone(d.tileAt(center.X, center.Y)) {
					t.Fatalf("readout %v %+v", sz, z)
				}
			case z.ctl == consoleArc:
				rings++
				if z.adjust == nil || z.containsPoint(center) || z.containsPoint(z.r.Min) || z.containsPoint(image.Pt(center.X, z.r.Max.Y-5)) {
					t.Fatal("unpainted track", sz)
				}
				for _, f := range []float64{.02, .2, .5, .8, .98} {
					pt := consolePoint(z.r, f)
					if !z.sameTessZone(d.tileAt(pt.X, pt.Y)) {
						t.Fatal("unreachable track", sz, pt)
					}
				}
			case strings.HasPrefix(z.ctl, consoleKey):
				keys++
				if z.adjust != nil || z.r.Dy() < 32 || z.containsPoint(z.r.Min) || !z.sameTessZone(d.tileAt(center.X, center.Y)) {
					t.Fatal("key bounds", sz, z.ctl)
				}
				for _, q := range zs {
					if q.ctl == consoleArc && q.tess == z.tess {
						for y := z.r.Min.Y; y < z.r.Max.Y; y++ {
							for x := z.r.Min.X; x < z.r.Max.X; x++ {
								if pt := image.Pt(x, y); z.containsPoint(pt) && q.containsPoint(pt) {
									t.Fatal("key overlaps dial", sz, pt)
								}
							}
						}
					}
				}
			default:
				t.Fatal("unexpected control", sz, z.ctl)
			}
		}
		if sz.X >= 800 && sz.Y >= 480 && (keys != 2 || rings != 2) {
			t.Errorf("missing controls %v keys=%d rings=%d", sz, keys, rings)
		}
	}
}

func TestTesseraConsoleSweep(t *testing.T) {
	box := image.Rect(10, 10, 190, 190)
	tile := dashTile{r: box, tessTrack: box, ctl: consoleArc, adjust: &dashboard.Adjust{Entity: "light.desk", Kind: "brightness", Min: 0, Max: 100, Step: 5}}
	point := func(f float64) image.Point { return consolePoint(box, f) }
	d := Display{}
	for _, kind := range []string{"jitter", "held", "cross center", "jump", "exit", "turn"} {
		dr := drawnDrag{tile: &tile, down: true, at: point(.3), held: kind == "held"}
		d.dashAdjust = dashAdjusting{}
		d.tessDialMove(&dr, point(.31))
		if dr.sliding || d.dashAdjust.entity != "" {
			t.Fatal("jitter")
		}
		if kind == "jitter" {
			continue
		}
		d.tessDialMove(&dr, point(.4))
		switch kind {
		case "cross center":
			d.tessDialMove(&dr, image.Pt(100, 100))
		case "jump":
			d.tessDialMove(&dr, point(.87))
		case "exit":
			d.tessDialMove(&dr, image.Pt(201, 25))
		}
		d.tessDialMove(&dr, point(.5))
		if kind == "turn" {
			if !dr.sliding || d.dashAdjust.value != 50 || d.dashAdjust.kind != "brightness" {
				t.Fatal("preview", d.dashAdjust)
			}
			if _, ok := dialStep(dr, point(.82)); ok {
				t.Fatal("jump at lift")
			}
		} else if dr.sliding || d.dashAdjust.entity != "" {
			t.Fatal("cancel did not stick", kind)
		}
	}
}

// Even malformed or stale display data cannot put a lock action on a
// console. The disk is a local view key. Its label and caption are inert.
func TestTesseraConsoleLockStatusOnly(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "settings"))
	for _, size := range []image.Point{{78, 81}, {192, 138}, {310, 220}, {768, 300}} {
		frame := image.NewRGBA(image.Rectangle{Max: size})
		r := newRenderer(frame)
		slot := tessPlace{box: frame.Bounds(), console: true, pal: r.tessPalette()}
		for _, state := range []string{"locked", "unlocked", "locking", "jammed", "unknown"} {
			p := tessera.Placed{I: 4, Entity: "lock.front", Name: "Entrance", State: state, Value: state, Taps: true,
				Instrument: &tessera.Instrument{Scope: 22, Button: "unlock", Icon: "lock-open-outline"}}
			zones := r.tessPlace(slot, p, "live", dashAdjusting{}, time.Time{})
			r.setDash(zones, frame.Bounds().Dy())
			d := Display{r: r}
			count := 0
			for _, z := range zones {
				if z.tess == 0 {
					continue
				}
				if z.ctl != consoleMore || z.tess != 5 || z.entity != p.Entity || z.tessRev != "live" || z.tessGrant != 0 || z.adjust != nil {
					t.Fatal("unsafe lock control", size, z)
				}
				center := z.r.Min.Add(z.r.Max).Div(2)
				if !z.sameTessZone(d.tileAt(center.X, center.Y)) || z.containsPoint(z.r.Min) {
					t.Fatal("status geometry", size)
				}
				count++
			}
			if size.X >= 192 && count != 1 || size.X < 192 && count != 0 {
				t.Fatal("wrong status target count", size, count)
			}
			for y := size.Y * 3 / 4; y < size.Y; y++ {
				if z := d.tileAt(size.X/2, y); z == nil || z.ctl != "" || z.tess != 0 || z.adjust != nil {
					t.Fatalf("caption acts on %s %v at %d: %+v", state, size, y, z)
				}
			}
			p.Passive = true
			for _, z := range r.tessPlace(slot, p, "live", dashAdjusting{}, time.Time{}) {
				if z.tess != 0 || z.ctl != "" || z.adjust != nil {
					t.Fatal("disabled lock is interactive")
				}
			}
		}
	}
}
