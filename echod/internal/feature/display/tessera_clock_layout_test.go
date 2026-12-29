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
