//go:build !dot && !spot

package display

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraRobotStillContainsWholeMap(t *testing.T) {
	for _, invalid := range []string{"image.foo?a", "image.a/b", "camera.demo.url", "camera.a,foo", "image.", "camera.", "https://example.invalid"} {
		if _, err := fetchTessStill(context.Background(), invalid, 90); err == nil {
			t.Error("invalid entity accepted")
		}
	}
	// A colored edge at each side of a wide still survives a square tile.
	im := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 300; x++ {
			c := color.RGBA{140, 140, 140, 255}
			if x < 40 {
				c = color.RGBA{255, 0, 0, 255}
			} else if x > 259 {
				c = color.RGBA{0, 255, 0, 255}
			}
			im.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	old := fetchTessStill
	t.Cleanup(func() { fetchTessStill = old })
	fetchTessStill = func(_ context.Context, e string, w int) ([]byte, error) {
		if !tessImageEntity.MatchString(e) || w != 90 {
			t.Errorf("wrong still or width %s %d", e, w)
		}
		return buf.Bytes(), nil
	}
	for _, e := range []string{"image.vacuum", "camera.map"} {
		got, err := tessCovers.load(context.Background(), e, image.Pt(90, 90))
		if err != nil {
			t.Fatal(err)
		}
		if got.RGBAAt(4, 45).R < 250 || got.RGBAAt(85, 45).G < 250 || got.RGBAAt(43, 0).A != 0 {
			t.Errorf("map cropped or margins filled: %s", e)
		}
	}
}

func robotTestTile(kind string) tessera.Placed {
	l := tessOneControl("vacuum.demo", "docked", `{"supported_features":28852,"battery_level":94}`, `{"size":"square","controls":"`+kind+`"}`, `{"chg":1,"vc":{"rooms":[["kitchen","Kitchen","F04DE",0],["hall","Hall","F0769",1],["dining","Dining","",0]],"floors":["Main","Upstairs"]}}`)
	tile := tessera.Place(l, 4, 2).Pages[0].Tiles[0]
	tile.Name = "Downstairs"
	for i := range tile.Robot.Rooms {
		room := &tile.Robot.Rooms[i]
		room.Key = "vacuum-pick:" + room.ID
	}
	if kind == "routines" {
		tile.Choices = []tessera.Choice{{Label: "Ground floor", Value: "1:button.floor:Ground floor"}, {Label: "Spot clean", Value: "1:button.spot:Spot clean"}}
	}
	return tile
}

func TestTesseraRobotLargeTileTargets(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	for _, size := range []image.Point{{800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {768, 1280}, {800, 1280}, {240, 1920}, {1920, 240}} {
		bounds := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(bounds))
		for _, kind := range []string{"map", "rooms", "map_rooms", "routines"} {
			p := robotTestTile(kind)
			v := tessera.View{Columns: 4, Rows: 2, Rev: "abc", Pages: []tessera.PageView{{Tiles: []tessera.Placed{p}}}}
			r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
			zones, _ := r.dash()
			var body image.Rectangle
			var seen []dashTile
			var start, choice bool
			for _, z := range zones {
				if z.tess != 1 {
					continue
				}
				if z.ctl == "" {
					body = z.r
					continue
				}
				if z.r.Empty() || !z.r.In(bounds) {
					t.Errorf("%v %s: key outside screen", size, kind)
				}
				for _, prev := range seen {
					if z.r.Overlaps(prev.r) {
						t.Errorf("%v %s: %s overlaps %s", size, kind, z.ctl, prev.ctl)
					}
				}
				seen = append(seen, z)
				start = start || z.ctl == "start"
				choice = choice || strings.HasPrefix(z.ctl, "vacuum-")
			}
			if body.Empty() {
				t.Errorf("%v %s: missing body", size, kind)
			}
			for _, z := range seen {
				if !z.r.In(body) {
					t.Errorf("%v %s: %s outside card", size, kind, z.ctl)
				}
			}
			if min(size.X, size.Y) >= 480 && (!start || !choice) {
				t.Errorf("%v %s: missing controls %v", size, kind, seen)
			}
		}
	}
}

func TestTesseraRobotLongListsOpenSheet(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	for _, kind := range []string{"rooms", "routines"} {
		tile := robotTestTile(kind)
		want := "vacuum-" + kind
		for j := 0; j < 20; j++ {
			k := strconv.Itoa(j)
			tile.Choices = append(tile.Choices, tessera.Choice{Value: k, Label: "Routine " + k})
			tile.Robot.Rooms = append(tile.Robot.Rooms, tessera.VacuumRoom{ID: k, Name: "Room " + k, Key: "vacuum-pick:" + k})
		}
		v := tessera.View{Columns: 4, Rows: 3, Rev: "abc", Pages: []tessera.PageView{{Tiles: []tessera.Placed{tile}}}}
		r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
		zones, _ := r.dash()
		found := false
		for _, z := range zones {
			if z.ctl == want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing %s overflow", kind)
		}
	}
}

func TestTesseraRobotSettingsSharePanelWithRoutines(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	tile := robotTestTile("routines")
	tile.Controls = []string{"routines"}
	for i := 0; i < 6; i++ {
		k := strconv.Itoa(i)
		tile.VacuumSettings = append(tile.VacuumSettings, tessera.VacuumSetting{Label: "Program " + k, Icon: "water-outline", Key: "vacuum-select:" + k, Active: i == 3})
	}
	tile.Keys["buttons"] = append(tile.Keys["buttons"], tessera.ControlKey{ID: "vacuum-routines", Icon: "tune"})
	for _, size := range []image.Point{{800, 480}, {1280, 800}, {768, 1280}} {
		bounds := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(bounds))
		v := tessera.View{Columns: 4, Rows: 2, Rev: "abc", Pages: []tessera.PageView{{Tiles: []tessera.Placed{tile}}}}
		draw := func() []dashTile {
			r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
			zones, _ := r.dash()
			return zones
		}
		key := false
		for _, z := range draw() {
			if z.ctl == "vacuum-routines" {
				key = true
			}
		}
		if !key {
			t.Fatal("missing settings shortcut")
		}
		seen := make(map[string]bool)
		for page := 0; page < 2; page++ {
			v.Panel = &tessera.Panel{Tile: tile, Page: page}
			zones := draw()
			for i, z := range zones {
				if !z.tessPanel || z.r.Empty() || !z.r.In(bounds) {
					t.Errorf("missing panel target %v", size)
				}
				for _, prev := range zones[:i] {
					if z.r.Overlaps(prev.r) {
						t.Errorf("overlap %s %s", z.ctl, prev.ctl)
					}
				}
				seen[z.ctl] = true
			}
		}
		if !seen["panel-next"] || !seen["panel-prev"] || !seen["routine:"+tile.Choices[1].Value] {
			t.Fatalf("incomplete panel %v", seen)
		}
		for _, opt := range tile.VacuumSettings {
			if !seen[opt.Key] {
				t.Errorf("setting lost across pages on %v", size)
			}
		}
	}
}

