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

func TestTesseraHistoryPanelTargets(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	calls := tessCalls(t)
	value := 3.5
	line := &tessera.History{Hours: 24, Kind: "line", Start: 3600, End: 90000, Unit: "W", Dec: 1, Values: make([]*float64, 24), Dom: []float64{0, 4}}
	line.Values[0] = &value
	timeline := &tessera.History{Hours: 1, Start: 3600, End: 7200, Kind: "timeline", States: []tessera.HistoryState{{Name: "Active", RGB: 0xff8800, Seconds: 1800}}, Seg: [][]int{{0, 0, 0, 1800, 1800}, {48, -1, 1800, 3600, 1800}}}
	for _, size := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {600, 1024}, {768, 1280}, {800, 1280}, {1920, 1080}} {
		bounds := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(bounds))
		for _, h := range []*tessera.History{line, timeline, {Hours: 24, Loading: true}, {Hours: 24, TimedOut: true}, {Hours: 1, Kind: "line"}} {
			entity := "sensor.demo"
			if h == line {
				entity = "input_number.demo"
			}
			v := tessera.Place(tessOneControl(entity, "3", `{"min":0,"max":10,"step":0.5}`, `{}`, ""), 4, 2)
			tile := v.Pages[0].Tiles[0]
			v.Panel = &tessera.Panel{Tile: tile, History: h}
			s := scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true}
			r.draw(s)
			zones, _ := r.dash()
			checkHistoryEdge(t, r, s, zones)
			seen := map[string]bool{}
			for i, z := range zones {
				if !z.tessPanel || z.tessRev != v.Rev || z.entity != tile.Entity || !z.r.In(bounds) || min(z.r.Dx(), z.r.Dy()) < 24 {
					t.Errorf("%v: invalid %s %v", size, z.ctl, z.r)
				}
				for _, other := range zones[:i] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%v: overlapping %s and %s", size, z.ctl, other.ctl)
					}
				}
				seen[z.ctl] = true
				if z.ctl != historyCursor {
					continue
				}
				d := &Display{r: r, poke: make(chan struct{}, 1)}
				y := (z.r.Min.Y + z.r.Max.Y) / 2
				d.tessHold(z.r.Min.X, y)
				first := historyReading(tile, h, d.dashAdjust)
				if h == line && !strings.Contains(first, "3.5 W") || h == timeline && !strings.Contains(first, "Active") {
					t.Error("missing touched value")
				}
				d.tessMove(z.r.Max.X-1, y)
				if d.dashDrag.sliding || d.dashDrag.scrolling || !strings.HasPrefix(historyReading(tile, h, d.dashAdjust), "—") {
					t.Error("graph drag changed page or bridged a gap")
				}
				d.tessRelease(z.r.Max.X-1, y)
				if d.dashAdjust.kind != "" || len(calls()) != 0 {
					t.Error("graph drag changed an entity")
				}
			}
			if !seen["panel-close"] || !seen["panel-history-1"] || !seen["panel-history-24"] || !seen["panel-history-168"] || seen[historyCursor] != (h == line || h == timeline) {
				t.Errorf("%v: missing controls %v", size, seen)
			}
			if h == line && (!seen["slider"] || !seen["up"] || !seen["down"]) {
				t.Errorf("%v: number controls lost", size)
			}
		}
	}
}

func checkHistoryEdge(t *testing.T, r *renderer, s scene, zones []dashTile) {
	t.Helper()
	d := &Display{r: r}
	y := r.h - 1
	for _, z := range zones {
		switch z.ctl {
		case "panel-history-1", "panel-history-24", "panel-history-168":
		default:
			continue
		}
		mid := (z.r.Min.X + z.r.Max.X) / 2
		for _, x := range []int{z.r.Min.X, mid, z.r.Max.X - 1} {
			if hit := d.tileAt(x, y); hit == nil || hit.ctl != z.ctl || d.tessNavStart(x, y, false) {
				t.Fatalf("%dx%d: %s lost bottom edge at %d", r.w, r.h, z.ctl, x)
			}
		}
		// Gaps and outside margins stay clear for bottom-edge pulls.
		for _, x := range []int{z.r.Min.X - 1, z.r.Max.X} {
			if d.tileAt(x, y) != nil || !d.tessNavStart(x, y, false) {
				t.Fatalf("%dx%d: %s claimed the gap at %d", r.w, r.h, z.ctl, x)
			}
		}
		if s.tessera.Panel.History.Loading && z.ctl == "panel-history-24" {
			// A press below the drawn key lights only the original key.
			top := z.r.Min.Y + 2
			fill, margin := r.dst.RGBAAt(mid, top), r.dst.RGBAAt(0, y)
			s.press = pressView{on: true, at: image.Pt(mid, y)}
			r.draw(s)
			if r.dst.RGBAAt(mid, top) == fill || r.dst.RGBAAt(mid, y) != margin {
				t.Fatalf("%dx%d: wrong range feedback at bottom edge", r.w, r.h)
			}
		}
	}
}

