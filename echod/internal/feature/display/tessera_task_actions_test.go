//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraTaskOptionsOwnPanel(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("todo.notes", "1", `{}`, `{"size":"square"}`, `{"todo":{"v":1,"f":31,"n":1,"d":1,"i":[[7,0,"Call"],[2,1,"Study"]]}}`)
	v := tessera.Place(l, 4, 2)
	for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {768, 1280}, {800, 1280}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		v.Panel = &tessera.Panel{Tile: v.Pages[0].Tiles[0], CanEdit: true, CanTick: true}
		option := &tessera.TaskOption{Name: "Book an appointment with the veterinarian for Zoë", Rename: "edit:rename:7"}
		for _, stage := range []string{"sheet", "rename", "add", "sent"} {
			v.Panel.Task, v.Panel.Editor = nil, nil
			switch stage {
			case "sheet":
				v.Panel.Task = option
			case "rename":
				v.Panel.Editor = &tessera.Editor{Value: option.Name, Cursor: len(option.Name), Renaming: true}
			case "add":
				v.Panel.Editor = &tessera.Editor{}
			case "sent":
				v.Panel.Editor = &tessera.Editor{Sent: true}
			}
			r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
			zones, _ := r.dash()
			area, rename, back, save := 0, 0, 0, 0
			for i, z := range zones {
				if !z.tessPanel || z.tessRev != v.Rev || !z.r.In(r.dst.Rect) || min(z.r.Dx(), z.r.Dy()) < 24 {
					t.Fatalf("%v %s key %s bounds %v", sz, stage, z.ctl, z.r)
				}
				for _, prev := range zones[:i] {
					if z.r.Overlaps(prev.r) {
						t.Fatalf("%v %s overlapping targets", sz, stage)
					}
				}
				area += z.r.Dx() * z.r.Dy()
				switch z.ctl {
				case "edit:rename:7":
					rename++
					if z.r.Dx() < z.r.Dy()*2 {
						t.Fatal("no room for action label")
					}
				case "edit:cancel":
					back++
				case "edit:save":
					save++
				default:
					if stage == "sheet" || !strings.HasPrefix(z.ctl, "edit:") || strings.Contains(z.ctl, "remove") || strings.Contains(z.ctl, "clear") {
						t.Fatalf("unexpected %s key %s", stage, z.ctl)
					}
				}
			}
			if stage == "sheet" {
				if area != sz.X*sz.Y || rename != 1 || back != 4 || save != 0 {
					t.Fatalf("%v action sheet leaks hits", sz)
				}
			} else if rename != 0 || back != 1 || save != 1 {
				t.Fatalf("%v wrong keyboard targets", sz)
			}
		}
	}
}

func TestTesseraTaskLeftSwipeOrHold(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	const id = "todo.notes"
	l := tessOneControl(id, "1", `{}`, `{"size":"square"}`, `{"todo":{"v":1,"f":31,"n":1,"i":[[7,0,"Call"]]}}`)
	old := taskMenu
	t.Cleanup(func() { taskMenu = old; tessera.Preview(nil, 0, 0) })
	got := tessCalls(t)
	tessera.Preview(l, 4, 3)
	if !tessera.OpenPanel(0, id, l.Rev) {
		t.Fatal("missing task panel")
	}
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	for _, tc := range []string{"hold", "left", "right", "short", "other row", "sleep", "sheet", "stale", "peer", "in-tile", "add", "no grant", "overlay"} {
		t.Run(tc, func(t *testing.T) {
			z := dashTile{r: image.Rect(100, 160, 700, 224), tess: 1, tessPanel: true, tessRev: l.Rev, entity: id, tessGrant: 6, ctl: "edit:tick:7"}
			switch tc {
			case "in-tile":
				z.tessPanel = false
			case "add":
				z.ctl = "edit:start"
			case "no grant":
				z.tessGrant = 0
			}
			r.setDash([]dashTile{z}, 480)
			d := &Display{r: r, poke: make(chan struct{}, 1), on: true, dashShowing: true, dashHolds: true}
			d.pageShown = pageID{phase: "idle", dash: true, dashSheet: true}
			count := 0
			taskMenu = func(i int, entity, rev, key string, g uint64) {
				if i != 0 || entity != id || rev != l.Rev || key != "edit:tick:7" || g != 6 {
					t.Fatal("wrong captured task")
				}
				count++
			}
			d.tessHold(520, 190)
			x, y := 310, 190
			switch tc {
			case "hold":
				d.tileHeld()
				x = 520
			case "right":
				x = 660
			case "short":
				x = 478
			case "other row":
				y = 245
			case "sleep":
				d.on = false
			case "sheet":
				d.dashFan = &fanSheet{}
			case "stale":
				z.ctl = "edit:tick:9"
				r.setDash([]dashTile{z}, 480)
			case "peer":
				z.tessGrant++
				r.setDash([]dashTile{z}, 480)
			case "overlay":
				d.dashHolds = false
			}
			if tc != "hold" && tc != "sheet" {
				d.tessMove(x, y)
			}
			if tc == "sheet" {
				d.tessTaskOptions(d.dashDrag.tile, d.dashDrag.at)
			} else {
				d.tessRelease(x, y)
			}
			want := 0
			if tc == "hold" || tc == "left" {
				want = 1
			}
			if count != want || len(got()) != 0 {
				t.Fatalf("unexpected task action count %d", count)
			}
		})
	}
}
