//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraBarMoments(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	now := time.Date(2026, 9, 16, 14, 07, 0, 0, time.UTC)
	for _, c := range []struct {
		offset time.Duration
		want   string
	}{
		{time.Second, "in 1 min"}, {50 * time.Minute, "in 50 min"}, {time.Hour, "in 1 h"}, {24 * time.Hour, "Tomorrow"}, {48 * time.Hour, "in 2 days"},
		{0, "just now"}, {-300 * time.Second, "5 min ago"}, {-7200 * time.Second, "2 h ago"}, {-24 * time.Hour, "Yesterday"}, {-48 * time.Hour, "2 d ago"},
	} {
		if got := barText(tessera.BarItem{Kind: "ago", At: now.Add(c.offset)}, now); got != c.want {
			t.Errorf("offset %v got %q want %q", c.offset, got, c.want)
		}
	}
	if barText(tessera.BarItem{Kind: "ago"}, now) != "—" || barText(tessera.BarItem{Kind: "clock"}, time.Time{}) != "--:--" {
		t.Fatal("missing time turned into a real reading")
	}
}

func TestTesseraBarDialAndIcon(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	now := time.Date(2026, 9, 16, 14, 7, 0, 0, time.UTC)
	for _, size := range []image.Point{{240, 320}, {480, 480}, {960, 480}, {1280, 800}, {1920, 1080}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		pal := r.tessPalette()
		right, base := r.w-10, r.s(tessBarH)/2
		frame := func(it tessera.BarItem, at time.Time) (int, []byte) {
			clear(r.dst.Pix)
			w := r.barItem(it, right, base, pal, at, false)
			if w != r.barItem(it, right, base, pal, at, true) {
				t.Fatal("measured width differs from painted width")
			}
			return w, pixels(r.dst, image.Rect(right-w, 0, right, r.s(tessBarH)))
		}
		dial := tessera.BarItem{Kind: "analog"}
		w, a := frame(dial, now)
		_, b := frame(dial, now.Add(40*time.Second))
		_, c := frame(dial, now.Add(15*time.Minute))
		_, h := frame(dial, now.Add(4*time.Hour))
		if w < 8 || w >= 2*base || !bytes.Equal(a, b) || bytes.Equal(a, c) || bytes.Equal(a, h) {
			t.Fatalf("%v incorrect dial at width %d", size, w)
		}
		mark := tessera.BarItem{Kind: "text", Icon: "lightbulb", Color: "050608"}
		icon, pix := frame(mark, now)
		if icon != w || bytes.Equal(pix, make([]byte, len(pix))) {
			t.Fatalf("%v icon disappeared or used a trailing gap", size)
		}
		mark.Text = "21.4 °C"
		if both, _ := frame(mark, now); both <= w {
			t.Fatal("missing adjacent text")
		}
	}
}

func TestTesseraBarContrast(t *testing.T) {
	light, dark := color.RGBA{248, 242, 236, 255}, color.RGBA{5, 6, 8, 255}
	for _, pal := range []dashPal{{text: light, bg: dark}, {text: dark, bg: light}} {
		for _, hue := range []color.RGBA{dark, light, {0, 0, 255, 255}, {255, 193, 7, 255}, {128, 128, 128, 255}} {
			for _, large := range []bool{false, true} {
				want := 4.5
				if large {
					want = 3
				}
				got := barAccent(hue, pal, large)
				if colorContrast(got, pal.bg) < want || colorContrast(hue, pal.bg) >= want && got != hue {
					t.Fatalf("bar hue %v on %v became %v for contrast %g", hue, pal.bg, got, want)
				}
			}
		}
	}
}
