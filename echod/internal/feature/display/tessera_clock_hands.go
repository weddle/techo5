//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// Rays leave the center at true clock angles. For the rectangular styles
// intersect the same rounded rim for the ticks and the tips of the hands.
type clockRim struct {
	cx, cy, rx, ry, w float64
	round             bool
}

func newClockRim(b image.Rectangle, round bool) clockRim {
	w := max(1, float64(min(b.Dx(), b.Dy()))/48)
	return clockRim{
		cx: float64(b.Min.X+b.Max.X) / 2, cy: float64(b.Min.Y+b.Max.Y) / 2,
		rx: max(1, float64(b.Dx())/2-w*2), ry: max(1, float64(b.Dy())/2-w*2), w: w, round: round,
	}
}

func (a clockRim) point(turn, reach float64) (float64, float64) {
	x, y := math.Sincos(turn * 2 * math.Pi)
	radius := min(a.rx, a.ry)
	if !a.round {
		radius = 1 / math.Pow(math.Pow(x/a.rx, 8)+math.Pow(y/a.ry, 8), .125)
	}
	return a.cx + x*radius*reach, a.cy - y*radius*reach
}

// A wide tile has room for a calendar beside the round dial. Keep both
// close together even on a strip and give the day its own large type.
func (r *paint) tessDialDate(b image.Rectangle, p dashPal, now time.Time) image.Rectangle {
	w, h := b.Dx(), b.Dy()
	line := max(20, min(68, w/4))
	switch {
	case w >= h*3/2 && w-h >= 68 && h >= 76:
		gap := max(4, h/20)
		width := min(h, w-h-gap)
		b.Min.X += (w - h - gap - width) / 2
		b.Max.X = b.Min.X + h
		date := image.Rect(b.Max.X+gap, b.Min.Y, b.Max.X+gap+width, b.Max.Y)
		lang := screenLang()
		day, month := locale.Weekday(now, lang), locale.MonthYear(now, lang)
		if width < 152 {
			day, month = locale.ShortWeekday(now, lang), locale.ShortMonthYear(now, lang)
		}
		r.tessLine(tessBand(date, 1, 22), day, min(72, h/8), true, p.accent)
		r.tessDigits(tessBand(date, 23, 77), strconv.Itoa(now.Day()), h*3/4, true, p.text)
		r.tessLine(tessBand(date, 78, 99), month, min(60, h/9), false, p.sub)
	case h-w >= line:
		// Use the spare height without reducing the dial diameter.
		b.Min.Y += (h - w - line) / 2
		b.Max.Y = b.Min.Y + w
		row := image.Rect(b.Min.X, b.Max.Y, b.Max.X, b.Max.Y+line)
		r.tessLine(row, tessClockDate(now, w, true), line*2/3, false, p.sub)
	}
	return b
}

