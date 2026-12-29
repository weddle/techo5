//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

func (r *paint) tessFlip(b image.Rectangle, hm, suffix string, p dashPal, card color.RGBA, now time.Time) {
	b = b.Inset(1)
	vertical := b.Dy() > b.Dx()*13/10
	leg := min(b.Dx(), b.Dy())
	gap := max(2, min(16, leg/28))
	// Keep both panels the same size. A short strip has spare width for
	// the calendar, while a larger square has space below the panels.
	date, footer, extra := "", 0, 0
	dateHeight := min(92, max(20, leg/5))
	// Round up so both stacked 4:3 panels can still use the full width.
	pairHeight := (3*b.Dx()+1)/2 + gap
	side := b.Dx() > b.Dy()*12/5 && b.Dx() >= 300 && leg >= 76
	switch {
	case side:
		extra = min(b.Dx()/3, leg*4/3)
	case vertical && leg >= 80 && b.Dy() >= pairHeight+dateHeight,
		!vertical && leg >= 146 && (b.Dx() >= 300 || b.Dy() >= b.Dx()*5/6):
		date = tessClockDate(now, b.Dx(), true)
	}
	if !side && suffix != "" {
		if vertical || b.Dx() < 154 {
			date = strings.TrimSpace(suffix + "  " + date)
		} else {
			extra = min(70, max(28, leg/5))
		}
	}
	if date != "" {
		footer = dateHeight
	}
	width := min((b.Dx()-extra-gap)/2, (b.Dy()-footer)*4/3)
	if vertical {
		width = min(b.Dx(), (b.Dy()-footer-gap)*2/3)
	}
	if b.Dx() > 230 && b.Dy() > 160 {
		width = width * 9 / 10
	}
	width = min(width, 540)
	height := width * 3 / 4
	dx, dy := width+gap, 0
	if vertical {
		dx, dy = 0, height+gap
	}
	x := b.Min.X + (b.Dx()-width-dx-extra)/2
	y := b.Min.Y + (b.Dy()-height-dy-footer)/2
	for i, num := range strings.Split(hm, ":") {
		box := image.Rect(x, y, x+width, y+height).Add(image.Pt(i*dx, i*dy))
		fill := lerp(card, p.sub, .14)
		r.roundFill(box, float64(height)/9, fill, fill)
		r.tessDigits(box.Inset(max(1, height/10)), num, height, true, p.text)
		mid := box.Min.Y + height/2
		r.fillRect(image.Rect(box.Min.X, mid, box.Max.X, mid+max(1, height/60)), card)
	}
	if extra > 0 {
		right := x + width + dx
		note := image.Rect(right+gap, y, right+extra, y+height)
		if side {
			lang := screenLang()
			day := locale.Weekday(now, lang)
			if note.Dx() < 112 {
				day = locale.ShortWeekday(now, lang)
			}
			if suffix != "" {
				r.tessLine(tessBand(note, 0, 30), suffix, min(64, leg/7), true, p.text)
				note = tessBand(note, 30, 100)
			}
			line := min(72, note.Dy()/4)
			r.tessLine(tessBand(note, 10, 50), day, line, true, p.text)
			r.tessLine(tessBand(note, 50, 90), locale.ShortMonthDay(now, lang), line, false, p.sub)
		} else {
			r.tessLine(tessBand(note, 50, 100), suffix, extra/2, false, p.sub)
		}
	}
	if footer > 0 {
		y += height + dy
		r.tessLine(image.Rect(b.Min.X, y, b.Max.X, y+footer), date, footer*2/3, false, p.sub)
	}
}

