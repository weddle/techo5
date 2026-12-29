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

// Keep compact headings legible without spending half the width on a
// full-size badge. A hidden icon reserves no room.
func (r *paint) tessWeatherHeading(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	if b.Dx() >= 168 {
		r.tessEntityRow(b, t, p, card)
		return
	}
	if t.Icon != "" && b.Dx() >= 76 {
		icon := b
		icon.Max.X = icon.Min.X + min(b.Dx()/5, b.Dy())
		r.tessKeyIcon(t.Icon, icon, icon.Dx(), tessSignal(t, p, card))
		b.Min.X = icon.Max.X + 2
	}
	r.tessEntityWords(b, t, max(14, b.Dx()/6), false, p.text, p.sub)
}

// Large value means the temperature itself. Squeezing the whole translated
// condition into the same line would force the digits down to caption size.
func (r *paint) tessWeatherWatch(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	reading, condition := weatherWords(t.Value)
	if reading == "" {
		reading, condition = condition, ""
	}
	head := b
	head.Max.Y = b.Min.Y + min(108, max(18, b.Dy()/3))
	t.Value = condition
	r.tessWeatherHeading(head, t, p, card)
	b.Min.Y = head.Max.Y
	r.tessLine(b, reading, 320, false, p.text)
}

// Larger standard tiles keep the current condition prominent, even when
// the service sends forecasts alongside every state. Use the same fallback
// on a forecast with no observations instead of leaving a blank chart.
func (r *paint) tessWeatherTile(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) bool {
	if len(t.Days) > 0 && (t.Display == "forecast" || t.Display == "hourly") && (t.Rows > 1 || t.Cols > 1) {
		r.tessForecast(b, t, p, card)
		return true
	}
	if t.Rows < 2 || b.Dx() < 164 || b.Dy() < 128 {
		return false
	}
	reading, condition := weatherWords(t.Value)
	if reading == "" || condition == "" {
		return false
	}
	short := min(b.Dx(), b.Dy())
	a := b.Inset(min(28, max(6, short/28)))
	header := a
	header.Max.Y = header.Min.Y + min(a.Dy()/3, max(46, min(100, r.s(46))))
	t.Value = reading
	r.tessWeatherHeading(header, t, p, card)
	a.Min.Y = header.Max.Y
	r.tessLine(a, condition, min(104, max(26, short/8)), true, p.text)
	return true
}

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
	if t.Hourly && !p.down && r.tessHourChart(p.data, t, pal, card) {
		return
	}
	t.Days = t.Days[:p.count]
	if p.down {
		r.tessForecastRows(p.data, t, pal, card)
		return
	}
	r.tessForecastColumns(p.data, t, pal, card)
}

func weatherWords(value string) (string, string) {
	if temp, cond, ok := strings.Cut(value, " · "); ok {
		return temp, cond
	}
	return "", value
}