func TestTesseraRobotOptionsRemainLegible(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	p := robotTestTile("routines")
	p.Controls = []string{"routines"}
	ids := map[string]bool{}
	for i := 0; i < 12; i++ {
		id := "vacuum-select:" + strconv.Itoa(i)
		p.VacuumSettings = append(p.VacuumSettings, tessera.VacuumSetting{Key: id, Label: "Long cleaning mode " + strconv.Itoa(i), Icon: "robot-vacuum", Active: i == 0})
		ids[id] = true
	}
	for _, c := range p.Choices {
		ids["routine:"+c.Value] = true
	}
	for _, size := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {1280, 800}, {800, 1280}} {
		bounds := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(bounds))
		v := tessera.View{Columns: 4, Rows: 2, Rev: "test", Pages: []tessera.PageView{{Tiles: []tessera.Placed{p}}}, Panel: &tessera.Panel{Tile: p}}
		seen := map[string]bool{}
		for page := 0; page < 20; page++ {
			v.Panel.Page = page
			r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
			zones, _ := r.dash()
			next := false
			for i, z := range zones {
				if !z.tessPanel || z.tessRev != v.Rev || z.entity != p.Entity || z.ctl == "" || min(z.r.Dx(), z.r.Dy()) < 24 || !z.r.In(bounds) {
					t.Errorf("%v bad option %s at %v", size, z.ctl, z.r)
				}
				for _, other := range zones[:i] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%v option overlapped another", size)
					}
				}
				if ids[z.ctl] && seen[z.ctl] {
					t.Errorf("%v repeated an option", size)
				}
				seen[z.ctl] = true
				next = next || z.ctl == "panel-next"
			}
			if !next {
				break
			}
		}
		for id := range ids {
			if !seen[id] {
				t.Errorf("%v missing %s", size, id)
			}
		}
	}
}

