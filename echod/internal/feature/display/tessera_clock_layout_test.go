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

// On a strip, the hour hand at three must not grow longer than the
// minute hand at twelve. A numbered face needs a gap before the 12.
func TestTesseraClockHandClearance(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	at := time.Date(2026, 12, 29, 3, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		style string
		size  image.Point
	}{
		{"analog", image.Pt(742, 108)}, {"fan", image.Pt(742, 108)},
		{"analog", image.Pt(454, 454)}, {"dial", image.Pt(454, 454)},
	} {
		b := image.Rectangle{Max: tc.size}
		r := newRenderer(image.NewRGBA(b))
		p := r.tessPalette()
		r.tessClock(b, tessera.Placed{Face: &tessera.Face{Kind: "screen.clock", Style: tc.style}}, p, p.card, at)
		x, y := b.Dx()/2, b.Dy()/2
		length := func(dx, dy int) int {
			// Begin outside the contrasting center pin.
			i := y / 8
			for i < y && r.dst.RGBAAt(x+dx*i, y+dy*i) == p.text {
				i++
			}
			return i
		}
		hour, minute := length(1, 0), length(0, -1)
		if hour < y/3 || hour*4 >= minute*3 || minute < y/2 || minute >= y*9/10 || b.Dx() == b.Dy() && minute > y*7/10 {
			t.Errorf("%s on %v: hour %d, minute %d", tc.style, tc.size, hour, minute)
		}
	}
}

func TestTesseraClockMiniDial(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, size := range []image.Point{{210, 307}, {443, 664}, {210, 230}} {
		b := image.Rectangle{Max: size}
		date := clockChanges(t, b, "dial", true, 24*time.Hour)
		if size.Y == 230 {
			if !date.Empty() {
				t.Errorf("crowded dial at %v added a date at %v", size, date)
			}
			continue
		}
		if !date.In(b) || date.Min.Y < b.Dx() || date.Dy() < 12 {
			t.Errorf("want a date below the round dial at %v, got %v", size, date)
		}
	}
}

func TestTesseraClockMiniFlip(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, size := range []image.Point{{102, 198}, {100, 197}, {99, 195}} {
		b := image.Rectangle{Max: size}
		for _, h24 := range []bool{true, false} {
			minute := clockChanges(t, b, "flip", h24, time.Minute)
			date := clockChanges(t, b, "flip", h24, 24*time.Hour)
			if !date.In(b) || date.Min.Y <= minute.Max.Y || date.Dy() < 8 || minute.Dy() < b.Dx()/3 {
				t.Errorf("want legible minutes and a separate date at %v (24h=%t), got %v and %v", size, h24, minute, date)
			}
		}
		period := clockChanges(t, b, "flip", false, -12*time.Hour)
		if !period.In(b) || period.Dy() < 8 || period.Min.Y < b.Dy()*3/4 {
			t.Errorf("missing AM/PM in the footer at %v, got %v", size, period)
		}
	}
}

func TestTesseraClockMiniWander(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, size := range []image.Point{{210, 307}, {443, 664}, {443, 185}} {
		b := image.Rectangle{Max: size}
		for _, h24 := range []bool{true, false} {
			hour := clockChanges(t, b, "wander", h24, time.Hour)
			minute := clockChanges(t, b, "wander", h24, time.Minute)
			// On a portrait card the minute changes the arc above the
			// hour and the digits below it. A strip keeps its lower rail.
			arc := minute.Min.Y < hour.Min.Y && minute.Max.Y > hour.Max.Y
			if minute.Empty() || hour.Empty() || !minute.In(b) || !hour.In(b) || arc != (size.Y > size.X) {
				t.Errorf("unexpected Wander layout at %v (24h=%t), hour %v minute %v", size, h24, hour, minute)
			}
		}
	}
}
