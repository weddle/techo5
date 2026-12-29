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
)

// Use a bounded set of sizes across all grids. The usual sheet faces alone
// are too large for a dense page, and a full-page clock needs much larger ones.
func (r *paint) tessLine(b image.Rectangle, text string, maxPx int, bold bool, ink color.RGBA) {
	r.tessLabel(b, text, maxPx, bold, ink, true)
}

func (r *paint) tessLabel(b image.Rectangle, text string, maxPx int, bold bool, ink color.RGBA, center bool) {
	if b.Empty() || text == "" {
		return
	}
	maxPx = max(12, maxPx)
	for _, px := range [...]int{320, 256, 200, 160, 128, 104, 88, 72, 60, 52, 46, 40, 36, 32, 28, 24, 22, 20, 18, 16, 14, 12} {
		if px > maxPx || px > b.Dy() {
			continue
		}
		face := r.textFacePx(bold, px)
		if face == nil {
			continue
		}
		m := face.Metrics()
		h := m.Ascent.Ceil() + m.Descent.Ceil()
		if h > b.Dy() {
			continue
		}
		// A long event or tile label should truncate before it becomes illegible.
		if r.width(face, text) > b.Dx() {
			if px > max(12, min(16, min(maxPx, b.Dy())*2/3)) {
				continue
			}
			text = r.fit(face, text, b.Dx())
		}
		if text != "" && r.width(face, text) <= b.Dx() {
			x := b.Min.X
			if center {
				x += (b.Dx() - r.width(face, text)) / 2
			}
			r.text(face, text, x, b.Min.Y+(b.Dy()-h)/2+m.Ascent.Ceil(), ink)
		}
		return
	}
}

func tessBand(b image.Rectangle, top, bottom int) image.Rectangle {
	return image.Rectangle{Min: image.Pt(b.Min.X, b.Min.Y+b.Dy()*top/100), Max: image.Pt(b.Max.X, b.Min.Y+b.Dy()*bottom/100)}
}

func (r *paint) tessFace(box image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, now time.Time) ([]dashTile, bool) {
	f := t.Face
	b := box.Inset(min(r.s(12), min(box.Dx(), box.Dy())/14))
	if b.Dx() < 34 || b.Dy() < 34 {
		return nil, false
	}
	if c, ok := swatches[t.Background]; ok {
		p.accent = tessLegible(c, card, p)
	}
	switch f.Kind {
	case "document":
		if tesseraDomain(t.Entity) == "todo" {
			return r.tessTaskTile(b, t, p, now), true
		}
		r.tessDocument(b, t, p, -1)
		return nil, true
	case "sky":
		r.tessSky(box, t, p, now)
	case "screen.clock", "screen.nightstand":
		return r.tessClock(b, t, p, card, now), true
	case "meter":
		r.tessMeter(b, t, p, card)
	case "agenda":
		r.tessAgenda(b, t, p, now)
	case "sun":
		// Large standard cards have room for the actual horizon state
		// as well as the two event times. Keep owner-selected subtitles.
		if (f.Style == "standard" || f.Style == "") && f.Horizon != "" &&
			t.Cols >= 2 && t.Rows >= 2 && b.Dx() >= 208 && b.Dy() >= 136 {
			r.tessEntityRow(tessBand(b, 0, 35), t, p, card)
			r.tessLine(tessBand(b, 36, 91), f.Horizon, min(72, b.Dy()/5), true, p.text)
			return nil, true
		}
		rise, set := f.SunTimes(t.Clock24h)
		if f.Style != "sunpath" || t.Cols < 2 || rise == "" || set == "" || t.State == "unknown" {
			return nil, false
		}
		r.tessSun(b, t, p, now)
	case "timer":
		// Let the control layout reserve the button row first.
		if len(t.Controls) > 0 {
			return nil, false
		}
		left, s := tessCountdown(f, now)
		// The badge, name and localized state share the usual entity
		// header. Give the digits and rail their own space below it.
		head, digits := b, b
		head.Max.Y = b.Min.Y + min(b.Dy()/2, max(36, b.Dy()/3))
		if head.Dy() < 31 && t.State != "active" && t.Value != "" {
			t.Name, t.Value = t.Value, ""
		}
		r.tessEntityRow(head, t, p, card)
		digits.Min.Y = head.Max.Y
		ink := p.accent
		if t.State == "paused" {
			ink = p.sub
		}
		if f.Duration > 0 && t.State != "idle" {
			bar := tessBand(b, 87, 94)
			digits.Max.Y = bar.Min.Y - 2
			w := int(float64(b.Dx()) * tessFrac(float64(left), 0, float64(f.Duration)))
			r.roundFill(bar, float64(bar.Dy())/2, lerp(card, ink, .25), lerp(card, ink, .25))
			if w > 0 {
				bar.Max.X = bar.Min.X + w
				r.roundFill(bar, float64(min(w, bar.Dy()))/2, ink, ink)
			}
		}
		r.tessLine(digits, s, r.s(72), true, p.text)
	case "screen.energy":
		return r.tessEnergy(b, t, p, card, now), true
	case "screen.energy_today", "screen.solar_today":
		r.tessEnergyDay(b, t, p, card)
	case "watch":
		if tesseraDomain(t.Entity) == "weather" {
			r.tessWeatherWatch(b, t, p, card)
			return nil, true
		}
		if b.Dy() >= 76 {
			r.mdiIconIn(t.Icon, tessBand(b, 0, 33), min(42, max(14, b.Dy()/6)), p.accent)
			r.tessLine(tessBand(b, 34, 75), t.Value, r.s(60), true, p.text)
		} else {
			r.tessLine(tessBand(b, 0, 58), t.Value, r.s(45), true, p.text)
		}
		r.tessLine(tessBand(b, 72, 100), t.Name, r.s(26), false, p.sub)
	default:
		return nil, false
	}
	return nil, true
}

