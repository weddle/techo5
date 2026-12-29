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
)

// Plan the current reading and the forecast together. Reserve real pixels
// for the smallest labels before sizing the heading. The Show's forecast
// card has a fixed-height days row, but a Tessera span can be much shorter.
type tessForecastPlan struct {
	now, data  image.Rectangle
	side, down bool
	count      int
}

func planTessForecast(box image.Rectangle, t tessera.Placed) tessForecastPlan {
	short := min(box.Dx(), box.Dy())
	b := box.Inset(min(28, short/20))
	gap := max(4, min(20, short/21))
	p := tessForecastPlan{now: b}
	if b.Dx() < 68 || b.Dy() < 48 || len(t.Days) == 0 {
		return p
	}
	col := 35
	if t.Hourly {
		col = 43
		if !t.Clock24h {
			col = 65
		}
	}
	if b.Dx() >= 2*b.Dy() && b.Dx() >= 168 {
		p.side = true
		p.now.Max.X = b.Min.X + max(74, b.Dx()*35/100)
		p.data = b
		p.data.Min.X = p.now.Max.X + gap
	} else {
		head := min(180, max(34, b.Dy()/3), b.Dy()-gap-65)
		if head < 32 {
			return p
		}
		p.now.Max.Y = p.now.Min.Y + head
		p.data = b
		p.data.Min.Y = p.now.Max.Y + gap
	}
	if p.data.Dy() >= p.data.Dx() && p.data.Dx() >= 88 && p.data.Dy() >= 96 {
		p.down = true
		p.count = min(len(t.Days), p.data.Dy()/44)
	} else if p.data.Dy() >= 65 || t.Hourly && p.data.Dy() >= 49 {
		p.count = min(len(t.Days), p.data.Dx()/col)
	}
	if p.count == 0 {
		return tessForecastPlan{now: b}
	}
	return p
}

func (r *paint) tessForecast(box image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA) {
	p := planTessForecast(box, t)
	pal.sub = tessLegible(pal.sub, card, pal)
	r.tessWeatherNow(p.now, t, pal, card)
	if p.count == 0 {
		return
	}
	line := lerp(card, pal.sub, .28)
	if p.side {
		x := (p.now.Max.X + p.data.Min.X) / 2
		r.fillRect(image.Rect(x, p.data.Min.Y, x+1, p.data.Max.Y), line)
	} else {
		y := (p.now.Max.Y + p.data.Min.Y) / 2
		r.fillRect(image.Rect(p.data.Min.X, y, p.data.Max.X, y+1), line)
	}
	t.Days = t.Days[:p.count]
	if p.down {
		r.tessForecastRows(p.data, t, pal, card)
		return
	}
	r.tessForecastColumns(p.data, t, pal, card)
}

func (r *paint) tessWeatherNow(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	temp, cond, ok := strings.Cut(t.Value, " · ")
	if !ok {
		temp, cond = "", t.Value
	}
	_, sky := weatherGlyph(t.State)
	sky = tessLegible(sky, card, p)
	if b.Dx() >= 172 && b.Dy() >= 34 {
		w := min(b.Dx()/5, b.Dy(), 138)
		icon := image.Rect(b.Min.X, b.Min.Y, b.Min.X+w, b.Max.Y)
		r.tessKeyIcon(t.Icon, icon, w*4/5, sky)
		b.Min.X = icon.Max.X + max(2, w/10)
		if temp != "" {
			x := b.Max.X - b.Dx()*41/100
			r.tessLine(image.Rect(x, b.Min.Y, b.Max.X, b.Max.Y), temp, min(104, b.Dy()*4/5), true, p.text)
			b.Max.X = x - 2
		}
		r.tessLine(tessBand(b, 0, 50), t.Name, min(58, b.Dy()*2/5), true, p.text)
		r.tessLine(tessBand(b, 50, 100), cond, min(44, b.Dy()/3), false, p.sub)
		return
	}
	// A narrow strip can keep its temperature beside a small icon and its
	// condition on a separate line without abbreviating the current value.
	top := tessBand(b, 0, 50)
	w := min(top.Dy(), b.Dx()/3)
	r.tessKeyIcon(t.Icon, image.Rect(b.Min.X, top.Min.Y, b.Min.X+w, top.Max.Y), w*4/5, sky)
	top.Min.X += w
	if temp == "" {
		temp, cond = cond, ""
	}
	r.tessLine(top, temp, 46, true, p.text)
	if b.Dy() >= 66 && cond != "" {
		r.tessLine(tessBand(b, 50, 75), t.Name, 28, true, p.text)
		r.tessLine(tessBand(b, 75, 100), cond, 24, false, p.sub)
	} else {
		r.tessLine(tessBand(b, 50, 100), t.Name, 24, false, p.text)
	}
}

// The manager sends local weekday labels and local 24-hour clock strings.
// Do not infer dates or apply the device time zone to them a second time.
func tessForecastLabel(d tessera.Day, t tessera.Placed) string {
	if t.Hourly && !t.Clock24h {
		if at, err := time.Parse("15:04", d.Name); err == nil {
			if at.Minute() == 0 {
				return at.Format("3 PM")
			}
			return tessTime(at, false)
		}
	}
	return d.Name
}

