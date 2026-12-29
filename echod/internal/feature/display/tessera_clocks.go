//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// Use the frame's time, the layout's hour format and TECHO5's own language
// and fonts. No tile starts a ticker or changes the device's clock settings.
func tessTime(at time.Time, h24 bool) string {
	if h24 {
		return at.Format("15:04")
	}
	return at.Format("3:04 PM")
}

// A clipped "TWENTY-…" doesn't tell the time. Wrap the minute phrase at
// word boundaries, keeping the two parts in the order used by the locale.
// Where even the smallest face can't fit a whole word, use digits.
func (r *paint) tessSaidTime(b image.Rectangle, words locale.SaidTime, p dashPal) bool {
	lead := words.Lead()
	if lead == "" {
		lead = words.Intro
	}
	hour := words.Hour
	for _, px := range [...]int{88, 60, 46, 36, 28, 24, 20, 18, 16, 14, 12} {
		if px > b.Dy()/2 {
			continue
		}
		f := r.textFacePx(false, px)
		if f == nil || r.width(f, hour) > b.Dx() {
			continue
		}
		lines := r.wrap(f, lead, b.Dx())
		if len(lines) > 1 && strings.Contains(lead, "-") && r.width(f, words.Count) > b.Dx() {
			lines = r.wrap(f, strings.ReplaceAll(lead, "-", "- "), b.Dx())
		}
		h := f.Metrics().Ascent.Ceil() + f.Metrics().Descent.Ceil()
		if h*(len(lines)+1) > b.Dy() || len(lines) > 3 {
			continue
		}
		ok := true
		for _, line := range lines {
			ok = ok && r.width(f, line) <= b.Dx()
		}
		if !ok {
			continue
		}
		hourIndex := len(lines)
		if words.HourFirst && words.Lead() != "" {
			hourIndex = 0
			lines = append([]string{hour}, lines...)
		} else {
			lines = append(lines, hour)
		}
		y := b.Min.Y + (b.Dy()-h*len(lines))/2 + f.Metrics().Ascent.Ceil()
		for i, line := range lines {
			ink := p.sub
			if i == hourIndex {
				ink = p.text
			}
			r.text(f, line, b.Min.X, y, ink)
			y += h
		}
		return true
	}
	return false
}

func (r *paint) tessClock(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, now time.Time) []dashTile {
	f := t.Face
	if f.Kind == "screen.nightstand" {
		return r.tessNightstand(b, t, p, card, now)
	}
	hm, suffix, _ := strings.Cut(tessTime(now, t.Clock24h), " ")
	switch f.Style {
	case "analog", "dial", "onedot", "pride", "fan":
		r.tessClockHands(b, t, p, card, now)
		return nil
	case "digital":
		r.tessDots(b, hm, p, card)
		return nil
	}
	// A very dense grid can leave too little room for a date or a
	// decorative surround. Keep complete digits ahead of decoration.
	if b.Dx() < 76 || b.Dy() < 58 {
		r.tessCompactTime(b, hm, suffix, (f.Style == "stack" || f.Style == "lcd") && f.Seconds, p, now)
		return nil
	}
	switch f.Style {
	case "flip":
		r.tessFlip(b, hm, suffix, p, card, now)
	case "lcd":
		r.tessLCD(b, hm, suffix, f.Seconds, now)
	case "stack", "corner":
		r.tessCornerClock(b, hm, suffix, f, p, now)
	case "words":
		if !r.tessWordField(b, p, card, now) && !r.tessSaidTime(b, clockWords(now), p) {
			r.tessCompactTime(b, hm, suffix, false, p, now)
		}
	case "wander":
		hour, _, _ := strings.Cut(hm, ":")
		r.tessWander(b, hour, p, now)
	case "ring", "sun":
		r.tessRimTime(b, hm, suffix, t, p, card, now)
	default:
		// Older managers also send a standard time and date tile.
		date := tessClockDate(now, b.Dx(), true)
		r.tessLine(tessBand(b, 6, 70), tessTime(now, t.Clock24h), min(180, b.Dy()*2/5), true, p.text)
		r.tessLine(tessBand(b, 70, 100), date, min(42, max(14, b.Dy()/8)), false, p.sub)
	}
	return nil
}

func (r *paint) tessCompactTime(b image.Rectangle, hm, suffix string, seconds bool, p dashPal, now time.Time) {
	if seconds {
		suffix = strings.TrimSpace(now.Format("05") + " " + suffix)
	}
	clock := b
	if suffix != "" {
		clock.Max.Y -= min(26, max(12, b.Dy()/4))
	}
	if r.tessDigits(clock, hm, 120, true, p.text).Empty() {
		h, m, _ := strings.Cut(hm, ":")
		r.tessDigits(tessBand(clock, 0, 48), h, 96, true, p.text)
		r.tessDigits(tessBand(clock, 52, 100), m, 96, true, p.text)
	}
	if suffix != "" {
		tail := image.Rect(b.Min.X, clock.Max.Y, b.Max.X, b.Max.Y)
		if r.tessDigits(tail, suffix, 22, true, p.sub).Empty() && seconds {
			r.tessDigits(tail, now.Format("05"), 18, true, p.sub)
		}
	}
}