func (r *paint) tessWeatherNow(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	temp, cond := weatherWords(t.Value)
	// A side panel has space for a proper entity row, the current
	// temperature, and just today's high and low if both were sent.
	if b.Dx() >= 104 && b.Dy() >= 96 && b.Dx() < b.Dy()*5/2 && temp != "" {
		header := b
		header.Max.Y = header.Min.Y + min(104, max(34, b.Dy()/3))
		t.Value = cond
		r.tessWeatherHeading(header, t, p, card)
		b.Min.Y = header.Max.Y
		if w := t.Weather; w != nil && len(w.Daily) > 0 && b.Dy() >= 82 {
			d := w.Daily[0]
			if d.HasHigh && d.HasLow {
				row := b
				row.Min.Y = row.Max.Y - min(58, b.Dy()/4)
				highLow := tessMeasure(d.High, true, "°") + " / " + tessMeasure(d.Low, true, "°")
				r.tessLabel(row, highLow, min(40, row.Dy()*3/4), false, p.sub, false)
				b.Max.Y = row.Min.Y
			}
		}
		r.tessLabel(b, temp, min(160, b.Dy()*4/5), false, p.text, false)
		return
	}
	if b.Dx() >= 172 && b.Dy() >= 34 {
		if temp != "" {
			x := b.Max.X - b.Dx()*36/100
			r.tessLine(image.Rect(x, b.Min.Y, b.Max.X, b.Max.Y), temp, min(104, b.Dy()*4/5), false, p.text)
			b.Max.X = x - 2
		}
		t.Value = cond
		r.tessWeatherHeading(b, t, p, card)
		return
	}
	// Keep a complete temperature beside a small icon on narrow rows.
	top := tessBand(b, 0, 50)
	if t.Icon != "" {
		w := min(top.Dy(), b.Dx()/3)
		_, sky := weatherGlyph(t.State)
		r.tessKeyIcon(t.Icon, image.Rect(b.Min.X, top.Min.Y, b.Min.X+w, top.Max.Y), w*4/5, tessLegible(sky, card, p))
		top.Min.X += w
	}
	if temp == "" {
		temp, cond = cond, ""
	}
	r.tessLine(top, temp, 46, true, p.text)
	if b.Dy() < 66 {
		cond = ""
	}
	t.Value = cond
	r.tessEntityWords(tessBand(b, 50, 100), t, min(28, max(14, b.Dy()/6)), true, p.text, p.sub)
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
		if t.Icon != "" {
			r.tessDayGlyph(image.Rect(name.Max.X, row.Min.Y, temps.Min.X, row.Max.Y), d, p, card)
		}
		top := temps
		if d.HasLow {
			top = tessBand(temps, 0, 50)
			r.tessLine(tessBand(temps, 50, 100), tessMeasure(d.Low, true, "°"), 26, false, p.sub)
		}
		r.tessLine(top, tessMeasure(d.High, d.HasHigh, "°"), 38, true, p.text)
	}
}

// A chart can carry every sample without printing a row of tiny identical
// cloud icons. Keep the actual first and last timestamps and thin only the
// intermediate labels. Fall back to columns for gaps, repeats and bad times.
func hourMarks(b image.Rectangle, t tessera.Placed) []int {
	n := len(t.Days)
	if n < 3 || n > 48 || b.Dx() < 174 || b.Dy() < 118 {
		return nil
	}
	last := -1
	for _, d := range t.Days {
		at, err := time.Parse("15:04", d.Name)
		if err != nil || !d.HasHigh || d.HasLow || math.IsNaN(d.High) || math.IsInf(d.High, 0) {
			return nil
		}
		minute := at.Hour()*60 + at.Minute()
		if last >= 0 && minute != (last+60)%1440 {
			return nil
		}
		last = minute
	}
	cell := 104
	if !t.Clock24h {
		cell = 122
	}
	count := min(n, max(2, b.Dx()/cell))
	// If thinning leaves adjacent labels, their spacing still limits
	// every cell. Showing all hours instead makes those cells at least
	// as wide and avoids a hole in the middle of a short forecast.
	if 2*(count-1) > n-1 {
		count = n
	}
	marks := make([]int, count)
	for i := range marks {
		marks[i] = (i*(n-1) + (count-1)/2) / (count - 1)
	}
	return marks
}

