//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraAccentGeometry(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("text.note", "Note", `{"mode":"text"}`, "{}", "")
	v := tessera.Place(l, 4, 3)
	v.Panel = &tessera.Panel{Tile: v.Pages[0].Tiles[0], CanEdit: true, Editor: &tessera.Editor{}}
	for _, sz := range []image.Point{{240, 240}, {1920, 240}, {240, 1920}, {800, 480}, {1280, 800}, {800, 1280}} {
		bounds := image.Rectangle{Max: sz}
		r := newRenderer(image.NewRGBA(bounds))
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
		zones, _ := r.dash()
		count := 0
		for _, z := range zones {
			if z.ctl != "edit:key:a" && z.ctl != "edit:key:l" && z.ctl != "edit:key:i" {
				continue
			}
			count++
			strip := newAccentStrip(z.r, sz.X, "áàâäãåæą")
			if !strip.box.In(bounds) || strip.box.Overlaps(z.r) || strip.box.Dx()/8 < 24 || strip.box.Dy() < 24 {
				t.Fatalf("%v invalid strip %v over %v", sz, strip.box, z.r)
			}
			if strip.choice(strip.at) != 0 || strip.choice(strip.box.Min) != 'á' || strip.choice(strip.box.Max.Sub(image.Pt(1, 1))) != 'ą' || strip.choice(strip.box.Max) != 0 {
				t.Fatal("wrong strip edges")
			}
			r.tesseraPage(v, true, 0, dashAdjusting{accent: &strip}, time.Now())
		}
		if count != 3 {
			t.Fatalf("%v missing keyboard keys", sz)
		}
	}
}

func TestTesseraAccentLift(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	const id = "input_text.note"
	l := tessOneControl(id, "Note", `{"mode":"text"}`, "{}", "")
	tessera.Preview(l, 4, 3)
	if !tessera.OpenPanel(0, id, l.Rev) {
		t.Fatal("text panel")
	}
	v, _ := tessera.Current()
	v.Panel.Editor = &tessera.Editor{}
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	now := time.Now()
	frame := scene{now: now, phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true}
	r.tesseraPage(v, true, 0, dashAdjusting{}, now)
	zones, _ := r.dash()
	var tile *dashTile
	for i := range zones {
		if zones[i].ctl == "edit:key:e" {
			tile = &zones[i]
		}
	}
	if tile == nil {
		t.Fatal("missing e")
	}
	for _, test := range []string{"letter", "outside", "sleep", "overlay", "overlay removed", "timeout", "sequence", "editor closed", "locale"} {
		t.Run(test, func(t *testing.T) {
			center := tile.r.Min.Add(tile.r.Max).Div(2)
			seq := uint64(7)
			d := &Display{r: r, poke: make(chan struct{}, 1), on: true, dashShowing: true, dashHolds: true, pageShown: pageOf(&frame), pressSeq: seq}
			d.press = pressState{set: true, down: true, seq: seq, since: now, page: d.pageShown, at: center}
			d.dashDrag = drawnDrag{tile: tile, at: center, held: true, down: true}
			result := ""
			d.showAccents(tile, screenLang(), "éèêëę", func(c rune) { result += string(c) })
			if d.dashDrag.accent == nil {
				t.Fatal("hold refused")
			}
			strip := d.dashDrag.accent.strip
			to := strip.box.Min.Add(image.Pt(6, 6))
			d.tessMove(to.X, to.Y)
			shown := frame
			d.pressScene(&shown, now)
			if shown.dashAdjust.accent == nil || shown.dashAdjust.accent.choice(to) != 'é' {
				t.Fatal("no accent highlight")
			}
			switch test {
			case "outside":
				to = center
			case "sleep":
				d.on = false
			case "overlay":
				d.sheet = true
			case "overlay removed":
				shown.showAlert = true
				d.pressScene(&shown, now)
				shown.showAlert = false
				d.pressScene(&shown, now)
			case "timeout":
				d.pressScene(&shown, now.Add(pressMax))
			case "sequence":
				d.pressSeq++
			case "editor closed":
				shown.tessera.Panel = nil
				d.pressScene(&shown, now)
			case "locale":
				d.dashDrag.accent.lang = "another"
			}
			d.tessRelease(to.X, to.Y)
			want := ""
			if test == "letter" {
				want = "é"
			}
			if result != want || d.dashDrag.accent != nil {
				t.Errorf("got %q want %q", result, want)
			}
		})
	}
}
