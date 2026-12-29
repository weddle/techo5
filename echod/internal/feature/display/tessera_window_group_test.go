//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraWindowGroupLayout(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config"))
	rows := make([]tessera.CoverRow, 24)
	for i := range rows {
		rows[i] = tessera.CoverRow{Name: "Bedroom curtain " + strconv.Itoa(i+1), Icon: "curtains", Position: 55, Tilt: 32, State: "open", Enabled: true}
	}
	rows[2].Gone, rows[3].Enabled = true, false
	for _, size := range []image.Point{{240, 240}, {240, 320}, {320, 240}, {240, 640}, {640, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {1024, 1024}, {2560, 720}} {
		frame := image.NewRGBA(image.Rectangle{Max: size})
		r := newRenderer(frame)
		g := &tessera.CoverPage{Scope: 33, Count: len(rows)}
		p := &tessera.Panel{Covers: g, Tile: tessera.Placed{Name: "Bedroom", Entity: "cover.room", State: "open", ControlData: tessera.ControlData{CoverInfo: &tessera.CoverReadings{Battery: 56, Position: 55, Tilt: 32}}}}
		render := func() []dashTile {
			r.tessWindowCard(p, "rev", dashAdjusting{}, r.tessPalette(), time.Time{})
			zs, _ := r.dash()
			for j, z := range zs {
				if !z.tessPanel || z.tessRev != "rev" || z.entity != "cover.room" || !z.r.In(frame.Bounds()) || min(z.r.Dx(), z.r.Dy()) < 24 {
					t.Fatal(size, z, "bad hit zone")
				}
				for _, o := range zs[:j] {
					if z.r.Overlaps(o.r) {
						t.Fatal(size, o, z, "overlap")
					}
				}
			}
			return zs
		}
		gotEntry := false
		for _, z := range render() {
			if z.ctl == "panel-covers" && z.tessGrant == g.Scope {
				gotEntry = true
			}
		}
		if !gotEntry {
			t.Fatal(size, "missing group key beside battery")
		}
		g.Rows = rows
		counts := make([]int, len(rows))
		for p.Page = 0; p.Page < len(rows); p.Page++ {
			next, prev, back := false, false, false
			for _, z := range render() {
				if z.tessGrant != g.Scope || z.adjust != nil {
					t.Fatal(size, "unscoped target or live slider on list")
				}
				switch z.ctl {
				case "panel-next":
					next = true
				case "panel-prev":
					prev = true
				case "panel-close":
					back = true
				default:
					num, ok := strings.CutPrefix(z.ctl, "cover-row:")
					i, err := strconv.Atoi(num)
					if !ok || err != nil || i < 0 || i >= len(rows) {
						t.Fatal("unexpected group action", z.ctl)
					}
					counts[i]++
				}
			}
			if !back || prev != (p.Page > 0) {
				t.Fatal(size, "lost navigation")
			}
			if !next {
				break
			}
		}
		for i, count := range counts {
			want := 1
			if !rows[i].Enabled || rows[i].Gone {
				want = 0
			}
			if count != want {
				t.Fatal(size, "duplicate, disabled or missing target", i, count)
			}
		}
	}
}

func TestTesseraWindowListControls(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config"))
	rows := []tessera.CoverRow{
		{Name: "East", State: "open", Icon: "blinds-open", Position: 100, Tilt: 20, Enabled: true, PositionKey: "cover-list:0:position"},
		{Name: "West", State: "closed", Icon: "curtains", Position: 0, Tilt: -1, Enabled: true, Motors: []tessera.ControlKey{
			{ID: "cover-list:1:open", Icon: "arrow-expand-horizontal"},
			{ID: "cover-list:1:stop", Icon: "stop"},
			{ID: "cover-list:1:close", Icon: "arrow-collapse-horizontal", Disabled: true},
		}},
		{Name: "Slats", State: "open", Icon: "blinds-open", Position: -1, Tilt: 100, Enabled: true},
		{Name: "East", State: "closed", Icon: "blinds", Position: 0, Tilt: 24},
		{Name: "Office", State: "unavailable", Icon: "blinds", Gone: true, Position: -1, Tilt: -1},
	}
	for _, size := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {480, 800}, {800, 480}, {1024, 600}, {1280, 800}, {1920, 1080}} {
		frame := image.NewRGBA(image.Rectangle{Max: size})
		r := newRenderer(frame)
		p := &tessera.Panel{Covers: &tessera.CoverPage{Scope: 54, Rows: rows, Count: len(rows)}, Tile: tessera.Placed{Name: "Office", Entity: "cover.room"}}
		seen := map[string]int{}
		for p.Page = 0; p.Page < len(rows); p.Page++ {
			r.tessWindowCard(p, "rev", dashAdjusting{}, r.tessPalette(), time.Time{})
			zones, _ := r.dash()
			next := false
			for j, z := range zones {
				if !z.tessPanel || z.tessGrant != 54 || z.entity != "cover.room" || z.tessRev != "rev" || !z.r.In(frame.Bounds()) || min(z.r.Dx(), z.r.Dy()) < tessMinKey {
					t.Fatal(size, "bad action", z)
				}
				for _, prev := range zones[:j] {
					if z.r.Overlaps(prev.r) {
						t.Fatal(size, "overlap", z, prev)
					}
				}
				key := z.ctl
				switch key {
				case "panel-close", "panel-prev":
					continue
				case "panel-next":
					next = true
					continue
				case "slider":
					tr := z.tessTrack
					if z.adjust == nil || z.adjust.Value != 100 || tr.Empty() || !tr.In(z.r) || z.tessSlide(image.Point{}, tr.Min.X, 0) != 0 || z.tessSlide(image.Point{}, tr.Max.X-1, 0) != 100 {
						t.Fatal(size, "invalid position control", z)
					}
					key = z.adjust.Kind
				}
				seen[key]++
			}
			if !next {
				break
			}
		}
		for _, key := range []string{"cover-row:0", "cover-row:1", "cover-row:2", "cover-list:0:position", "cover-list:1:open", "cover-list:1:stop", "disabled:cover-list:1:close"} {
			if seen[key] != 1 {
				t.Fatal(size, key, "missing or duplicated", seen)
			}
			delete(seen, key)
		}
		if len(seen) != 0 {
			t.Fatal(size, "unexpected actions", seen)
		}
	}
}