func (r *paint) tessHourChart(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) bool {
	marks := hourMarks(b, t)
	if len(marks) == 0 {
		return false
	}
	n := len(t.Days)
	minTemp, maxTemp := t.Days[0].High, t.Days[0].High
	chance := false
	for _, d := range t.Days {
		minTemp, maxTemp = min(minTemp, d.High), max(maxTemp, d.High)
		chance = chance || d.HasChance
	}
	chance = chance && b.Dy() >= 155
	head := tessBand(b, 0, 41)
	labels := b
	labels.Min.Y = b.Max.Y - min(52, max(20, b.Dy()/7))
	chart := b
	chart.Min.Y, chart.Max.Y = head.Max.Y, labels.Min.Y
	rain := chart
	if chance {
		rain.Min.Y = rain.Max.Y - min(46, max(18, b.Dy()/8))
		chart.Max.Y = rain.Min.Y
	}
	inset := b.Dx() / (2 * len(marks))
	span := b.Dx() - inset*2
	x := func(i int) int { return b.Min.X + inset + span*i/(n-1) }
	half := inset - 1
	for i := 1; i < len(marks); i++ {
		half = min(half, (x(marks[i])-x(marks[i-1]))/2-1)
	}
	low := tessLegible(rainInk(), card, p)
	line := lerp(card, p.sub, .25)
	for _, y := range []int{chart.Min.Y, chart.Max.Y - 1} {
		r.fillRect(image.Rect(b.Min.X, y, b.Max.X, y+1), line)
	}
	for _, i := range marks {
		d, cx := t.Days[i], x(i)
		cell := func(row image.Rectangle) image.Rectangle {
			row.Min.X, row.Max.X = cx-half, cx+half
			return row
		}
		r.fillRect(image.Rect(cx, chart.Min.Y, cx+1, chart.Max.Y), line)
		top := cell(head)
		if t.Icon != "" && d.Condition != "" {
			r.tessDayGlyph(tessBand(top, 0, 54), d, p, card)
			top = tessBand(top, 54, 100)
		}
		r.tessLine(top, tessMeasure(d.High, true, "°"), min(50, head.Dy()*2/5), true, p.text)
		r.tessHourOrDay(cell(labels), d, t, min(36, labels.Dy()*2/3), p.sub)
		if chance {
			r.tessLine(cell(rain), tessMeasure(d.Chance, d.HasChance, t.Numbers.PercentSign()), min(32, rain.Dy()*2/3), false, low)
		}
	}
	ink := tessLegible(p.accent, card, p)
	width := float64(min(5, max(2, chart.Dy()/32)))
	graph := tessBand(chart, 16, 84)
	var last image.Point
	mark := 0
	for i, d := range t.Days {
		frac := .5
		if maxTemp > minTemp {
			frac = tessFrac(d.High, minTemp, maxTemp)
		}
		pt := image.Pt(x(i), graph.Max.Y-int(math.Round(frac*float64(graph.Dy()))))
		if i != 0 {
			r.aaLine(float64(last.X), float64(last.Y), float64(pt.X), float64(pt.Y), width, ink)
		}
		if mark < len(marks) && marks[mark] == i {
			r.aaDisc(float64(pt.X), float64(pt.Y), width*1.45, ink)
			mark++
		}
		last = pt
	}
	return true
}

func (r *paint) tessForecastColumns(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	cool := tessLegible(rainInk(), card, p)
	low, chance := false, false
	for _, d := range t.Days {
		low = low || d.HasLow
		chance = chance || d.HasChance
	}
	n := len(t.Days)
	chance = chance && b.Dy() >= 116
	for i, d := range t.Days {
		cell := image.Rect(b.Min.X+i*b.Dx()/n, b.Min.Y, b.Min.X+(i+1)*b.Dx()/n, b.Max.Y)
		// Separate adjacent minus signs, units and probabilities as well
		// as their headings.
		gap := min(8, cell.Dx()/12)
		cell.Min.X += gap
		cell.Max.X -= gap
		line := max(16, b.Dy()/5)
		title := cell
		title.Max.Y = cell.Min.Y + line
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
			r.tessLine(take(line), tessMeasure(d.Low, d.HasLow, "°"), min(36, line*4/5), false, p.sub)
		}
		r.tessLine(take(max(17, b.Dy()/4)), tessMeasure(d.High, d.HasHigh, "°"), min(50, b.Dy()/5), true, p.text)
		cell.Min.Y = title.Max.Y
		if t.Icon != "" {
			r.tessDayGlyph(cell, d, p, card)
		}
	}
}