func (r *paint) tessCornerClock(b image.Rectangle, hm, suffix string, f *tessera.Face, p dashPal, now time.Time) {
	leg := min(b.Dx(), b.Dy())
	lang := screenLang()
	accent := p.accent
	corner := f.Style == "corner"
	seconds := !corner && f.Seconds
	// Choose the arrangement from the whole tile. The date heading
	// otherwise makes even a square look like a wide strip.
	stack := !corner && (b.Dy() >= b.Dx()*5/6 || leg >= 240 && b.Dy() >= b.Dx()*5/7)
	line := min(72, max(18, leg/7))
	title := tessClockDate(now, b.Dx(), true)
	top := b
	top.Max.Y = top.Min.Y + line
	if corner && b.Dy() >= line*3 {
		title = locale.Weekday(now, lang)
		date := locale.MonthDay(now, lang)
		if b.Dx() < 140 {
			date = locale.ShortMonthDay(now, lang)
		}
		r.tessLabel(image.Rect(b.Min.X, b.Min.Y+line, b.Max.X, b.Min.Y+2*line), date, line*2/3, false, p.sub, false)
		b.Min.Y += line
	}
	r.tessLabel(top, title, line*3/4, true, accent, false)
	b.Min.Y += line + min(8, leg/24)
	stack = stack || seconds && (b.Dx() < b.Dy()*2 && len(hm) == 5 || b.Dx() < 140)
	if corner {
		b.Min.Y = max(b.Min.Y, b.Max.Y-b.Dx()/3)
	}
	tail := ""
	if seconds {
		tail = now.Format("05")
	}
	if suffix != "" {
		tail = strings.TrimSpace(tail + " " + suffix)
	}
	// Keep seconds and AM/PM separate from the larger digit pair.
	main := b
	if stack {
		h, m, _ := strings.Cut(hm, ":")
		height := min(b.Dy(), b.Dx()*3/2)
		b.Min.Y += (b.Dy() - height) / 2
		b.Max.Y = b.Min.Y + height
		main = tessBand(b, 53, 100)
		header := tessBand(b, 0, 47)
		if tail != "" {
			main.Max.X -= min(main.Dx()/2, max(30, main.Dx()/3))
			header.Max.X = main.Max.X
		}
		r.tessDigits(header, h, min(600, header.Dx()), false, p.text)
		hm = m
	} else if tail != "" {
		main.Max.X -= min(main.Dx()*2/5, max(30, main.Dx()/4))
	}
	clock := r.tessDigits(main, hm, min(600, main.Dy()*3/2), false, p.text)
	if tail != "" {
		note := image.Rect(clock.Max.X+max(2, leg/28), clock.Min.Y, min(b.Max.X, clock.Max.X+max(34, leg/2)), clock.Max.Y)
		if clock.Empty() {
			note = b
		}
		if seconds && suffix != "" {
			if note.Dy() < 34 {
				note.Min.Y = max(b.Min.Y, note.Max.Y-34)
			}
			r.tessDigits(tessBand(note, 0, 55), now.Format("05"), leg/3, true, accent)
			r.tessDigits(tessBand(note, 56, 100), suffix, max(12, leg/6), true, p.sub)
		} else {
			size := min(96, max(12, leg/4))
			note.Min.Y = max(note.Min.Y, note.Max.Y-size)
			r.tessDigits(note, tail, size, true, accent)
		}
	}
}