func TestTesseraVacuumLargeFacesKeepBackgroundForMainCard(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	const w, h = 1280, 800
	b := image.Rect(0, 0, w, h)
	r := newRenderer(image.NewRGBA(b))
	pal := r.palette(dashboard.Theme{})
	for _, kind := range []string{"routines", "rooms"} {
		p := robotTestTile(kind)
		seen := 0
		r.tessRobotChoices(b, p, pal, pal.card, func(at image.Rectangle, id string) {
			seen++
			if !at.In(b.Inset(64)) || at.Empty() || id == "" {
				t.Errorf("%s action extends onto blank background %v", kind, at)
			}
			if kind == "routines" && at.Dy() > 86 {
				t.Errorf("unpainted routine target %v", at)
			}
		})
		if seen < 2 {
			t.Errorf("%s choices missing", kind)
		}
	}
}

func TestTesseraVacuumRoomLabelsStayInsideTallTiles(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	for _, size := range []image.Point{{145, 266}, {112, 238}, {149, 296}} {
		canvas := image.NewRGBA(image.Rect(0, 0, size.X+40, size.Y+40))
		r := newRenderer(canvas)
		box := canvas.Bounds().Inset(20)
		p := robotTestTile("rooms")
		p.Robot.Rooms = p.Robot.Rooms[:2]
		p.Keys["buttons"] = p.Keys["buttons"][:1]
		pal := r.palette(dashboard.Theme{})
		if _, ok := r.tessRobot(box, p, pal, pal.card); !ok {
			t.Fatalf("no room tile on %v", size)
		}
		for y := 0; y < canvas.Bounds().Max.Y; y++ {
			for x := 0; x < canvas.Bounds().Max.X; x++ {
				if !image.Pt(x, y).In(box) && canvas.RGBAAt(x, y).A != 0 {
					t.Fatalf("vacuum %v painted beyond tile at (%d,%d)", size, x, y)
				}
			}
		}
	}
}

func TestTesseraRobotButtonHierarchy(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, tc := range []struct{ state, flags, keys, primary string }{
		{"docked", "24592", "start,vacuum-rooms", "start"},
		{"idle", "24592", "start,dock,vacuum-rooms", "start"},
		{"cleaning", "20", "pause,dock", "pause"},
		{"paused", "8208", "start,dock", "start"},
		{"docked", "16384", "vacuum-rooms", ""},
		{"unavailable", "24592", "", ""},
	} {
		l := tessOneControl("vacuum.hall", tc.state, `{"supported_features":`+tc.flags+`}`, `{"controls":"buttons","size":"square"}`, `{"bat":75,"vc":{"rooms":[["hall","Hall","",0]]}}`)
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		for _, size := range []image.Point{{618, 478}, {222, 204}, {310, 224}} {
			canvas := image.NewRGBA(image.Rectangle{Max: size})
			r := newRenderer(canvas)
			p := r.tessPalette()
			keys := r.tessTile(canvas.Rect, tile, p, dashAdjusting{}, time.Time{})
			var got []string
			for _, z := range keys {
				got = append(got, z.ctl)
				mid := z.r.Min.Y + z.r.Dy()/2
				if lit := canvas.RGBAAt(z.r.Min.X+4, mid) == p.accent; lit != (tc.primary == z.ctl) {
					t.Errorf("%s %v: emphasis on %q = %t", tc.state, size, z.ctl, lit)
				}
			}
			if strings.Join(got, ",") != tc.keys {
				t.Errorf("%s %v: controls %v, want %s", tc.state, size, got, tc.keys)
			}
			if size.X == 618 && tc.state == "docked" && tc.primary != "" && len(keys) > 0 {
				top := canvas.Rect.Inset(28)
				top.Max.Y = keys[0].r.Min.Y - 1
				lo, hi := top.Max.X, top.Min.X
				for y := top.Min.Y; y < top.Max.Y; y++ {
					for x := top.Min.X; x < top.Max.X; x++ {
						if canvas.RGBAAt(x, y) != p.card {
							lo = min(lo, x)
							hi = max(hi, x)
						}
					}
				}
				if lo > hi || abs(lo+hi-size.X) > 10 {
					t.Errorf("robot heading not centered above buttons: %d..%d", lo, hi)
				}
			}
		}
	}
}