func (r *paint) tessClockHands(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, now time.Time) {
	f := t.Face
	dial := f.Style == "dial"
	if dial {
		b = r.tessDialDate(b, p, now)
	}
	rim := newClockRim(b, dial || f.Style == "onedot" || f.Style == "pride")
	leg := min(b.Dx(), b.Dy())
	seconds := float64(now.Second()) / 60
	minute := float64(now.Minute()) / 60
	if f.Seconds {
		minute += seconds / 60
	}
	hour := (float64(now.Hour()%12) + minute) / 12
	w := rim.w
	// The minute follows the rim, but a stretched hour hand could be
	// longer than the minute on a strip. Give it a circular path.
	hourRim := rim
	hourRim.round = true
	hourReach, minuteReach, secondReach := .56, .89, .93
	hourWidth, minuteWidth := w*1.54, w*1.25
	labelled := (dial || f.Style == "analog") && leg >= 144
	if labelled {
		// Stop inside the numerals even at the quarter hours.
		hourReach, minuteReach, secondReach = .43, .65, .68
	}
	if f.Style == "onedot" {
		// Keep the minute tip below the dot and both strokes visible
		// even on a single cell in a dense grid.
		minuteReach, minuteWidth, hourWidth = .84, max(1.5, w*.64), max(2.6, w*1.08)
	}
	hands := func(ink color.RGBA, thick float64) {
		x, y := rim.point(minute, minuteReach)
		r.aaLine(rim.cx, rim.cy, x, y, minuteWidth*thick, ink)
		x, y = hourRim.point(hour, hourReach)
		r.aaLine(rim.cx, rim.cy, x, y, hourWidth*thick, ink)
	}
	gold := rgb(0xffc046)
	ink, secondInk := p.text, tessLegible(p.accent, card, p)
	switch f.Style {
	case "pride":
		r.tessPride(b)
		r.roundPicture(b, min(p.rad, float64(leg)/10), card)
		hands(rgb(0x161823), 1.45)
		ink, secondInk = rgb(0xffffff), rgb(0xffffff)
	case "onedot":
		r.aaDisc(rim.cx, rim.cy-min(rim.rx, rim.ry)+w*.7, w*1.9, gold)
		secondInk = gold
	default:
		if dial {
			r.aaDisc(rim.cx, rim.cy, float64(leg)/2-1, lerp(card, p.text, .08))
		}
		fan := f.Style == "fan"
		if fan {
			r.tessSweep(b, minute, lerp(card, p.active, .29))
			r.roundPicture(b, min(p.rad, float64(leg)/10), card)
		}
		stride := 5
		if labelled {
			stride = 1
		}
		for i := 0; i < 60; i += stride {
			if labelled && i%15 == 0 {
				continue
			}
			turn := float64(i) / 60
			x, y := rim.point(turn, 1)
			width, tint := max(.75, w*.25), p.sub
			length := w * 1.3
			if i%5 == 0 {
				width, length = max(1.2, w*.72), w*3
				if !fan || i%15 == 0 {
					tint = p.text
				}
			}
			reach := 1 - length/math.Hypot(x-rim.cx, y-rim.cy)
			tx, ty := rim.point(turn, reach)
			r.aaLine(x, y, tx, ty, width, tint)
		}
		if labelled {
			size := min(58, leg/8)
			for i, number := range []string{"12", "3", "6", "9"} {
				x, y := rim.point(float64(i)/4, .8)
				box := image.Rectangle{Min: image.Pt(int(x)-size, int(y)-size*3/4), Max: image.Pt(int(x)+size, int(y)+size*3/4)}
				r.tessLine(box, number, size, false, p.text)
			}
			if !dial && leg >= 176 {
				badge := tessBand(b, 68, 79)
				side := min(badge.Dx()/4, badge.Dy()*2)
				badge.Min.X, badge.Max.X = int(rim.cx)-side, int(rim.cx)+side
				fill := lerp(card, p.sub, .11)
				r.roundFill(badge, float64(badge.Dy())/2, fill, fill)
				r.tessLine(badge, locale.DayAndNumber(now, screenLang()), min(46, badge.Dy()*4/5), false, p.sub)
			}
		}
	}
	hands(ink, 1)
	if f.Seconds {
		x, y := rim.point(seconds, secondReach)
		tx, ty := rim.point(seconds, -.12)
		r.aaLine(tx, ty, x, y, max(.9, w*.47), secondInk)
	}
	r.aaDisc(rim.cx, rim.cy, w*1.17, ink)
	r.aaDisc(rim.cx, rim.cy, w*.56, secondInk)
}

// Show the next transition only from a complete pair of local sun times.
// The ring has noon at the top so the highlighted interval reflects day.
func (r *paint) tessRimTime(b image.Rectangle, hm, suffix string, t tessera.Placed, p dashPal, card color.RGBA, now time.Time) {
	rim := newClockRim(b, false)
	solar := t.Face.Style == "sun"
	rise, set, known := tessDaylight(t.Face)
	turn := float64(now.Minute()) / 60
	active := tessLegible(p.accent, card, p)
	if solar {
		active = tessLegible(rgb(0xffbc32), card, p)
		turn = float64(now.Hour()*60+now.Minute())/1440 - .5
	}
	muted := lerp(card, p.sub, .24)
	for i := 0; i < 120; i++ {
		a, b := float64(i)/120, float64(i+1)/120
		ink := muted
		if solar && known && tessIsDay((i*12+720)%1440, rise, set) {
			ink = lerp(card, active, .62)
		} else if !solar && a < turn {
			ink = active
		}
		x, y := rim.point(a, 1)
		xx, yy := rim.point(b, 1)
		r.aaLine(x, y, xx, yy, rim.w, ink)
	}
	if !solar || known {
		x, y := rim.point(turn, 1)
		r.aaDisc(x, y, rim.w*1.65, active)
		if !solar {
			r.aaDisc(x, y, rim.w*.63, card)
		}
	}
	body := b.Inset(int(rim.w * 4))
	stamp := tessClockDate(now, b.Dx(), true)
	if suffix != "" {
		hm += " " + suffix
	}
	if solar && known {
		rtime, stime := t.Face.SunTimes(t.Clock24h)
		if tessIsDay(now.Hour()*60+now.Minute(), rise, set) {
			stamp = tr("tessera_sunset") + " " + stime
			if body.Dx() < 146 {
				stamp = "↓ " + stime
			}
		} else {
			stamp = tr("tessera_sunrise") + " " + rtime
			if body.Dx() < 146 {
				stamp = "↑ " + rtime
			}
		}
	}
	leg := min(body.Dx(), body.Dy())
	height := min(body.Dy(), max(40, leg*5/8))
	body.Min.Y += (body.Dy() - height) / 2
	body.Max.Y = body.Min.Y + height
	r.tessDigits(tessBand(body, 0, 60), hm, leg/2, true, p.text)
	r.tessLine(tessBand(body, 62, 100), stamp, min(42, max(13, leg/7)), false, p.sub)
}
