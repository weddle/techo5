//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraVacuumFloorPath(t *testing.T) {
	for _, size := range []image.Point{{108, 119}, {296, 392}, {610, 380}, {1840, 84}, {112, 1560}} {
		b := image.Rectangle{Max: size}.Add(image.Pt(26, 57))
		first := planFloorPath(b, "cleaning", 0, 0)
		next := planFloorPath(b, "cleaning", time.Second, time.Second)
		if first.center == next.center || first.lane < 0 || first.end == next.end {
			t.Fatalf("%v: no cleaning motion", size)
		}
		if first.left >= first.right || !first.disc(first.center).In(b) || !first.disc(first.home).In(b) {
			t.Fatalf("%v: robot outside floor %+v", size, first)
		}
		if stopped := planFloorPath(b, "paused", time.Second, time.Minute); stopped != next {
			t.Fatalf("%v: pause changed pose", size)
		}
		returning := planFloorPath(b, "returning", time.Second, 5*time.Second)
		if returning.end != next.end || returning.lane != next.lane || returning.center.X >= next.center.X {
			t.Fatalf("%v: return failed to approach dock or left a new mark", size)
		}
		for _, state := range []string{"docked", "unavailable", "idle", "unknown"} {
			p := planFloorPath(b, state, 0, 0)
			if p.lane != -1 || p != planFloorPath(b, state, 15*time.Second, time.Minute) || state == "docked" && p.center != p.home {
				t.Errorf("%v: false activity in %s", size, state)
			}
		}
	}
}

func TestTesseraVacuumFloorInkAndControls(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config"))
	for _, tc := range []struct {
		span, kind, state, keys string
		size                    image.Point
	}{
		{"tall", "floor", "cleaning", "pause,dock", image.Pt(112, 188)},
		{"square", "floor_wood", "paused", "start,dock", image.Pt(228, 195)},
		{"full", "floor_wood", "returning", "", image.Pt(229, 201)},
		{"square", "floor", "error", "dock", image.Pt(620, 480)},
		{"tall", "floor_wood", "docked", "start", image.Pt(108, 436)},
		{"full", "floor", "unavailable", "", image.Pt(840, 158)},
	} {
		l := tessOneControl("vacuum.den", tc.state, `{"supported_features":12468}`, `{"size":"`+tc.span+`","controls":"`+tc.kind+`"}`, `{"bat":65,"room":"Dining room","vc":{"pg":37,"ar":12.75}}`)
		p := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		p.Name = "Downstairs hall and dining room"
		box := image.Rectangle{Max: tc.size}.Add(image.Pt(16, 16))
		canvas := image.NewRGBA(box.Inset(-16))
		r := newRenderer(canvas)
		pal := r.tessPalette()
		now := time.Unix(1000, 0)
		zones := r.tessTile(box, p, pal, dashAdjusting{}, now)
		f := planFloor(box, p, now)
		var keys []string
		for i, z := range zones {
			if !z.r.In(box) || min(z.r.Dx(), z.r.Dy()) < tessMinKey || z.r.Overlaps(f.ground) || z.r.Overlaps(f.labels) || i > 0 && z.r.Overlaps(zones[0].r) {
				t.Errorf("misplaced %s on %v", z.ctl, tc)
			}
			keys = append(keys, z.ctl)
		}
		if strings.Join(keys, ",") != tc.keys {
			t.Errorf("wrong keys for %v: %q", tc, keys)
		}
		if !f.ground.In(box) || !f.robot.In(f.ground) || !f.dock.In(f.ground) {
			t.Fatalf("scene escaped %v", tc)
		}
		if p.Robot.Progress == 37 {
			y, x := f.ground.Max.Y, box.Min.X+box.Dx()*37/100
			fill := pal.accent
			if tc.state == "paused" {
				fill = pal.sub
			}
			if canvas.RGBAAt(x-1, y) != fill || canvas.RGBAAt(x, y) == fill {
				t.Errorf("%v: misplaced progress stripe", tc)
			}
		}
		c := canvas.RGBAAt(f.ground.Min.X+f.ground.Dx()/2, f.ground.Min.Y+3)
		if (c.R > c.B) != (tc.kind == "floor_wood") {
			t.Errorf("wrong material for %v: %v", tc, c)
		}
		for y := canvas.Rect.Min.Y; y < canvas.Rect.Max.Y; y++ {
			for x := canvas.Rect.Min.X; x < canvas.Rect.Max.X; x++ {
				if !image.Pt(x, y).In(box) && canvas.RGBAAt(x, y).A != 0 {
					t.Fatalf("ink outside %v at %d,%d", tc, x, y)
				}
			}
		}
	}
}

func TestTesseraVacuumFloorFullAndOneRow(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config"))
	for _, size := range []string{"wide", "full"} {
		l := tessOneControl("vacuum.den", "docked", `{"supported_features":8192}`, `{"size":"`+size+`","controls":"floor_wood"}`, `{}`)
		v := tessera.Place(l, 1, 1)
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, 240, 240)))
		r.draw(scene{now: time.Unix(1000, 0), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
		zones, _ := r.dash()
		var hasFloor, hasStart bool
		for _, z := range zones {
			if z.tess != 1 {
				continue
			}
			if f := z.tessFloor; f != nil {
				hasFloor = true
				if z.ctl != "" || !f.ground.In(z.r) || !f.robot.In(f.dock) {
					t.Errorf("misplaced floor in %s", size)
				}
			}
			hasStart = hasStart || z.ctl == "start"
		}
		if !hasStart || hasFloor != (size == "full") {
			t.Errorf("bad %s rendering: start %v floor %v", size, hasStart, hasFloor)
		}
	}
}
