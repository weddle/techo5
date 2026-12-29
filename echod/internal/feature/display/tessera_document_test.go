//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraTextTileIcons(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, tc := range []struct {
		size  string
		box   image.Point
		value string
	}{
		{"single", image.Pt(303, 233), "on"},
		{"single", image.Pt(114, 103), "un_set"},
		{"wide", image.Pt(470, 103), ""},
		{"tall", image.Pt(160, 364), "A first line\nCheck the clock before leaving."},
		{"square", image.Pt(618, 478), "Please save a seat near the window for the last guest."},
		{"full", image.Pt(720, 412), "Hello"},
	} {
		box := image.Rectangle{Max: tc.box}
		img := image.NewRGBA(box)
		r := newRenderer(img)
		cell := r.tessPaint(r.tessScale(box))
		for _, entity := range []string{"input_text.notice", "text.title"} {
			render := func(value, attrs, icon string) []byte {
				l := tessOneControl(entity, value, attrs, `{"size":"`+tc.size+`","icon":"F02DC"}`, "")
				tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
				if tile.Icon != "home" {
					t.Fatalf("%s missing selected glyph", entity)
				}
				// A custom label never replaces the protected document.
				tile.Value = "Custom subtitle"
				tile.Icon = icon
				clear(img.Pix)
				if keys := cell.tessTile(box, tile, r.tessPalette(), dashAdjusting{}, time.Time{}); len(keys) != 0 {
					t.Fatal("document added an inline action")
				}
				return slices.Clone(img.Pix)
			}
			const plain = `{"mode":"text"}`
			home := render(tc.value, plain, "home")
			for _, other := range []string{"", "form-textbox"} {
				if bytes.Equal(home, render(tc.value, plain, other)) {
					t.Errorf("%s %v ignored home vs %q", entity, tc.box, other)
				}
			}
			if bytes.Equal(home, render("test", plain, "home")) {
				t.Errorf("%s %v omitted the value", entity, tc.box)
			}
			if bytes.Equal(render("", plain, "home"), render("unknown", plain, "home")) {
				t.Errorf("%s %v unknown and empty are indistinguishable", entity, tc.box)
			}
			if !bytes.Equal(render("secret", `{"mode":"password"}`, "home"), render("longer value", "{}", "home")) {
				t.Errorf("%s %v revealed private content or length", entity, tc.box)
			}
		}
	}
}

func TestTesseraTextTileValues(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	img := image.NewRGBA(image.Rect(0, 0, 240, 240))
	r := newRenderer(img)
	for _, entity := range []string{"input_text.notice", "text.title"} {
		detail := func(value, attrs string, page int, pager string) []byte {
			l := tessOneControl(entity, value, attrs, "{}", "")
			tile := tessera.Place(l, 2, 2).Pages[0].Tiles[0]
			if !tile.Detail || !tile.Taps {
				t.Fatalf("%s lost its document detail", entity)
			}
			clear(img.Pix)
			r.tessPanel(&tessera.Panel{Tile: tile, Page: page}, l.Rev, dashAdjusting{}, r.tessPalette())
			keys, _ := r.dash()
			if !slices.ContainsFunc(keys, func(k dashTile) bool { return k.ctl == pager }) {
				t.Fatalf("%s page %d missing %s", entity, page, pager)
			}
			return slices.Clone(img.Pix)
		}
		prefix := strings.Repeat("Studio opens at 6.\n", 10)
		const plain = `{"mode":"text"}`
		for page, key := range []string{"panel-next", "panel-prev"} {
			a := detail(prefix+"Today", plain, page, key)
			b := detail(prefix+"Sunday", plain, page, key)
			if bytes.Equal(a, b) != (page == 0) {
				t.Errorf("%s final line should appear on the second page", entity)
			}
		}
		a := detail("private", `{"mode":"password"}`, 0, "panel-close")
		if !bytes.Equal(a, detail(prefix, "{}", 0, "panel-close")) {
			t.Errorf("%s hidden value or line count affected detail", entity)
		}
	}
}

func TestTesseraTemplateReservedCells(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	img := image.NewRGBA(image.Rect(0, 0, 800, 480))
	r := newRenderer(img)
	const empty = `{"md":{"v":1,"r":[]}}`
	const note = `{"md":{"v":1,"r":[["p",[[0,"See you soon"]]]]}}`
	var first, second image.Rectangle
	for _, tc := range []struct {
		x, options    string
		blank, target bool
	}{
		{note, "{}", false, true},
		{empty, "{}", true, false},
		{empty, `{"bk":"0","bt":"e"}`, true, false},
		{empty, `{"tap":"none","background":"blue"}`, true, false},
		{"", "{}", false, true},
		{`{"md":{"v":1,"r":null}}`, "{}", false, true},
		{`{"md":{"v":1,"e":"private"}}`, "{}", false, true},
		{note, `{"tap":"none"}`, false, false},
		{note, "{}", false, true},
	} {
		l := tessOneControl("screen.text", "ok", "{}", tc.options, tc.x)
		l.Begin.Tiles++
		l.Tiles = append(l.Tiles, sheetLayout().Tiles[1])
		v := tessera.Place(l, 4, 2)
		r.tesseraLayout(v, true, 0, dashAdjusting{}, time.Time{}, image.Rectangle{})
		zones, _ := r.dash()
		if len(zones) < 2 {
			t.Fatalf("missing reserved regions: %d", len(zones))
		}
		z := zones[0]
		if first.Empty() {
			first, second = z.r, zones[len(zones)-1].r
		}
		if first != z.r || second != zones[len(zones)-1].r || first.Overlaps(second) {
			t.Fatal("empty document displaced a neighbor")
		}
		if (z.tess != 0) != tc.target || z.adjust != nil || z.ctl != "" || !tc.target && (z.entity != "" || z.tessGrant != 0) {
			t.Errorf("%s %s: unexpected body target %+v", tc.x, tc.options, z)
		}
		bg := r.tessPalette().bg
		blank := true
		for y := first.Min.Y; y < first.Max.Y; y++ {
			for x := first.Min.X; x < first.Max.X; x++ {
				blank = blank && img.RGBAAt(x, y) == bg
			}
		}
		if blank != tc.blank {
			t.Errorf("%s %s: blank = %t", tc.x, tc.options, blank)
		}
		if tc.blank {
			v.FeedStale = true
			r.tesseraLayout(v, true, 0, dashAdjusting{}, time.Time{}, image.Rectangle{})
			keys, _ := r.dash()
			found := slices.ContainsFunc(keys, func(k dashTile) bool {
				return k.r == first && k.tess == 0 && k.ctl == ""
			})
			if !found || img.RGBAAt(first.Min.X+20, first.Min.Y+20) == bg {
				t.Error("stale template needs a visible, inert status")
			}
		}
	}
}