func TestTesseraRobotNarrowMap(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, size := range []image.Point{{116, 204}, {116, 474}, {108, 182}} {
		for _, kind := range []string{"map", "map_rooms"} {
			p := robotTestTile(kind)
			if kind == "map_rooms" {
				p.Robot.Rooms = p.Robot.Rooms[:2]
			}
			p.Keys["buttons"] = append(p.Keys["buttons"], tessera.ControlKey{ID: "vacuum-routines", Icon: "tune"})
			b := image.Rectangle{Max: size}
			r := newRenderer(image.NewRGBA(b))
			pal := r.tessPalette()
			zones, ok := r.tessRobot(b, p, pal, pal.card)
			if !ok {
				t.Errorf("%s %v lost map to footer", kind, size)
				continue
			}
			var picture, start, options bool
			var picks int
			for i, z := range zones {
				if !z.r.In(b) || min(z.r.Dx(), z.r.Dy()) < tessMinKey {
					t.Errorf("%s %v invalid %s at %v", kind, size, z.ctl, z.r)
				}
				for _, prev := range zones[:i] {
					if z.r.Overlaps(prev.r) {
						t.Errorf("%s %v overlapping controls", kind, size)
					}
				}
				picture = picture || z.ctl == "vacuum-rooms" && z.r.Min.Y < size.Y/4
				start = start || z.ctl == "start"
				options = options || z.ctl == "vacuum-routines"
				if strings.HasPrefix(z.ctl, "vacuum-pick:") {
					picks++
				}
			}
			if !picture || !start || !options || picks != len(p.Robot.Rooms) {
				t.Errorf("%s %v: map, transport, options or room names missing", kind, size)
			}
		}
	}
}

func TestTesseraRobotMissingMap(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for lang, words := range vacuumWords {
		if words["map_unavailable"] == "" {
			t.Errorf("missing map explanation in %q", lang)
		}
	}
	b := image.Rect(0, 0, 620, 478)
	r := newRenderer(image.NewRGBA(b))
	p := robotTestTile("map")
	pal := r.tessPalette()
	zones, ok := r.tessRobot(b, p, pal, pal.card)
	if !ok {
		t.Fatal("missing map tile")
	}
	for _, z := range zones {
		if z.ctl != "vacuum-rooms" || z.r.Dx() < b.Dx()/2 {
			continue
		}
		// A caption has ink on each side of the narrow map glyph.
		left, right := false, false
		mid := z.r.Min.X + z.r.Dx()/2
		for y := z.r.Min.Y + z.r.Dy()/2; y < z.r.Max.Y; y++ {
			for x := z.r.Min.X; x < z.r.Max.X; x++ {
				if r.dst.RGBAAt(x, y).A == 0 {
					continue
				}
				left = left || x < mid-56
				right = right || x > mid+56
			}
		}
		if !left || !right {
			t.Error("missing map has no readable explanation")
		}
		return
	}
	t.Fatal("no map area")
}
