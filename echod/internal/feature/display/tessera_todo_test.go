//go:build !dot && !spot

package display

import (
	"bytes"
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

func TestTesseraTodoSinglePreviewsOnlyRowsThatFit(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("todo.notes", "3", `{}`, `{"size":"single","tap":"none"}`, `{"todo":{"v":1,"f":31,"n":3,"i":[[7,0,"Read book"],[2,0,"Water plants"],[5,0,"Call"]]}}`)
	p := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
	p.Name = "Todo"
	doc := p.Face.Document
	if len(doc.Rows) != 3 || p.Cols != 1 || p.Rows != 1 {
		t.Fatal("expected a single tile with three supplied tasks")
	}
	now := time.Now()
	for _, tc := range []struct{ w, h, visible int }{
		{303, 233, 2}, {180, 120, 2}, {124, 96, 2}, {124, 64, 1}, {216, 84, 1}, {124, 63, 0}, {123, 96, 0}, {90, 54, 0},
	} {
		img := image.NewRGBA(image.Rect(0, 0, tc.w+24, tc.h+24))
		r := newRenderer(img)
		b := img.Bounds().Inset(12)
		draw := func() []byte {
			clear(img.Pix)
			if zones := r.tessTaskTile(b, p, r.tessPalette(), now); len(zones) != 0 {
				t.Fatalf("%v: compact list gained task actions", b.Size())
			}
			for y := 0; y < img.Bounds().Dy(); y++ {
				for x := 0; x < img.Bounds().Dx(); x++ {
					if !image.Pt(x, y).In(b) && img.RGBAAt(x, y).A != 0 {
						t.Fatalf("%v: compact list overflow at %d,%d", b.Size(), x, y)
					}
				}
			}
			return bytes.Clone(img.Pix)
		}
		base := draw()
		for i, row := range doc.Rows {
			item := &row.Cells[0][0].Text
			old := *item
			*item = "Café " + strings.Repeat("long label ", 6)
			if changed := !bytes.Equal(base, draw()); changed != (i < tc.visible) {
				t.Errorf("%v: unexpected visibility for row %d", b.Size(), i)
			}
			*item = old
		}
		p.Name = strings.Repeat("A long name ", 5)
		before := draw()
		doc.OpenTasks++
		if bytes.Equal(before, draw()) {
			t.Errorf("%v: total hidden by long name", b.Size())
		}
		doc.OpenTasks--
		p.Name = "Todo"
	}
}

func TestTesseraTodoSingleDoesNotRevealUnavailableRows(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("todo.notes", "1", `{}`, `{"size":"single"}`, `{"todo":{"v":1,"f":0,"n":1,"i":[[7,0,"Read book"]]}}`)
	p := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 303, 233)))
	doc := p.Face.Document
	draw := func() []byte {
		clear(r.dst.Pix)
		if zones := r.tessTaskTile(r.dst.Rect, p, r.tessPalette(), time.Now()); len(zones) != 0 {
			t.Fatal("unexpected action on a read-only list")
		}
		return bytes.Clone(r.dst.Pix)
	}
	rows, visible := doc.Rows, draw()
	doc.Rows = nil
	countOnly := draw()
	doc.OpenTasks = 0
	if bytes.Equal(visible, countOnly) || bytes.Equal(countOnly, draw()) {
		t.Fatal("expected distinct task, count-only and empty previews")
	}
	for _, waiting := range []bool{true, false} {
		doc.Waiting, doc.Failed = waiting, !waiting
		doc.Rows = rows
		before := draw()
		doc.Rows = nil
		if !bytes.Equal(before, draw()) {
			t.Fatal("waiting or failed list showed stale content")
		}
	}
}

func TestTesseraTaskTileShowsSelectedBadge(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	for _, size := range []string{"single", "wide", "square"} {
		l := tessOneControl("todo.notes", "1", `{}`, `{"size":"`+size+`","icon":"home"}`, `{"todo":{"v":1,"f":0,"n":1,"d":0,"i":[[7,0,"New plan"]]}}`)
		p := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		img := image.NewRGBA(image.Rect(0, 0, 285*p.Cols, 205*p.Rows))
		r := newRenderer(img)
		draw := func(icon string) []byte {
			clear(img.Pix)
			p.Icon = icon
			if zones := r.tessTaskTile(img.Rect, p, r.tessPalette(), time.Now()); len(zones) > 0 {
				t.Fatal("read-only shortcuts")
			}
			return bytes.Clone(img.Pix)
		}
		if bytes.Equal(draw("home"), draw("format-list-checks")) || bytes.Equal(draw("home"), draw("")) {
			t.Errorf("%s task heading ignores badge", size)
		}
	}
}