func TestTesseraHistoryNumberSubtitle(t *testing.T) {
	l := tessOneControl("number.threshold", "30", `{"min":0,"max":100,"step":1}`, `{}`, "")
	tile := tessera.Place(l, 4, 2).Pages[0].Tiles[0]
	slider := dashTile{ctl: "slider", adjust: tessZone(image.Rect(0, 0, 180, 48), tile, "rev").adjust}
	loading := &tessera.History{Hours: 1, Loading: true}
	cursor := dashAdjusting{entity: tile.Entity, kind: historyCursor}
	series := &tessera.History{Start: 1, End: 3601, Values: []*float64{new(25.0)}}
	for _, c := range []struct {
		h     *tessera.History
		zones []dashTile
		adj   dashAdjusting
		want  string
	}{
		{loading, nil, dashAdjusting{}, "30"},
		{loading, []dashTile{slider}, dashAdjusting{}, ""},
		{series, []dashTile{slider}, dashAdjusting{}, ""},
		{series, []dashTile{slider}, cursor, "Ø 25 · "},
		{&tessera.History{Words: [][]string{{"30", "Normal"}}}, []dashTile{slider}, dashAdjusting{}, "Normal"},
	} {
		if got := historySubtitle(tile, c.h, c.adj, c.zones); !strings.HasPrefix(got, c.want) || c.want == "" && got != "" {
			t.Errorf("subtitle %q, expected %q", got, c.want)
		}
	}
}

func TestTesseraHistorySwitchLayout(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, size := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {1280, 800}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		v := tessera.Place(tessOneControl("switch.desk", "off", `{}`, `{"controls":"toggle"}`, ""), 4, 3)
		tile := v.Pages[0].Tiles[0]
		h := &tessera.History{Hours: 1, Start: 3600, End: 7200, Kind: "timeline", States: []tessera.HistoryState{{Name: "Off", Seconds: 3600}}, Seg: [][]int{{0, 0, 0, 3600, 3600}}}
		for _, id := range []string{"", "history-power-on"} {
			v.Panel = &tessera.Panel{Tile: tile, History: h, HistorySwitch: id}
			var plot image.Rectangle
			for _, adj := range []dashAdjusting{{}, {entity: tile.Entity, kind: historyCursor, value: .5}} {
				r.tesseraPage(v, true, 0, adj, time.Unix(7200, 0))
				zones, _ := r.dash()
				power := 0
				for i, z := range zones {
					if !z.tessPanel || !z.r.In(r.dst.Bounds()) || z.entity != tile.Entity || z.tessRev != v.Rev || z.ctl == "power" {
						t.Fatalf("invalid history target %s", z.ctl)
					}
					for _, prev := range zones[:i] {
						if z.r.Overlaps(prev.r) {
							t.Fatalf("%v: %s overlaps %s", size, z.ctl, prev.ctl)
						}
					}
					if z.ctl == historyCursor {
						if !plot.Empty() && plot != z.r {
							t.Fatal("cursor moved chart")
						}
						plot = z.r
					}
					if strings.HasPrefix(z.ctl, "history-") {
						if z.ctl != id || min(z.r.Dx(), z.r.Dy()) < 36 || z.adjust != nil {
							t.Fatal("invalid switch size or gesture")
						}
						power++
					}
				}
				if plot.Empty() || power > 1 || (power == 1) != (id != "") {
					t.Errorf("%v: switch %q count %d, chart %v", size, id, power, plot)
				}
			}
		}
	}
}