func tessTimerCaption(t tessera.Placed, now time.Time) string {
	_, reading := tessCountdown(t.Face, now)
	if t.State == "paused" || t.State == "idle" {
		return t.Value + " · " + reading
	}
	return reading
}

func tessCountdown(f *tessera.Face, now time.Time) (int, string) {
	left := f.Remaining
	if f.End > 0 {
		left = int(max(0, min(int64(35999999), f.End-now.Unix())))
	}
	if left >= 3600 {
		return left, fmt.Sprintf("%d:%02d:%02d", left/3600, left/60%60, left%60)
	}
	return left, fmt.Sprintf("%d:%02d", left/60, left%60)
}

// Place the two numbers under their ticks. Inset the scale symmetrically
// so its midpoint stays in the middle, even for limits of different widths.
// Omit both numbers if they cannot fit without truncation.
func (r *paint) tessTapeScale(b, plain image.Rectangle, t tessera.Placed, ink color.RGBA) image.Rectangle {
	m := t.Face.Meter
	low := t.Numbers.Label(strconv.FormatFloat(m.Min, 'f', -1, 64), "")
	high := t.Numbers.Label(strconv.FormatFloat(m.Max, 'f', -1, 64), "")
	labels := tessBand(b, 84, 100)
	limit := min(labels.Dy(), max(12, r.s(17)))
	for _, px := range [...]int{40, 36, 32, 28, 24, 22, 20, 18, 16, 14, 12} {
		if px > limit {
			continue
		}
		face := r.textFacePx(false, px)
		if face == nil {
			continue
		}
		fm := face.Metrics()
		height := fm.Ascent.Ceil() + fm.Descent.Ceil()
		left, right := r.width(face, low), r.width(face, high)
		if height > labels.Dy() || max(left, right) > labels.Dx()/3 {
			continue
		}
		track := tessBand(b, 68, 83)
		margin := (max(left, right) + 1) / 2
		track.Min.X += margin
		track.Max.X -= margin
		y := labels.Min.Y + (labels.Dy()-height)/2 + fm.Ascent.Ceil()
		r.text(face, low, track.Min.X-left/2, y, ink)
		r.text(face, high, track.Max.X-right/2, y, ink)
		return track
	}
	return plain
}

