//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraSectionCardsFollowTheirSlots(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	for _, c := range [][4]int{
		{800, 480, 4, 2}, {960, 480, 6, 3}, {1024, 600, 5, 3}, {1280, 800, 4, 3}, {1920, 1080, 5, 3},
		{800, 480, 6, 4}, {960, 480, 8, 4}, {1024, 600, 8, 5}, {1280, 800, 8, 5}, {1920, 1080, 8, 5},
		{768, 1280, 5, 8}, {600, 1024, 5, 8}, {240, 240, 2, 2}, {1920, 240, 8, 2}, {240, 1920, 2, 8},
	} {
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, c[0], c[1])))
		split := c[2] / 2
		v := testTessGridView(c[2], c[3], 0)
		v.Pages[0].Sections = []tessera.Section{
			{Cols: split, Rows: c[3], Title: "Lights", Icon: "lightbulb", Summary: "52%"},
			{Col: split, Cols: c[2] - split, Rows: 1, Title: "Comfort and weather", Summary: "21.4 °C · Partly cloudy", Contrast: true, InvertTiles: true},
		}
		checkTessGrid(t, r, v)
		tiles, _ := r.dash()
		var old []dashTile
		for _, k := range tiles {
			if k.ctl == "" && k.page == 0 {
				old = append(old, k)
			}
		}
		v.Pages[0].Sections = nil
		checkTessGrid(t, r, v)
		tiles, _ = r.dash()
		i := 0
		for _, k := range tiles {
			if k.ctl != "" || k.page > 0 {
				continue
			}
			if before := old[i]; before.tess != k.tess || before.tessRev != k.tessRev || (i%c[2] >= split && i >= c[2] && before.r != k.r) {
				t.Fatalf("%v: section moved or rebound loose tile %d", c, i)
			}
			i++
		}
	}
}

func TestTesseraSectionSpansAndContrast(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	g := r.tessGrid(5, 4, 48)
	pal := r.tessPalette()
	block := tessera.Section{Col: 1, Row: 1, Cols: 3, Rows: 3, Title: "Kitchen", Contrast: true}
	for _, both := range []bool{false, true} {
		block.InvertTiles = both
		frames := r.tessSections(g, []tessera.Section{block}, pal)
		if len(frames) != 1 {
			t.Fatal("section missing")
		}
		left, ink := tessSectionCell(g, frames, tessera.Placed{Col: 1, Row: 1, Cols: 2, Rows: 2}, pal)
		side, _ := tessSectionCell(g, frames, tessera.Placed{Col: 3, Row: 1, Cols: 1, Rows: 3}, pal)
		foot, _ := tessSectionCell(g, frames, tessera.Placed{Col: 1, Row: 3, Cols: 2, Rows: 1}, pal)
		if left.Union(side).Union(foot) != frames[0].body || side.Min.X-left.Max.X != g.gap || foot.Min.Y-left.Max.Y != g.gap {
			t.Fatal("lost a gap or leaked out of section")
		}
		if ink.bg == pal.bg || (ink.card != pal.card) != both || colorContrast(ink.text, ink.card) < 4.5 {
			t.Fatal("independent panel and tile contrast lost")
		}
	}
}
