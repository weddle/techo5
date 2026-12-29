//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraLabelClockOnlyTicksOnVisiblePage(t *testing.T) {
	var c tessLabelClock
	at := time.Now()
	frame := func(delta int, rev string, page int, covered bool) int {
		v := tessera.View{Rev: rev, Pages: []tessera.PageView{{Tiles: []tessera.Placed{{}}}, {Tiles: []tessera.Placed{{}}}}}
		s := scene{showDash: true, dashMode: config.DashboardTessera, tessOn: true, tessera: v, tessPage: page, now: at.Add(time.Duration(delta) * time.Second)}
		c.advance(&s, covered)
		if v.Pages[1-page].Tiles[0].Labels.Step != 0 {
			t.Fatal("hidden page advanced")
		}
		return v.Pages[page].Tiles[0].Labels.Step
	}
	for i := 0; i <= 10; i++ {
		if frame(i, "a", 0, false) != i/5 {
			t.Fatal("initial dwell or cadence")
		}
	}
	for _, tc := range []struct {
		second, page int
		rev          string
		covered      bool
		want         int
	}{
		{11, 1, "a", false, 0}, {14, 1, "a", false, 0}, {16, 1, "a", false, 1},
		{17, 1, "b", false, 0}, {20, 1, "b", false, 0}, {22, 1, "b", false, 1},
		{23, 1, "b", true, 0}, {24, 1, "b", false, 0}, {27, 1, "b", false, 0}, {29, 1, "b", false, 1},
		{100, 1, "b", false, 0}, {99, 1, "b", false, 0},
	} {
		if got := frame(tc.second, tc.rev, tc.page, tc.covered); got != tc.want {
			t.Errorf("at %d got %d, want %d", tc.second, got, tc.want)
		}
	}
	c.advance(&scene{showDash: true, dashMode: config.DashboardDrawn}, false)
	if c != (tessLabelClock{}) {
		t.Fatal("kept Tessera clock on a native page")
	}
}

func TestTesseraLabelsKeepWordsAndClusters(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	f := r.textFacePx(true, 18)
	room := r.width(f, "Garden")
	for _, step := range []int{0, 1, 20} {
		if got := r.tessLabelLines(f, "Garden door", room, 2, true, step); !slices.Equal(got, []string{"Garden", "door"}) {
			t.Fatalf("two lines fit: %q", got)
		}
	}
	text := "Garden door kitchen window lights"
	first := r.tessLabelLines(f, text, 100, 1, false, 0)
	if !slices.Equal(first, r.tessLabelLines(f, text, 100, 1, false, 1)) || !strings.HasSuffix(first[0], "…") {
		t.Fatal("disabled line moved")
	}
	var got string
	for i := 0; i < 16; i++ {
		page := r.tessLabelLines(f, text, 100, 1, true, i)
		if len(page) != 1 || r.width(f, page[0]) > 100 {
			t.Fatal("page overflow")
		}
		got += strings.Trim(page[0], "…")
		if !strings.HasSuffix(page[0], "…") {
			break
		}
	}
	if strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(text, " ", "") {
		t.Fatalf("lost letters %q", got)
	}
	for _, step := range []int{0, 1, 2} {
		a := r.tessLabelLines(f, "1234567890.75 W", 64, 2, true, step)
		if len(a) != 1 || !strings.HasPrefix(a[0], "12") || !strings.HasSuffix(a[0], "…") {
			t.Fatal("quantity split across pages")
		}
		b := r.tessLabelLines(f, "Garden door kitchen window lights", 100, 2, true, step)
		if len(b) != 2 {
			t.Fatal("short final page shifted the neighbouring label")
		}
	}
	for _, cluster := range []string{"é", "👩‍💻", "🇳🇿", "ば"} {
		line := cluster + "X"
		n := r.labelCut(f, line, r.width(f, cluster))
		if n != len(cluster) {
			t.Fatalf("cluster %q cut at %d", cluster, n)
		}
	}
	for _, name := range []string{"Entrée éclairée près de l’escalier", "お風呂の給湯器の設定", "Schlafzimmerbeleuchtung", "سقف غرفة المعيشة", strings.Repeat("🔆", 140)} {
		for _, width := range []int{3, 24, 64, 97, 140} {
			for _, paging := range []bool{false, true} {
				for _, part := range r.tessLabelLines(f, name, width, 2, paging, 1) {
					if !utf8.ValidString(part) || r.width(f, part) > width {
						t.Fatalf("invalid or oversized label %q in %d", part, width)
					}
				}
			}
		}
	}
}

