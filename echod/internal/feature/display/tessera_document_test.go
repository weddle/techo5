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

func TestTesseraTemplateFlow(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	mf := markedFaces{body: r.textFacePx(false, 20), bold: r.textFacePx(true, 20)}
	cell := []tessera.TextRun{
		{Text: "North "}, {Text: "too cold", Tone: 3},
		{Text: ". Turn ", Tone: 1}, {Text: "on now", Tone: 2},
	}
	li := tessera.TextRow{Kind: "li", Cells: [][]tessera.TextRun{cell}}
	var text [5]string
	lines := r.tessRows([]tessera.TextRow{li}, mf, r.width(mf.body, "too cold.")+32, 22)
	if len(lines) < 3 || lines[0].Kind != "li" {
		t.Fatalf("expected a wrapped bullet, got %+v", lines)
	}
	for i, line := range lines {
		if i != 0 && line.Kind != "indent" {
			t.Errorf("missing hanging indent at %d", i)
		}
		for _, run := range line.Cells[0] {
			text[run.Tone] += strings.ReplaceAll(run.Text, " ", "")
		}
	}
	if text != [5]string{"North", ".Turn", "onnow", "toocold", ""} {
		t.Errorf("emphasis changed on wrapping: %q", text)
	}
	// A color change is not a space or a word boundary.
	li.Cells[0] = []tessera.TextRun{{Text: "Open "}, {Text: "Mon", Tone: 2}, {Text: "day", Tone: 4}}
	lines = r.tessRows([]tessera.TextRow{li}, mf, r.width(mf.body, "Open Mon")+22, 22)
	if len(lines) != 2 || len(lines[1].Cells[0]) != 2 || lines[1].Cells[0][1].Tone != 4 {
		t.Errorf("a style transition split a word: %+v", lines)
	}
}

func TestTesseraTemplateAnchorAndPager(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	img := image.NewRGBA(image.Rect(0, 0, 240, 240))
	r := newRenderer(img)
	p := r.tessPalette()
	for _, contrast := range []bool{false, true} {
		if contrast {
			p = tessFramePalette(p, true)
		}
		l := tessOneControl("screen.text", "ok", "{}", "{}", `{"md":{"v":1,"r":[["p",[[0,"42"]]]]}}`)
		tile := tessera.Place(l, 2, 2).Pages[0].Tiles[0]
		clear(img.Pix)
		r.tessDocument(img.Bounds(), tile, p, -1)
		first := image.Rect(0, 0, 60, 40)
		if bytes.Equal(img.Pix, make([]byte, len(img.Pix))) {
			t.Fatal("no template content")
		}
		for y := 0; y < 240; y++ {
			for x := 0; x < 240; x++ {
				if img.RGBAAt(x, y).A != 0 && !image.Pt(x, y).In(first) {
					t.Fatal("short template must start at the top left")
				}
			}
		}
	}
	body := strings.Repeat(`["li",[[0,"Supply"]]],`, 23)
	l := tessOneControl("screen.text", "ok", "{}", "{}", `{"md":{"v":1,"r":[`+body+`["p",[[0,"End"]]]]}}`)
	tile := tessera.Place(l, 2, 2).Pages[0].Tiles[0]
	for page, key := range []string{"panel-next", "panel-prev"} {
		r.tessPanel(&tessera.Panel{Tile: tile, Page: page}, l.Rev, dashAdjusting{}, p)
		controls, _ := r.dash()
		if !slices.ContainsFunc(controls, func(k dashTile) bool { return k.ctl == key }) {
			t.Errorf("missing template pager key %s", key)
		}
	}
}

func TestTesseraTemplateTable(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	img := image.NewRGBA(image.Rect(0, 0, 618, 478))
	r := newRenderer(img).tessPaint(1280)
	const x = `{"md":{"v":1,"r":[
		["th",[[[0,"Site"]],[[0,"Now"]],[[0,"Peak"]]]],
		["t",[[[0,"East array"]],[[2,"4 W"]],[[0,"685 W"]]]],
		["t",[[[0,"West array"]],[[3,"19 W"]],[[0,"1234"],[0," W"]]]]
	]}}`
	l := tessOneControl("screen.text", "ok", "{}", "{}", x)
	tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
	r.tessDocument(img.Bounds(), tile, r.tessPalette(), -1)
	px := r.s(22)
	face := r.textFacePx(false, px)
	step, _ := r.lineStep(face)
	// Check the actual right edge of both values, including a unit
	// received as a separate run. Ignore the rule below the row.
	end := img.Bounds().Max.X
	edge := end - r.width(face, "1234") - r.width(face, " W") - px/3
	for i := 0; i < 3; i++ {
		first, now, peak := end, 0, 0
		for y := i * step; y < (i+1)*step-1; y++ {
			for x := 0; x < end; x++ {
				if img.RGBAAt(x, y).A < 128 {
					continue
				}
				first = min(first, x)
				if x <= edge {
					now = max(now, x)
				}
				peak = max(peak, x)
			}
		}
		if first > 5 || now < edge-5 || peak < end-5 {
			t.Errorf("row %d: label at %d, values end at %d/%d, want 0 and %d/%d", i, first, now, peak, edge, end)
		}
	}
	// A single cell on a short, wide Panel. A clipped unit would
	// make both versions of the reading look the same.
	small := image.NewRGBA(image.Rect(0, 0, 113, 102))
	card := newRenderer(small).tessPaint(480)
	render := func(unit string) []byte {
		payload := strings.Replace(x, `[0,"1234"],[0," W"]`, `[0,"1234 `+unit+`"]`, 1)
		l := tessOneControl("screen.text", "ok", "{}", "{}", payload)
		v := tessera.Place(l, 5, 2)
		clear(small.Pix)
		card.tessTile(small.Bounds(), v.Pages[0].Tiles[0], card.tessPalette(), dashAdjusting{}, time.Time{})
		return slices.Clone(small.Pix)
	}
	if bytes.Equal(render("W"), render("V")) {
		t.Error("compact table lost the unit of the final reading")
	}
}

func TestTesseraTemplateNarrowColumns(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 240, 240)))
	columns := []int{100, 16, 100, 24}
	tessFitColumns(columns, 104, 4, 12)
	if !slices.Equal(columns, []int{23, 16, 29, 24}) {
		t.Errorf("narrow values lost space: %v", columns)
	}
	mf := markedFaces{body: r.textFacePx(false, 12), bold: r.textFacePx(true, 12)}
	cell := []tessera.TextRun{{Tone: 3, Text: "1,235"}, {Text: " kWh"}}
	w := r.width(mf.body, cell[0].Text)
	fit := r.tessFitCell(mf, cell, w)
	if len(fit) == 0 || !strings.HasSuffix(fit[len(fit)-1].Text, "…") || fit[0].Tone != 3 || r.tessCellWidth(mf, "t", fit) > w || cell[0].Text != "1,235" {
		t.Errorf("numeric prefix looked complete or lost its tone: %+v", fit)
	}
}