func (r *paint) tessLCD(b image.Rectangle, hm, suffix string, seconds bool, now time.Time) {
	b = b.Inset(1)
	bg, ink := rgb(0xb7c2a6), rgb(0x1a2620)
	leg := min(b.Dx(), b.Dy())
	r.roundFill(b, float64(leg)/12, bg, bg)
	b = b.Inset(max(2, leg/16))
	head := min(56, max(16, leg/6))
	if b.Dy() > 2*head {
		header := image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+head)
		text := locale.ShortWeekday(now, screenLang())
		tail := locale.ShortMonthDay(now, screenLang())
		if suffix != "" {
			if b.Dx() >= 140 {
				text += " " + suffix
			} else {
				text = suffix
			}
		}
		left, right := header, header
		left.Max.X = header.Min.X + header.Dx()/2
		right.Min.X = left.Max.X
		r.tessLabel(left, text, head*2/3, true, ink, false)
		r.tessLine(right, tail, head*2/3, true, ink)
		b.Min.Y += head
	}
	scale := 26
	if seconds {
		scale += 7
	}
	h := min(b.Dy()*8/10, b.Dx()*10/scale)
	if h < 18 || seconds && h < 28 {
		if seconds {
			hm += ":" + now.Format("05")
		}
		r.tessDigits(b, hm, leg, true, ink)
		return
	}
	ghost := lerp(bg, ink, .095)
	gap, w, thick := h/10, h/2, max(2, h/10)
	total := 4*w + 5*gap
	if seconds {
		total += 2*gap + h/2
	}
	x, y := b.Min.X+(b.Dx()-total)/2, b.Min.Y+(b.Dy()-h)/2
	for i, d := range digitsForTime(hm) {
		if i == 2 {
			for _, a := range []float64{.3, .7} {
				r.aaDisc(float64(x)+float64(gap)/2, float64(y)+a*float64(h), float64(thick)*.55, ink)
			}
			x += 2 * gap
		}
		r.segmentIn(x, y, w, h, thick, d, ink, ghost)
		x += w + gap
	}
	if seconds {
		for _, d := range []int{now.Second() / 10, now.Second() % 10} {
			r.segmentIn(x, y+h/2, h/4, h/2, max(2, thick/2), d, ink, ghost)
			x += h/4 + gap
		}
	}
}

// Wander follows the minute hand along a numbered rail. Keep the hour
// in bounds when the time is close to either end of the hour.
func (r *paint) tessWander(b image.Rectangle, hour string, p dashPal, now time.Time) {
	q := float64(now.Minute()) / 60
	leg := min(b.Dx(), b.Dy())
	width := max(1, float64(leg)/65)
	// Use a centered arc when the square face fits with a label
	// band to spare on each side, or the rail is too narrow.
	band := min(56, max(18, leg/7))
	if b.Dy() >= b.Dx()+2*band || b.Dx() < 100 {
		side := min(b.Dy(), b.Dx())
		body := b
		body.Min.Y += (b.Dy() - side) / 2
		body.Max.Y = body.Min.Y + side
		rim := newClockRim(body, true)
		for i := 0; i <= 60; i++ {
			k := .85
			if i%5 == 0 {
				k = .74
			}
			tint := p.sub
			if i <= now.Minute() {
				tint = p.accent
			}
			a := (float64(i)/60 - .5) / 3
			x, y := rim.point(a, k)
			xx, yy := rim.point(a, 1)
			r.aaLine(x, y, xx, yy, width*.7, tint)
		}
		r.tessDigits(tessBand(body, 25, 62), hour, leg/2, true, p.text)
		r.tessDigits(tessBand(body, 69, 100), now.Format(":04"), leg/3, true, p.sub)
		return
	}
	pad := max(9, min(46, leg/16))
	start, end := b.Min.X+pad, b.Max.X-pad
	baseline := float64(b.Max.Y - band)
	tx := func(pos float64) float64 { return float64(start) + pos*float64(end-start) }
	marker := tx(q)
	r.aaLine(float64(start), baseline, marker, baseline, width, p.accent)
	r.aaLine(marker, baseline, float64(end), baseline, width, p.sub)
	for i := 0; i <= 60; i += 5 {
		x := tx(float64(i) / 60)
		h := width * 2
		if i%15 == 0 {
			h = width * 4
			label := image.Rect(int(x)-pad, int(baseline), int(x)+pad, b.Max.Y)
			r.tessLine(label, strconv.Itoa(i), min(34, band*2/3), false, p.sub)
		}
		r.aaLine(x, baseline-h, x, baseline, width*.7, p.sub)
	}
	for i := 0; i < 5; i++ {
		y := baseline - width*float64(i+1)
		dx := width * float64(i) / 2
		r.aaLine(marker-dx, y, marker+dx, y, width*1.25, p.accent)
	}
	d := min(b.Dx()/2, max(18, leg/2))
	left := min(b.Max.X-d, max(b.Min.X, int(math.Round(marker))-d/2))
	at := int(baseline - width*7)
	box := image.Rect(left, max(b.Min.Y, at-d*3/5), left+d, at)
	r.tessDigits(box, hour, leg/2, true, p.text)
}