func TestTesseraLabelRendering(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, size := range []image.Point{{104, 81}, {112, 238}, {185, 168}, {244, 41}, {510, 80}, {148, 290}, {736, 400}} {
		img := image.NewRGBA(image.Rect(0, 0, size.X+32, size.Y+32))
		r := newRenderer(img)
		box := img.Bounds().Inset(16)
		cell := r.tessPaint(r.tessScale(box))
		pal := r.tessPalette()
		for _, icon := range []string{"", "lamp"} {
			tile := tessera.Placed{Entity: "switch.entry", Name: "Lumière de la porte de la terrasse", Value: "Vérifier le circuit extérieur", Icon: icon}
			if size.X == 185 {
				tile.Name, tile.Value = "Sonnenschutzautomatik", "Nicht verfügbar"
			}
			render := func() []byte {
				clear(img.Pix)
				cell.tessEntityRow(box, tile, pal, pal.card)
				for y := 0; y < img.Bounds().Dy(); y++ {
					for x := 0; x < img.Bounds().Dx(); x++ {
						if !image.Pt(x, y).In(box) && img.RGBAAt(x, y).A != 0 {
							t.Fatalf("label outside %v at %d,%d", size, x, y)
						}
					}
				}
				return slices.Clone(img.Pix)
			}
			fixed := render()
			tile.Labels.Step = 2
			if !bytes.Equal(fixed, render()) {
				t.Fatal("disabled labels moved")
			}
			tile.Labels = tessera.LabelPaging{Name: true, Value: true}
			first := render()
			tile.Labels.Step = 1
			if size.X == 104 && bytes.Equal(first, render()) {
				t.Fatal("clipped labels did not advance")
			}
			tile.Gone = true
			tile.Value = "Unavailable"
			hidden := render()
			tile.Labels.Step = 2
			if !bytes.Equal(hidden, render()) {
				t.Fatal("unavailable state moved")
			}
		}
	}
}

func TestTesseraLabelsKeepNearlyFittingWordsWhole(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	// A single tile on a 1440×720 Panel leaves 117 pixels beside its
	// badge. The last letter of the status used to fall onto its own line.
	for _, name := range []string{"Cover", "Usage today", "Solar today"} {
		bounds := inkBounds(117, 175, func(r *renderer) {
			tile := tessera.Placed{Name: name, Value: "Unavailable", Gone: true}
			r.tessEntityWords(r.dst.Bounds(), tile, 26, false, color.RGBA{}, rgb(0xffffff))
		})
		if bounds.Dy() > 22 || bounds.Dy() < 13 || bounds.Dx() < 95 {
			t.Errorf("%q status should fill one readable line, got %v", name, bounds)
		}
	}
}

func TestTesseraLabelsWrapHyphenatedNames(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	f := r.textFacePx(true, 18)
	const name = "South-facing upper greenhouse"
	full := r.width(f, "South-facing")
	narrow := r.width(f, "South-faci")
	for _, tc := range []struct {
		label  string
		text   string
		room   int
		scroll bool
		want   []string
	}{
		{"whole first row", name, full, true, []string{"South-facing", "upper…"}},
		{"whole static", name, full, false, []string{"South-facing", "upper…"}},
		{"narrow paging", name, narrow, true, []string{"South-", "facing…"}},
		{"narrow static", name, narrow, false, []string{"South-", "facing…"}},
		{"no overflow", "South-facing", narrow, false, []string{"South-", "facing"}},
		{"unicode hyphen", "South\u2010facing", narrow, false, []string{"South\u2010", "facing"}},
		{"accent", "Cafe\u0301-terrasse", r.width(f, "Cafe\u0301-terrass"), false, []string{"Cafe\u0301-", "terrasse"}},
	} {
		got := r.tessLabelLines(f, tc.text, tc.room, 2, tc.scroll, 0)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.label, got, tc.want)
		}
	}

	// The extra room on the first row must not cost the rest of the
	// label, overrun a continuation row or change disabled paging.
	room := full + r.width(f, "…") - 1
	for step, want := range [][]string{{"South-facing", "upper…"}, {"…upper", "greenhouse"}, {"South-facing", "upper…"}} {
		got := r.tessLabelLines(f, name, room, 2, true, step)
		if !slices.Equal(got, want) {
			t.Errorf("page %d: got %q, want %q", step, got, want)
		}
		for _, line := range got {
			if r.width(f, line) > room {
				t.Errorf("continuation %q exceeds %d", line, room)
			}
		}
		if fixed := r.tessLabelLines(f, name, narrow, 2, false, step); !slices.Equal(fixed, []string{"South-", "facing…"}) {
			t.Errorf("disabled label moved: %q", fixed)
		}
		for _, number := range []string{"-1234567890.75", "−1234567890.75", "12-34567890"} {
			line := r.tessLabelLines(f, number, narrow, 2, true, step)
			if len(line) != 1 || !strings.HasSuffix(line[0], "…") || !strings.HasPrefix(number, strings.TrimSuffix(line[0], "…")) {
				t.Errorf("quantity split on page %d: %q", step, line)
			}
		}
	}
}

func TestTesseraLabelsKeepSpacedPercentTogether(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	// A 116px tile leaves 64px for text. Both numbers fit at the
	// end of the status line unless the percent sign stays with them.
	img := image.NewRGBA(image.Rect(0, 0, 68, 56))
	r := newRenderer(img)
	draw := func(value string) []byte {
		clear(img.Pix)
		tile := tessera.Placed{Name: "Cover", Value: value, AutoCaption: true}
		r.tessEntityWords(img.Bounds(), tile, 16, false, color.RGBA{}, rgb(0xffffff))
		return slices.Clone(img.Pix)
	}
	first, second := draw("Open · 62 %"), draw("Open · 72 %")
	lastLine := 39 * img.Stride
	if !bytes.Equal(first[:lastLine], second[:lastLine]) || bytes.Equal(first[lastLine:], second[lastLine:]) {
		t.Error("percentage must move together to the second line")
	}
}
