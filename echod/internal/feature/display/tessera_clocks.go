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
	lead = strings.ToUpper(lead)
	hour := strings.ToUpper(words.Hour)
	for _, px := range [...]int{88, 60, 46, 36, 28, 24, 20, 18, 16, 14, 12} {
		if px > b.Dy()/2 {
			continue
		}
		f := r.textFacePx(true, px)
		if f == nil || r.width(f, hour) > b.Dx() {
			continue
		}
		lines := r.wrap(f, lead, b.Dx())
		if len(lines) > 1 && strings.Contains(lead, "-") {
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
		if words.HourFirst && words.Lead() != "" {
			lines = append([]string{hour}, lines...)
		} else {
			lines = append(lines, hour)
		}
		y := b.Min.Y + (b.Dy()-h*len(lines))/2 + f.Metrics().Ascent.Ceil()
		for i, line := range lines {
			ink := p.sub
			if i == len(lines)-1 {
				ink = p.accent
			}
			r.text(f, line, b.Min.X+(b.Dx()-r.width(f, line))/2, y, ink)
			y += h
		}
		return true
	}
	return false
}

func (r *paint) tessLibrary(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, now time.Time) bool {
	f := t.Face
	hm, suffix, _ := strings.Cut(tessTime(now, t.Clock24h), " ")
	hour, minute, _ := strings.Cut(hm, ":")
	date := locale.ShortDate(now, screenLang())
	if suffix != "" {
		date = suffix + "  " + date
	}
	leg := min(b.Dx(), b.Dy())
	mid := float64(b.Min.X) + float64(b.Dx())/2
	cy := float64(b.Min.Y) + float64(b.Dy())/2
	w := math.Max(1, float64(leg)/48)
	// The axis through each mark meets a gently rounded rectangular rim.
	rim := func(turn float64) (float64, float64) {
		x, y := math.Sincos(2 * math.Pi * turn)
		y = -y
		a, c := float64(b.Dx())/2-w*2, float64(b.Dy())/2-w*2
		rad := 1 / math.Pow(math.Pow(x/a, 8)+math.Pow(y/c, 8), .125)
		return x * rad, y * rad
	}
	hand := func(turn, span, thick float64, c color.RGBA) {
		x, y := rim(turn)
		r.aaLine(mid, cy, mid+span*x, cy+span*y, w*thick, c)
	}
	sec := float64(now.Second()) / 60
	pos := float64(now.Minute()) / 60
	if f.Seconds {
		pos += sec / 60
	}
	gold := color.RGBA{255, 192, 70, 255}
	switch f.Style {
	case "analog", "onedot", "pride":
		ink := p.text
		switch f.Style {
		case "pride":
			r.tessPride(b)
			ink = color.RGBA{255, 255, 255, 255}
			hand(pos, .90, 1.8, walnut)
			hand((float64(now.Hour()%12)+pos)/12, .60, 2.2, walnut)
		case "onedot":
			r.aaDisc(mid, float64(b.Min.Y)+w*2, w*1.6, gold)
		default:
			for i := range 60 {
				x, y := rim(float64(i) / 60)
				k, c := w*.56, p.sub
				if i%5 == 0 {
					k, c = w*1.18, p.text
				}
				q := 1 - 2.5*k/math.Hypot(x, y)
				r.aaLine(mid+q*x, cy+q*y, mid+x, cy+y, k, c)
			}
		}
		hand(pos, .89, .95, ink)
		hand((float64(now.Hour()%12)+pos)/12, .59, 1.54, ink)
		if f.Seconds {
			hand(sec, .96, .5, p.accent)
		}
		r.aaDisc(mid, cy, w*1.2, ink)
		r.aaDisc(mid, cy, w*.55, gold)
	case "digital":
		r.tessDots(b, hm, p)
	case "lcd":
		bg, ink := color.RGBA{173, 188, 162, 255}, color.RGBA{29, 48, 40, 255}
		r.roundFill(b, w*3, bg, bg)
		header := tessBand(b, 1, 29)
		if f.Seconds {
			// A narrow tile may truncate the date. Reserve the seconds.
			sec := header
			sec.Min.X = header.Max.X - max(28, header.Dx()/4)
			header.Max.X = sec.Min.X
			r.tessLine(sec, ":"+now.Format("05"), leg/5, true, ink)
			if header.Dx() < 94 {
				date = suffix
			}
		}
		r.tessLine(header, date, leg/5, true, ink)
		a := tessBand(b, 32, 91)
		h := min(a.Dy(), a.Dx()*100/280)
		dz, gap, thick := h/2, max(2, h/10), max(2, h/10)
		x, top := a.Min.X+(a.Dx()-4*dz-5*gap)/2, a.Min.Y+(a.Dy()-h)/2
		for i, d := range digitsForTime(hm) {
			if i == 2 {
				for _, k := range []float64{.3, .7} {
					r.aaDisc(mid, float64(top)+k*float64(h), float64(thick)*.56, ink)
				}
				x += 2 * gap
			}
			r.segmentIn(x, top, dz, h, thick, d, ink, lerp(bg, ink, .11))
			x += dz + gap
		}
	case "words":
		if !r.tessSaidTime(b, clockWords(now), p) {
			r.tessLine(b, tessTime(now, t.Clock24h), leg, true, p.accent)
		}
	case "stack":
		tail := suffix
		if f.Seconds {
			tail = strings.TrimSpace(now.Format("05") + " " + suffix)
		}
		if b.Dx() > 2*b.Dy() {
			if f.Seconds {
				minute += ":" + now.Format("05")
			}
			r.tessLine(tessBand(b, 0, 76), hour+":"+minute, leg, true, p.text)
			r.tessLine(tessBand(b, 73, 100), date, leg/5, false, p.sub)
			break
		}
		if tail != "" {
			r.tessLine(tessBand(b, 76, 100), tail, leg/5, true, p.sub)
			b = tessBand(b, 0, 77)
		}
		r.tessLine(tessBand(b, 0, 51), hour, leg, true, p.text)
		r.tessLine(tessBand(b, 49, 100), minute, leg, true, p.accent)
	case "corner":
		r.tessLine(tessBand(b, 28, 58), date, leg/4, false, p.sub)
		r.tessLine(tessBand(b, 56, 100), hm, leg/2, true, p.text)
	case "wander":
		margin := min(b.Dx()/4, leg/3)
		start, span := b.Min.X+margin, b.Dx()-2*margin
		for i := range 60 {
			x := float64(start) + float64(i*span)/59
			y := float64(b.Max.Y) - w*2
			h, c := 3*w, p.sub
			if i%5 == 0 {
				h, c = 6*w, p.text
			}
			if i == now.Minute() {
				h, c = 9*w, p.accent
			}
			r.aaLine(x, y-h, x, y, max(1, min(float64(span)/115, w*.6)), c)
		}
		x := start + span*now.Minute()/59
		r.tessLine(image.Rect(x-margin, b.Min.Y, x+margin, b.Min.Y+b.Dy()*74/100), hour, leg, true, p.text)
	case "ring", "sun", "fan":
		if f.Style == "fan" {
			// Fill one wedge in horizontal runs. No full-frame image or mask.
			r.tessSweep(b, pos, lerp(card, p.accent, .26))
			mark := func(v float64, ink color.RGBA) {
				x, y := rim(v)
				r.aaLine(mid+.87*x, cy+.87*y, mid+x, cy+y, w, ink)
			}
			mark(pos, p.accent)
			if f.Seconds {
				mark(sec, p.sub)
			}
		} else {
			rise, set, known := tessDaylight(f)
			for i := range 120 {
				q := float64(i) / 120
				ink := lerp(card, p.sub, .24)
				if f.Style == "ring" && q < pos {
					ink = p.accent
				}
				if f.Style == "sun" && known && tessIsDay((i*12+720)%1440, rise, set) {
					ink = gold
				}
				x, y := rim(q)
				xx, yy := rim(q + 1.0/120)
				r.aaLine(mid+x, cy+y, mid+xx, cy+yy, w, ink)
			}
			if f.Style == "sun" && known {
				x, y := rim(float64(now.Hour()*60+now.Minute())/1440 - .5)
				r.aaDisc(mid+x, cy+y, w*1.8, gold)
			}
		}
		r.tessLine(tessBand(b.Inset(int(4*w)), 10, 67), hm, leg/2, true, p.text)
		r.tessLine(tessBand(b.Inset(int(4*w)), 64, 96), date, leg/5, false, p.sub)
	default:
		return false
	}
	return true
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

// Three by five digit patterns, highest bit first.
func (r *paint) tessDots(b image.Rectangle, hm string, p dashPal) {
	dots := [10]int{0o75557, 0o26227, 0o71747, 0o71717, 0o55711, 0o74717, 0o74757, 0o71111, 0o75757, 0o75717}
	step := min(float64(b.Dx())/17, float64(b.Dy())/5)
	x, y := float64(b.Min.X)+(float64(b.Dx())-17*step)/2, float64(b.Min.Y)+(float64(b.Dy())-5*step)/2
	dot := func(i, j int, c color.RGBA) { r.aaDisc(x+(float64(i)+.5)*step, y+(float64(j)+.5)*step, .40*step, c) }
	for i, d := range digitsForTime(hm) {
		if d < 0 {
			continue
		}
		left := i * 4
		if i >= 2 {
			left += 2
		}
		for k := range 15 {
			if dots[d]&(1<<(14-k)) != 0 {
				dot(left+k%3, k/3, p.text)
			}
		}
	}
	dot(8, 1, p.accent)
	dot(8, 3, p.accent)
}
