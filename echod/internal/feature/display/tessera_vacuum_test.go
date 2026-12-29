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
		got, err := tessCovers.load(e, image.Pt(90, 90))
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
