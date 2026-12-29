//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraClimateModeLabels(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { _ = config.Set().Screen().Language("") })
	t0 := tessera.Placed{Entity: "climate.living", Modes: []string{"heat_cool", "heat", "cool", "off"}, Selected: "heat_cool"}
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 620, 96)))
	// The actual row on an 800x480 square thermostat with four modes.
	b := image.Rect(0, 0, 344, 77)
	gap := tessKeyGap(b, len(t0.Modes))
	w := (b.Dx() - 3*gap) / 4
	for _, lang := range []string{"", "de", "es", "fr", "it", "pt", "ru"} {
		if err := config.Set().Screen().Language(lang); err != nil {
			t.Fatal(err)
		}
		labels := make([]string, len(t0.Modes))
		for i, k := range t0.Modes {
			labels[i] = climateWord(k)
		}
		widths, px := r.tessClimateWidths(labels, w, gap, 28)
		if len(widths) != 4 || px < 12 || lang == "" && px < 18 {
			t.Fatalf("%q: expected readable labels, got %v at %dpx", lang, widths, px)
		}
		keys := r.tessControl("mode", b, t0, r.tessPalette(), swatches["gray"], dashAdjusting{}, 1)
		if len(keys) != 4 {
			t.Fatal(len(keys))
		}
		for i, z := range keys {
			if z.ctl != "mode:"+t0.Modes[i] || !z.r.In(b) || z.r.Dx() < 54 || z.r.Dx() != widths[i] || i > 0 && z.r.Min.X != keys[i-1].r.Max.X+gap {
				t.Fatalf("%q: wrong mode hit %d %q %v", lang, i, z.ctl, z.r)
			}
			if need := r.width(r.textFacePx(false, px), labels[i]); need > z.r.Dx()-2*min(6, gap) {
				t.Fatalf("%q: clipped %q at %dpx", lang, labels[i], px)
			}
		}
		if keys[0].sameTessZone(&keys[1]) {
			t.Fatal("changed mode accepted on release")
		}
		if lang == "" {
			short := keys[3].r
			if r.dst.RGBAAt(short.Min.X+short.Dx()/2, short.Min.Y).A < 240 {
				t.Error("rounded mode key lost its top edge")
			}
			for _, width := range []int{54, 108, 134} {
				if sizes, px := r.tessClimateWidths(labels, width, 9, 28); sizes != nil || px != 28 {
					t.Errorf("unexpected adjustment for %dpx keys: %v at %dpx", width, sizes, px)
				}
			}
		}
	}
}