func (r *paint) tessMeter(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	m := t.Face.Meter
	frac := tessFrac(m.Value, m.Min, m.Max)
	ink := func(value float64) color.RGBA {
		index := 0
		for _, limit := range m.Limits {
			if value >= limit {
				index++
			}
		}
		c := p.accent
		if len(m.Limits) > 0 {
			switch index {
			case 0:
				c = swatches["green"]
			case len(m.Limits):
				c = swatches["red"]
			default:
				c = swatches["orange"]
			}
		}
		if index < len(m.Colors) {
			c = m.Colors[index]
		}
		return tessLegible(c, card, p)
	}
	c := ink(m.Value)
	track := lerp(card, p.sub, .25)
	switch t.Face.Style {
	case "bar", "tape":
		r.tessLine(tessBand(b, 0, 27), t.Name, r.s(24), false, p.sub)
		r.tessLine(tessBand(b, 24, 67), t.Value, r.s(60), true, p.text)
		a := tessBand(b, 71, 94)
		if t.Face.Style == "bar" {
			n := max(6, min(60, a.Dx()/max(5, r.s(8))))
			for i := 0; i < n; i++ {
				f := (float64(i) + .5) / float64(n)
				col := ink(m.Min + (m.Max-m.Min)*f)
				if f > frac {
					col = lerp(card, col, .2)
				}
				cell := image.Rect(a.Min.X+a.Dx()*i/n, a.Min.Y, a.Min.X+a.Dx()*(i+1)/n-1, a.Max.Y)
				r.roundFill(cell, 1, col, col)
			}
		} else {
			if a.Dy() >= 30 {
				a = r.tessTapeScale(b, a, t, p.sub)
			}
			n := 5 * max(2, min(10, a.Dx()/45))
			for i := 0; i <= n; i++ {
				x := float64(a.Min.X + a.Dx()*i/n)
				y := a.Min.Y + a.Dy()/2
				if i%5 == 0 {
					y = a.Min.Y
				}
				r.aaLine(x, float64(y), x, float64(a.Max.Y), 1.5, p.sub)
			}
			x := float64(a.Min.X) + frac*float64(a.Dx())
			r.aaLine(x, float64(a.Min.Y), x, float64(a.Max.Y), float64(max(3, r.s(3))), c)
			r.aaDisc(x, float64(a.Min.Y), float64(min(6, max(2, a.Dy()/4))), c)
		}
	default:
		ring, words := tessBand(b, 0, 62), tessBand(b, 57, 100)
		if b.Dx() > b.Dy()*3/2 {
			ring, words = b, b
			ring.Max.X = b.Min.X + min(b.Dy(), b.Dx()*2/5)
			words.Min.X = ring.Max.X + r.s(4)
		}
		dim := min(ring.Dx(), ring.Dy())
		cx, cy := float64(ring.Min.X+ring.Dx()/2), float64(ring.Min.Y+ring.Dy()/2)
		radius, stroke := float64(dim)*.42, float64(dim)*.086
		const start, sweep = .75 * math.Pi, 1.5 * math.Pi
		r.aaRing(cx, cy, radius, stroke, start, start+sweep, track)
		if frac > 0 {
			r.aaRing(cx, cy, radius, stroke, start, start+sweep*frac, c)
		}
		r.mdiIconIn(t.Icon, ring, min(48, max(12, dim/4)), c)
		r.tessLine(tessBand(words, 0, 58), t.Value, r.s(50), true, p.text)
		r.tessLine(tessBand(words, 54, 100), t.Name, r.s(23), false, p.sub)
	}
}

func (r *paint) tessSun(b image.Rectangle, t tessera.Placed, p dashPal, now time.Time) {
	f := t.Face
	rise, er := time.Parse("15:04", f.Rise)
	set, es := time.Parse("15:04", f.Set)
	r.tessLine(tessBand(b, 0, 25), t.Name, r.s(26), true, p.text)
	if er != nil || es != nil {
		return
	}
	left, right := tessBand(b, 65, 99), tessBand(b, 65, 99)
	left.Max.X -= left.Dx() / 2
	right.Min.X += right.Dx() / 2
	r.tessLine(left, "↑ "+tessTime(rise, t.Clock24h), r.s(22), false, p.text)
	r.tessLine(right, "↓ "+tessTime(set, t.Clock24h), r.s(22), false, p.text)
	a := tessBand(b, 29, 59)
	minutes := func(t time.Time) int { return t.Hour()*60 + t.Minute() }
	lo, hi, at := minutes(rise), minutes(set), minutes(now)
	if hi <= lo || f.Style != "sunpath" {
		r.mdiIconIn("weather-sunset", a, 32, p.accent)
		return
	}
	point := func(v float64) (float64, float64) {
		return float64(a.Min.X) + float64(a.Dx())*(.08+.84*v), float64(a.Max.Y) - float64(a.Dy())*.85*math.Sin(v*math.Pi)
	}
	for i := range 36 {
		x, y := point(float64(i) / 36)
		xx, yy := point(float64(i+1) / 36)
		r.aaLine(x, y, xx, yy, float64(r.s(2)), p.sub)
	}
	if at >= lo && at <= hi {
		x, y := point(float64(at-lo) / float64(hi-lo))
		r.aaDisc(x, y, float64(min(a.Dy()/3, r.s(10))), p.accent)
	}
}

func tessWatts(w float64) string {
	if math.Abs(w) >= 1000 {
		return fmt.Sprintf("%.2f kW", w/1000)
	}
	return fmt.Sprintf("%.0f W", w)
}