func tessClockDate(now time.Time, width int, long bool) string {
	lang := screenLang()
	switch {
	case long && width >= 244:
		return locale.LongDate(now, lang)
	case width >= 184:
		return locale.ShortDate(now, lang)
	default:
		return locale.DayAndNumber(now, lang)
	}
}

func tessDaylight(f *tessera.Face) (int, int, bool) {
	a, ea := time.Parse("15:04", f.Rise)
	b, eb := time.Parse("15:04", f.Set)
	return a.Hour()*60 + a.Minute(), b.Hour()*60 + b.Minute(), ea == nil && eb == nil && !a.Equal(b)
}

func tessIsDay(minute, rise, set int) bool {
	if rise > set {
		return minute >= rise || minute < set
	}
	return minute >= rise && minute < set
}

func (r *paint) tessSweep(b image.Rectangle, turn float64, ink color.RGBA) {
	if turn <= 0 {
		return
	}
	mid := b.Min.X + b.Dx()/2
	slope := math.Tan(turn * 2 * math.Pi)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		v := float64(y-b.Min.Y) + .5 - float64(b.Dy())/2
		x := int(math.Round(float64(mid) + max(-float64(b.Dx()), min(float64(b.Dx()), -v*slope))))
		left, right := mid, b.Max.X
		switch {
		case turn < .25:
			if v >= 0 {
				continue
			}
			right = min(right, x)
		case turn == .25:
			if v >= 0 {
				continue
			}
		case turn < .5:
			if v >= 0 {
				left = max(left, x)
			}
		case turn < .75:
			if v >= 0 {
				left = max(b.Min.X, x)
			}
		case turn == .75:
			if v >= 0 {
				left = b.Min.X
			}
		default:
			if v < 0 && x > b.Min.X {
				r.fillRect(image.Rect(b.Min.X, y, x, y+1), ink)
			}
			if v >= 0 {
				left = b.Min.X
			}
		}
		if right > left {
			r.fillRect(image.Rect(left, y, right, y+1), ink)
		}
	}
}

func (r *paint) tessPride(b image.Rectangle) {
	stripes := [...]color.RGBA{{190, 35, 50, 255}, {218, 101, 15, 255}, {228, 177, 22, 255}, {20, 129, 67, 255}, {25, 73, 161, 255}, {117, 45, 132, 255}}
	for i, c := range stripes {
		r.fillRect(image.Rect(b.Min.X, b.Min.Y+i*b.Dy()/6, b.Max.X, b.Min.Y+(i+1)*b.Dy()/6), c)
	}
}

// A sparse matrix of softly lit dots. Reading order is left to right,
// then top to bottom when the card can use two rows. A dim field of
// unused dots gives the clock a steady footprint as the digits change.
func (r *paint) tessDots(b image.Rectangle, hm string, p dashPal, card color.RGBA) {
	font := [10][7]uint8{
		{14, 17, 17, 17, 17, 17, 14},
		{4, 12, 4, 4, 4, 4, 14},
		{14, 17, 1, 2, 4, 8, 31},
		{30, 1, 1, 14, 1, 1, 30},
		{2, 6, 10, 18, 31, 2, 2},
		{31, 16, 16, 30, 1, 1, 30},
		{14, 16, 16, 30, 17, 17, 14},
		{31, 1, 2, 4, 8, 8, 8},
		{14, 17, 17, 14, 17, 17, 14},
		{14, 17, 17, 15, 1, 1, 14},
	}
	stacked := b.Dy() >= b.Dx() || b.Dx() >= 194 && b.Dy()*10 >= b.Dx()*7
	cols, rows := 25, 7
	if stacked {
		cols, rows = 11, 15
	}
	pitch := min(float64(b.Dx())/float64(cols), float64(b.Dy())/float64(rows))
	x := float64(b.Min.X) + (float64(b.Dx())-float64(cols-1)*pitch)/2
	y := float64(b.Min.Y) + (float64(b.Dy())-float64(rows-1)*pitch)/2
	dot := func(i, j int, sz float64, ink color.RGBA) {
		r.aaDisc(x+float64(i)*pitch, y+float64(j)*pitch, pitch*sz, ink)
	}
	if pitch >= 4 {
		faint := lerp(card, p.sub, .18)
		mx, my := min(8, (int(float64(b.Dx())/pitch)-cols)/2), min(12, (int(float64(b.Dy())/pitch)-rows)/2)
		for i := -mx; i < cols+mx; i++ {
			for j := -my; j < rows+my; j++ {
				dot(i, j, .15, faint)
			}
		}
	}
	for i, d := range digitsForTime(hm) {
		x, y := i*6, 0
		if i >= 2 {
			if stacked {
				x, y = x-12, 8
			} else {
				x += 2
			}
		}
		for row, mask := range font[max(0, d)] {
			for col := 0; col < 5; col++ {
				if mask&(1<<(4-col)) != 0 {
					dot(x+col, y+row, .39, p.text)
				}
			}
		}
	}
	if !stacked {
		dot(12, 2, .39, p.text)
		dot(12, 4, .39, p.text)
	}
}
