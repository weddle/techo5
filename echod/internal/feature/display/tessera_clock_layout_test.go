//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Compare frames with just the date or one digit changed. The differing
// ink locates the reading without depending on an exact font or palette.
func clockChanges(t *testing.T, b image.Rectangle, style string, h24 bool, delta time.Duration) image.Rectangle {
	t.Helper()
	at := time.Date(2026, time.December, 22, 14, 35, 10, 0, time.UTC)
	paint := func(now time.Time) *image.RGBA {
		r := newRenderer(image.NewRGBA(b.Inset(-4)))
		p := r.tessPalette()
		tile := tessera.Placed{Clock24h: h24, Face: &tessera.Face{Kind: "screen.clock", Style: style}}
		r.tessClock(b, tile, p, p.card, now)
		return r.dst
	}
	return diffBounds(paint(at), paint(at.Add(delta)))
}

func TestTesseraClockDialDate(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, size := range []image.Point{{1224, 699}, {594, 209}, {742, 108}} {
		b := image.Rectangle{Max: size}
		// A week later only the number changes.
		change := clockChanges(t, b, "dial", true, 7*24*time.Hour)
		if !change.In(b) || change.Min.X < b.Dy() || change.Dy() < b.Dy()/3 {
			t.Errorf("date should be beside the dial at %v, changed %v", size, change)
		}
	}
}

func TestTesseraClockFlipDate(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, h24 := range []bool{true, false} {
		for _, size := range []image.Point{{1224, 699}, {594, 454}, {218, 208}, {594, 209}, {276, 204}} {
			b := image.Rectangle{Max: size}
			change := clockChanges(t, b, "flip", h24, 24*time.Hour)
			if size.X == 276 {
				if !change.Empty() {
					t.Errorf("crowded single tile added a date at %v", change)
				}
				continue
			}
			minute := clockChanges(t, b, "flip", h24, time.Minute)
			if change.Empty() || minute.Empty() || !change.In(b) || change.Min.Y <= minute.Max.Y && change.Min.X <= minute.Max.X {
				t.Errorf("want a date below or beside flip panels at %v (24h=%t), got %v", size, h24, change)
			}
		}
	}
}

func TestTesseraClockStackRows(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, h24 := range []bool{true, false} {
		for _, tc := range []struct {
			size    image.Point
			stacked bool
		}{
			{image.Pt(594, 454), true}, {image.Pt(218, 208), true}, {image.Pt(130, 242), true},
			{image.Pt(594, 209), false}, {image.Pt(278, 209), false},
		} {
			b := image.Rectangle{Max: tc.size}
			h := clockChanges(t, b, "stack", h24, time.Hour)
			m := clockChanges(t, b, "stack", h24, time.Minute)
			if h.Empty() || m.Empty() || !h.In(b) || !m.In(b) || tc.stacked != (h.Max.Y < m.Min.Y) {
				t.Errorf("%v 24h=%t want stacked=%t, got hour %v minute %v", tc.size, h24, tc.stacked, h, m)
			}
		}
	}
}
