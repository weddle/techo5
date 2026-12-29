//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraTodoPanelTargets(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("todo.notes", "1", `{}`, `{"size":"square"}`, `{"todo":{"v":1,"f":31,"n":1,"d":1,"i":[[7,2,"Shop today",-2],[2,1,"Call"]]}}`)
	v := tessera.Place(l, 4, 2)
	for _, size := range []image.Point{{240, 240}, {1920, 240}, {800, 480}, {1024, 600}, {1280, 800}, {768, 1280}} {
		bounds := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(bounds))
		for _, can := range []bool{false, true} {
			v.Panel = &tessera.Panel{Tile: v.Pages[0].Tiles[0], CanTick: can, CanEdit: can}
			r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
			zones, _ := r.dash()
			seen := map[string]bool{}
			for i, z := range zones {
				if !z.r.In(bounds) || min(z.r.Dx(), z.r.Dy()) < 24 || !z.tessPanel {
					t.Errorf("%v: invalid target %v", size, z.r)
				}
				for _, other := range zones[:i] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%v: overlapping targets", size)
					}
				}
				seen[z.ctl] = true
			}
			if !seen["panel-close"] || seen["edit:tick:7"] != can || seen["edit:untick:2"] != can || seen["edit:start"] != can {
				t.Errorf("%v: wrong permissions %v", size, seen)
			}
		}
	}
}

func TestTesseraListBackgroundOpensOnlyDetails(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	d := &Display{r: r}
	for _, id := range []string{"todo.demo", "vacuum.demo", "light.hall"} {
		for _, tc := range []struct {
			detail bool
			grant  uint64
		}{{true, 0}, {false, 0}, {true, 7}} {
			p := tessera.Placed{Entity: id, Taps: true, Detail: tc.detail, PressGrant: tc.grant}
			z := tessZone(image.Rect(0, 0, 800, 480), p, "revision")
			r.setDash([]dashTile{
				{r: image.Rect(0, 0, 150, 100), tess: 1, ctl: "first"},
				{r: image.Rect(500, 200, 800, 480), tess: 1, ctl: "second"}, z,
			}, 480)
			mid := d.tileAt(280, 140)
			want := tc.detail && tc.grant == 0 && id != "light.hall"
			if mid == nil || (mid.tess == 1) != want || mid.ctl != "" || d.tileAt(60, 60).ctl != "first" {
				t.Errorf("wrong blank hit for %s %#v", id, tc)
			}
		}
	}
}

func TestTesseraTaskPageTargetsStayBoundToItemAcrossSizes(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	var rows []string
	for i := 0; i < 40; i++ {
		rows = append(rows, fmt.Sprintf(`[%d,%d,"Long repeated item name, identical across many rows",-2]`, 200-i, i/25))
	}
	payload := fmt.Sprintf(`{"todo":{"v":1,"f":31,"n":25,"d":23,"i":[%s]}}`, strings.Join(rows, ","))
	l := tessOneControl("todo.notes", "25", `{}`, `{"size":"square"}`, payload)
	v := tessera.Place(l, 4, 2)
	p := v.Pages[0].Tiles[0]
	doc := p.Face.Document
	if len(doc.Rows) != 40 || doc.MoreTasks != 8 || doc.Rows[24].DoneSection || !doc.Rows[25].DoneSection {
		t.Fatalf("bad task overflow or completed section")
	}
	for _, size := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {768, 1280}, {800, 1280}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		v.Panel = &tessera.Panel{Tile: p, CanTick: true, CanEdit: true}
		seen := make(map[string]bool)
		for page := 0; page < 40; page++ {
			v.Panel.Page = page
			r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
			zones, _ := r.dash()
			next, back := false, false
			for j, z := range zones {
				if !z.tessPanel || !z.r.In(r.dst.Bounds()) || min(z.r.Dx(), z.r.Dy()) < 24 {
					t.Fatalf("%v page %d task key %s out of bounds", size, page, z.ctl)
				}
				for _, prior := range zones[:j] {
					if z.r.Overlaps(prior.r) {
						t.Fatalf("%v page %d overlaps %s and %s", size, page, z.ctl, prior.ctl)
					}
				}
				switch z.ctl {
				case "panel-next":
					next = true
				case "panel-prev":
					back = true
				case "panel-close", "edit:start":
				default:
					if seen[z.ctl] || len(seen) >= len(doc.Rows) || z.ctl != doc.Rows[len(seen)].TaskKey() {
						t.Fatalf("%v page %d wrong task handle %s", size, page, z.ctl)
					}
					seen[z.ctl] = true
				}
			}
			if back != (page > 0) {
				t.Fatal("bad task page control")
			}
			if !next {
				break
			}
		}
		if len(seen) != 40 {
			t.Errorf("%v only %d items reachable", size, len(seen))
		}
	}
}

func TestTesseraTaskDayUsesLocalDate(t *testing.T) {
	now := time.Date(2026, 12, 29, 23, 58, 0, 0, time.FixedZone("UTC+5", 5*60*60))
	for delta, want := range map[int]string{-2: "Sun, Dec 27", -1: "Yesterday", 0: "Today", 1: "Tomorrow", 4: "Saturday", 7: "Tue, Jan 5"} {
		if got := taskDay(delta, now, ""); got != want {
			t.Errorf("day %d = %s", delta, got)
		}
	}
	if got := taskDay(4, now, "de"); got != "Samstag" {
		t.Errorf("unlocalized weekday %s", got)
	}
}
