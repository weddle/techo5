//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraManagerLocalNavigation(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	tessera.Preview(namedTessLayout(), 4, 2)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	d := &Display{poke: make(chan struct{}, 1), on: true, ceiling: 46}
	key := &dashTile{tess: 1, entity: "screen.button"}
	for _, tc := range []struct {
		value string
		want  int
	}{{"2", 1}, {"3", 2}, {"@back", 1}, {"@home", 0}} {
		d.tessManagerLocal(key, tc.value)
		if d.tessPage != tc.want {
			t.Errorf("page after %s = %d, want %d", tc.value, d.tessPage, tc.want)
		}
	}
	was := config.Get().Screen
	d.tessManagerLocal(key, "standby")
	if d.on || d.ceiling != 46 || config.Get().Screen.On != was.On || config.Get().Screen.Brightness != was.Brightness {
		t.Error("standby changed saved screen settings")
	}
}

func TestTesseraManagerButtonReadability(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	pal := r.palette(dashboard.Theme{})
	now := time.Now()
	for _, rgb := range []uint32{0, 0xffffff, 0x777777, 0xff0000, 0x2196f3} {
		for _, align := range []string{"left", "right", ""} {
			p := tessera.Placed{Name: "Turn off living room lights", Entity: "screen.button", Icon: "lightbulb", Taps: true, PressGrant: 5, Button: &tessera.ButtonStyle{Color: &rgb, Bold: true, Align: align, Size: "xl", IconSize: "l", HasIcon: true}}
			card, ink := buttonColors(p, pal.card, pal)
			want := color.RGBA{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), 255}
			if card != want || colorContrast(ink, card) < 4.5 {
				t.Errorf("unreadable button on %06x", rgb)
			}
			r.tessTile(image.Rect(40, 90, 236, 243), p, pal, dashAdjusting{}, now)
			z := tessZone(image.Rect(40, 90, 236, 243), p, "rev")
			if z.tessGrant != 5 || z.adjust != nil {
				t.Error("missing button hit identity")
			}
			p.Confirm, p.ConfirmPress = true, true
			r.tessTile(image.Rect(40, 90, 236, 243), p, pal, dashAdjusting{}, now)
			p.Passive = true
			if z := tessZone(image.Rect(40, 90, 236, 243), p, "rev"); z.tessGrant != 0 || z.tess != 0 {
				t.Error("disabled button has a dispatch target")
			}
		}
	}
}