func (r *paint) tessHourOrDay(b image.Rectangle, d tessera.Day, t tessera.Placed, limit int, ink color.RGBA) {
	if t.Hourly {
		// Leave room between adjacent hours. The twelve-hour form can
		// include both minutes and an AM/PM suffix.
		width := 3
		if !t.Clock24h {
			width = 5
		}
		limit = min(limit, b.Dx()/width)
	}
	r.tessLine(b, tessForecastLabel(d, t), limit, false, ink)
}

func tessMeasure(v float64, present bool, suffix string) string {
	if !present || math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	if v = math.Round(v); v == 0 {
		return "0" + suffix
	}
	return strconv.FormatFloat(v, 'f', 0, 64) + suffix
}

func (r *paint) tessDayGlyph(b image.Rectangle, d tessera.Day, p dashPal, card color.RGBA) {
	if d.Condition == "" {
		return
	}
	icon, ink := weatherGlyph(d.Condition)
	r.tessKeyIcon(icon, b, min(b.Dx(), b.Dy())*4/5, tessLegible(ink, card, p))
}

func (r *paint) tessForecastRows(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	cool := tessLegible(rainInk(), card, p)
	var chance bool
	for _, d := range t.Days {
		chance = chance || d.HasChance && b.Dx() >= 190
	}
	for i, d := range t.Days {
		row := image.Rect(b.Min.X, b.Min.Y+i*b.Dy()/len(t.Days), b.Max.X, b.Min.Y+(i+1)*b.Dy()/len(t.Days))
		if chance {
			rain := row
			rain.Min.X = row.Max.X - row.Dx()/4
			row.Max.X = rain.Min.X
			r.tessLine(rain, tessMeasure(d.Chance, d.HasChance, t.Numbers.PercentSign()), 28, false, cool)
		}
		name := row
		name.Max.X = row.Min.X + row.Dx()/3
		if t.Hourly {
			name.Max.X = max(name.Max.X, row.Min.X+34)
			if !t.Clock24h {
				name.Max.X = max(name.Max.X, row.Min.X+min(55, row.Dx()*55/100))
			}
		}
		r.tessHourOrDay(name, d, t, 32, p.text)
		temps := row
		temps.Min.X = row.Max.X - row.Dx()/3
		r.tessDayGlyph(image.Rect(name.Max.X, row.Min.Y, temps.Min.X, row.Max.Y), d, p, card)
		top := temps
		if d.HasLow {
			top = tessBand(temps, 0, 50)
			r.tessLine(tessBand(temps, 50, 100), tessMeasure(d.Low, true, "°"), 26, false, cool)
		}
		r.tessLine(top, tessMeasure(d.High, d.HasHigh, "°"), 38, true, p.text)
	}
}

func (r *paint) tessForecastColumns(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	cool := tessLegible(rainInk(), card, p)
	low, chance := false, false
	chart := t.Hourly && len(t.Days) >= 3 && b.Dy() >= 132
	for _, d := range t.Days {
		low = low || d.HasLow
		chance = chance || d.HasChance
		chart = chart && d.HasHigh
	}
	if chart {
		// Keep the first and last points under their actual hour labels.
		points := make([]float64, len(t.Days))
		for i, d := range t.Days {
			points[i] = d.High
		}
		trend := tessBand(b, 72, 97)
		margin := b.Dx() / (2 * len(t.Days))
		trend.Min.X += margin
		trend.Max.X -= margin
		r.historyLine(trend, points, tessLegible(p.accent, card, p))
		b = tessBand(b, 0, 70)
	}
	n := len(t.Days)
	chance = chance && b.Dy() >= 116
	for i, d := range t.Days {
		cell := image.Rect(b.Min.X+i*b.Dx()/n, b.Min.Y, b.Min.X+(i+1)*b.Dx()/n, b.Max.Y)
		line := max(16, b.Dy()/5)
		title := cell
		title.Max.Y = cell.Min.Y + line
		gap := min(6, title.Dx()/14)
		title.Min.X += gap
		title.Max.X -= gap
		r.tessHourOrDay(title, d, t, min(40, line*4/5), p.text)
		take := func(h int) image.Rectangle {
			at := cell
			at.Min.Y = cell.Max.Y - h
			cell.Max.Y = at.Min.Y
			return at
		}
		if chance {
			r.tessLine(take(line), tessMeasure(d.Chance, d.HasChance, t.Numbers.PercentSign()), 28, false, cool)
		}
		if low {
			r.tessLine(take(line), tessMeasure(d.Low, d.HasLow, "°"), min(36, line*4/5), false, cool)
		}
		r.tessLine(take(max(17, b.Dy()/4)), tessMeasure(d.High, d.HasHigh, "°"), min(50, b.Dy()/5), true, p.text)
		cell.Min.Y = title.Max.Y
		r.tessDayGlyph(cell, d, p, card)
	}
}
