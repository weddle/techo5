//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// An expired stream is not necessarily a broken HA connection. A compact
// warning also fits beside the device's microphone and network indicator.
func (r *paint) tessFeedNotice(bar image.Rectangle, x, end int, p dashPal) image.Rectangle {
	mark := min(end-x, bar.Dy(), max(12, r.s(26)))
	if mark < 10 {
		return image.Rectangle{}
	}
	ink := tessLegible(p.active, p.bg, p)
	box := image.Rect(x, bar.Min.Y, x+mark, bar.Max.Y)
	r.tessKeyIcon("alert-circle-outline", box, mark, ink)
	face := r.tessBarFace(true, 19)
	text := tr("tessera_old_readings")
	left := box.Max.X + max(2, r.s(5))
	if w := r.width(face, text); left+w <= end {
		r.text(face, text, left, bar.Min.Y+bar.Dy()/2+tessMidline(face), ink)
		box.Max.X = left + w
	}
	return box
}

func (c *tessInfo) barReading(now time.Time) {
	t, it := c.p.Tile, c.p.Reading
	b := c.header(t.Name)
	ink := c.pal.accent
	if hue, ok := barColor(*it); ok {
		ink = tessLegible(hue, c.pal.bg, c.pal)
	}
	if it.Kind == "ago" {
		t.Value = barText(*it, now)
	}
	if it.Icon != "" {
		mark := tessBand(b, 10, 48)
		c.tessKeyIcon(it.Icon, mark, min(144, mark.Dy(), mark.Dx()), ink)
		b = tessBand(b, 50, 90)
	}
	if t.Value == "" {
		t.Value = "—"
	}
	c.tessLabel(b, t.Value, min(112, b.Dy()*2/3), true, c.pal.text, true)
}

func barClock(it tessera.BarItem) bool {
	return it.Kind == "clock" || it.Kind == "analog"
}

// Entity words, units and visibility come from the manager. Only the
// local clock, date and relative times change between its updates.
func barText(it tessera.BarItem, now time.Time) string {
	switch it.Kind {
	case "clock":
		if now.Unix() <= 0 {
			return "--:--"
		}
		return tessTime(now, it.Clock24h)
	case "date":
		if now.Unix() <= 0 {
			return "—"
		}
		return locale.ShortDate(now, screenLang())
	case "ago":
		if it.At.IsZero() || now.Unix() <= 0 {
			return "—"
		}
		return barMoment(now.Unix() - it.At.Unix())
	}
	return it.Text
}

// An event may be in the future. Use the screen's own translated
// intervals and keep whole days for longer spans under a year.
func barMoment(seconds int64) string {
	const hour = 3600
	const day = 24 * hour
	switch {
	case seconds <= -2*day:
		return fmt.Sprintf(tr("ui_cal_in_days"), -seconds/day)
	case seconds <= -day:
		return locale.Tomorrow(screenLang())
	case seconds <= -hour:
		return fmt.Sprintf(tr("ui_cal_in_h"), -seconds/hour)
	case seconds < 0:
		return fmt.Sprintf(tr("ui_cal_in_min"), max(1, -seconds/60))
	case seconds < 60:
		return tr("ui_ago_just_now")
	case seconds < hour:
		return fmt.Sprintf(tr("ui_ago_min"), seconds/60)
	case seconds < day:
		return fmt.Sprintf(tr("ui_ago_h"), seconds/hour)
	case seconds < 2*day:
		return locale.Yesterday(screenLang())
	case seconds < 365*day:
		return fmt.Sprintf(tr("ui_ago_d"), seconds/day)
	default:
		return locale.YearsAgo(screenLang(), int(seconds/(365*day)))
	}
}

// The small dial deliberately omits numerals and seconds. Round both
// hands to the same minute the digital item displays.
func (r *paint) barDial(b image.Rectangle, now time.Time, ink color.RGBA) {
	d := float64(b.Dx())
	r.roundStroke(b, d/2, max(1, d/11), ink)
	if now.Unix() <= 0 {
		return
	}
	x, y := float64(b.Min.X)+d/2, float64(b.Min.Y)+d/2
	hand := func(angle, length float64) {
		s, c := math.Sincos(angle)
		r.aaLine(x, y, x+length*s, y-length*c, max(1, d/13), ink)
	}
	minute := float64(now.Minute())
	hand((float64(now.Hour()%12)+minute/60)*math.Pi/6, d*.23)
	hand(minute*math.Pi/30, d*.345)
}

// Measure and draw the exact same pieces. Icon-only readings have no
// trailing separator. Keep labels legible independently of the state hue.
func (r *paint) barItem(it tessera.BarItem, right, base int, pal dashPal, now time.Time, drawIt bool) int {
	side := min(max(16, r.s(22)), max(1, r.tessBarHeight()-2))
	if it.Kind == "analog" {
		if drawIt {
			y := base - side/2
			r.barDial(image.Rect(right-side, y, right, y+side), now, pal.sub)
		}
		return side
	}
	text := barText(it, now)
	face := r.tessBarFace(false, 19)
	w := r.width(face, text)
	gap := 0
	if it.Icon != "" {
		if w > 0 {
			gap = r.s(6)
		}
		w += side + gap
	}
	// Center a lone glyph or digit in a full target. Reserve the width
	// while measuring so no other item can take part of the target.
	content := w
	if it.Link != nil && w > 0 {
		w = max(w, tessMinKey)
	}
	if !drawIt || w == 0 {
		return w
	}
	ink := pal.sub
	if hue, ok := barColor(it); ok {
		ink = barAccent(hue, pal, it.Icon != "" && side >= 16)
	}
	x := right - w + (w-content)/2
	if it.Icon != "" {
		r.mdiIconIn(it.Icon, image.Rect(x, 0, x+side, r.tessBarHeight()), max(1, r.unscale(side)), ink)
		x += side + gap
		ink = pal.sub
	}
	if text != "" {
		r.text(face, text, x, base+tessMidline(face), ink)
	}
	return w
}

func barColor(it tessera.BarItem) (color.RGBA, bool) {
	hex, err := strconv.ParseUint(it.Color, 16, 24)
	return color.RGBA{uint8(hex >> 16), uint8(hex >> 8), uint8(hex), 255}, err == nil && len(it.Color) == 6
}

// Thin strokes lose contrast when the header shrinks. Keep small icons
// and text-only readings as legible as the neighboring numbers.
func barAccent(hue color.RGBA, pal dashPal, largeIcon bool) color.RGBA {
	if largeIcon {
		return tessLegible(hue, pal.bg, pal)
	}
	for step := 0; step < 10; step++ {
		ink := lerp(hue, pal.text, float64(step)/10)
		if colorContrast(ink, pal.bg) >= 4.5 {
			return ink
		}
	}
	return pal.text
}
