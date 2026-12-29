//go:build !dot && !spot

package display

import (
	"fmt"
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
	// A two-line heading needs 31 pixels. Keep the condition when
	// the temperature still has room for a large face below it.
	if condition != "" && b.Dy() >= 31+56 {
		head.Max.Y = max(head.Max.Y, head.Min.Y+31)
	}
	t.Value = condition
	r.tessWeatherHeading(head, t, p, card)
	b.Min.Y = head.Max.Y
	r.tessLine(b, reading, 320, false, p.text)
}

// Larger standard tiles keep the current condition prominent, even when
// the service sends forecasts alongside every state. Use the same fallback
// on a forecast with no observations instead of leaving a blank chart.
func (r *paint) tessWeatherTile(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) bool {
	// A full or wide style can occupy just one cell on a one-column grid.
	if len(t.Days) > 0 && (t.Display == "forecast" || t.Display == "hourly") {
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

const (
	tessMinHourChartHeight  = 118
	tessMinHourChanceHeight = 77
)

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
		if !t.Clock24h || t.Days[0].HasOffset {
			col = 65
		}
	}
	// A tall enough daily page can use its full width for the curve.
	if b.Dx() >= 2*b.Dy() && b.Dx() >= 168 && (t.Hourly || b.Dy() < 300) {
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
		// A few pixels of the current reading can save a whole hourly
		// curve. Keep the original columns for incomplete data and legacy
		// clocks with rain chances that a short chart would omit.
		if need := tessMinHourChartHeight - p.data.Dy(); t.Hourly && t.Days[0].HasOffset && need > 0 && need <= gap/2 {
			chart := p.data
			chart.Min.Y -= need
			if len(hourMarks(chart, t)) > 0 {
				p.now.Max.Y -= need
				p.data = chart
			}
		}
	}
	extra := 0
	if p.data.Dy() >= p.data.Dx() && p.data.Dx() >= 88 && p.data.Dy() >= 96 {
		p.down = true
		const row = 44
		p.count = min(len(t.Days), p.data.Dy()/row)
		// Complete a nearly fitting hour on narrow timelines. A wider
		// clock (one third of the row) can use 24px type or larger and
		// needs its extra height for the day marker.
		need := (p.count+1)*row - p.data.Dy()
		if t.Hourly && t.Days[0].HasOffset && p.count < len(t.Days) &&
			p.data.Dx()/3 < 3*24 && p.now.Dy() >= 150 && need <= min(gap, row/4) {
			extra = need
			p.count++
		}
	} else if p.data.Dy() >= 65 || t.Hourly && p.data.Dy() >= 49 {
		p.count = min(len(t.Days), p.data.Dx()/col)
		// Compact rain amounts occupy 20 pixels. Use a little outer
		// padding to keep the chance above them on legacy hour columns.
		need := tessMinHourChanceHeight + 20 - p.data.Dy()
		if p.side && t.Hourly && !t.Days[0].HasOffset && need > 0 && need <= gap/2 && tessRainPeak(t) >= 0 {
			for _, d := range t.Days[:p.count] {
				if d.HasChance {
					extra = need
					break
				}
			}
		}
	} else if !t.Hourly && p.data.Dy() >= 48 {
		// On a short strip the two temperatures must fit side by side.
		p.count = min(len(t.Days), p.data.Dx()/56)
	}
	if p.count == 0 {
		return tessForecastPlan{now: b}
	}
	// Share the cost between the two margins without resizing the
	// current conditions or shrinking the forecast rows.
	p.data.Min.Y -= extra / 2
	p.data.Max.Y += extra - extra/2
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
	if !t.Hourly && p.data.Dy() < 65 {
		r.tessDailyStrip(p.data, t, pal, card)
		return
	}
	r.tessWeatherColumns(p.data, t, pal, card, !t.Hourly)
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
	// temperature, and the first forecast range if both were sent.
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
				highLow := tessForecastRange(d)
				r.tessLabel(row, highLow, min(40, row.Dy()*3/4), false, p.sub, false)
				b.Max.Y = row.Min.Y
			}
		}
		r.tessLabel(b, temp, min(160, b.Dy()*4/5), false, p.text, false)
		return
	}
	// On a very shallow daily strip, favor a single row so the
	// condition and current temperature remain visible together.
	if b.Dy() >= 34 && (b.Dx() >= 172 || !t.Hourly && b.Dy() < 66 && b.Dx() >= 144) {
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
	if !t.Hourly {
		return d.Name
	}
	label := d.Name
	if !t.Clock24h {
		if at, err := time.Parse("15:04", d.Name); err == nil {
			if at.Minute() == 0 {
				label = at.Format("3 PM")
			} else {
				label = tessTime(at, false)
			}
		}
	}
	return label
}

// The hours have no calendar date, and the daily list can start tomorrow.
// A relative day marker distinguishes repeated clock labels across pages.
func tessHourDayMarker(d tessera.Day) string {
	if d.HasOffset {
		if d.HourOffset < 0 {
			return "-1"
		}
		if d.HourOffset >= 24 {
			return "+" + strconv.Itoa(d.HourOffset/24)
		}
	}
	return ""
}

func (r *paint) tessHourOrDay(b image.Rectangle, d tessera.Day, t tessera.Placed, limit int, ink color.RGBA) {
	label := tessForecastLabel(d, t)
	if !t.Hourly {
		r.tessLine(b, label, limit, false, ink)
		return
	}
	// Keep the clock the same size and at the same height before and
	// after midnight. Only a short strip needs the marker on one line.
	width := 3
	if !t.Clock24h {
		width = 5
	}
	if d.HasOffset {
		marker := tessHourDayMarker(d)
		if b.Dy() >= 38 {
			if !t.Clock24h {
				width = 4 // compact hours have no minutes
			}
			height := min(24, max(16, b.Dy()/3))
			pad := max(0, (b.Dy()-height-min(limit, b.Dx()/width)*3/2)/2)
			b.Min.Y += pad
			b.Max.Y -= pad
			note := b
			note.Min.Y = b.Max.Y - height
			b.Max.Y = note.Min.Y
			r.tessLine(note, marker, height*3/4, false, ink)
		} else {
			width = 5
			if marker != "" {
				label += " " + marker
			}
		}
	}
	r.tessLine(b, label, min(limit, b.Dx()/width), false, ink)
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

// On a daily chart, a column's first point is its high and the second
// its low. In a narrow portrait the same sequence runs down the rows.
// Keep all values on one scale and leave gaps at absent measurements.
func (r *paint) tessDailyCurve(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, down bool) bool {
	if t.Hourly || len(t.Days) < 2 || min(b.Dx(), b.Dy()) < 14 {
		return false
	}
	valid := func(v float64, ok bool) bool { return ok && !math.IsNaN(v) && !math.IsInf(v, 0) }
	lo, hi := math.Inf(1), math.Inf(-1)
	pair := false
	for _, d := range t.Days {
		high, low := valid(d.High, d.HasHigh), valid(d.Low, d.HasLow)
		if high && low {
			if d.High < d.Low {
				return false
			}
			pair = true
		}
		if high {
			lo, hi = min(lo, d.High), max(hi, d.High)
		}
		if low {
			lo, hi = min(lo, d.Low), max(hi, d.Low)
		}
	}
	if !pair || math.IsInf(hi-lo, 0) {
		return false
	}
	ink := p.accent
	if c, ok := swatches[t.Background]; ok {
		ink = c
	}
	ink = tessLegible(ink, card, p)
	along, across := b.Dx(), b.Dy()
	if down {
		along, across = across, along
	}
	weight := float64(max(2, min(5, along/165, across/18)))
	pad := weight*1.5 + 1
	point := func(pos, level float64) (float64, float64) {
		if down {
			return float64(b.Min.X) + level, float64(b.Min.Y) + pos
		}
		return float64(b.Min.X) + pos, float64(b.Max.Y) - level
	}
	var prevPos, prevLevel float64
	join := false
	plot := func(i int, value float64, present bool) {
		if !valid(value, present) {
			join = false
			return
		}
		pos := float64((2*i+1)*along) / float64(4*len(t.Days))
		level := float64(across) / 2
		if hi > lo {
			level = pad + tessFrac(value, lo, hi)*(float64(across)-2*pad)
		}
		x, y := point(pos, level)
		if join {
			// Ease into each reading without overshooting the two
			// observations, even when adjacent days change sharply.
			u, v := point(prevPos, prevLevel)
			steps := max(6, int((pos-prevPos)/5))
			for j := 1; j <= steps; j++ {
				f := float64(j) / float64(steps)
				xx, yy := point(prevPos+f*(pos-prevPos), prevLevel+smoothstep(0, 1, f)*(level-prevLevel))
				r.aaLine(u, v, xx, yy, weight, ink)
				u, v = xx, yy
			}
		}
		r.aaDisc(x, y, weight*1.25, ink)
		prevPos, prevLevel, join = pos, level, true
	}
	for i, d := range t.Days {
		plot(2*i, d.High, d.HasHigh)
		plot(2*i+1, d.Low, d.HasLow)
	}
	return true
}

// A shallow landscape panel can still fit the whole cycle between
// two lines. Keep each high and low under its own end of the curve.
func (r *paint) tessDailyStrip(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	graph := b
	graph.Min.Y += 16
	graph.Max.Y -= 16
	r.tessDailyCurve(graph, t, p, card, false)
	n := len(t.Days)
	for i, d := range t.Days {
		x1, x2 := b.Min.X+i*b.Dx()/n, b.Min.X+(i+1)*b.Dx()/n
		mid := (x1 + x2) / 2
		title := image.Rect(x1, b.Min.Y, x2, graph.Min.Y)
		if t.Icon != "" && d.Condition != "" {
			r.tessDayGlyph(image.Rect(mid, b.Min.Y, x2, graph.Min.Y), d, p, card)
			title.Max.X = mid
		}
		r.tessLine(title, d.Name, 14, false, p.text)
		r.tessLine(image.Rect(x1, graph.Max.Y, mid, b.Max.Y), tessMeasure(d.High, d.HasHigh, "°"), 14, true, p.text)
		r.tessLine(image.Rect(mid, graph.Max.Y, x2, b.Max.Y), tessMeasure(d.Low, d.HasLow, "°"), 14, false, p.sub)
	}
}

func (r *paint) tessChance(b image.Rectangle, d tessera.Day, t tessera.Placed, ink color.RGBA) {
	// Let the smallest label sizes fit “100%” before truncating it.
	limit := 28
	if b.Dx() < 52 {
		limit = 16
	}
	r.tessLine(b, tessMeasure(d.Chance, d.HasChance, t.Numbers.PercentSign()), limit, false, ink)
}

func (r *paint) tessForecastRows(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	cool := tessLegible(rainInk(), card, p)
	var chance bool
	for _, d := range t.Days {
		chance = chance || d.HasChance && b.Dx() >= 190
	}
	amount := b.Dx() >= 177 && tessRainPeak(t) >= 0

	// Keep the labels beside the graph in the same order as the
	// observations. Reserve enough width for any reported rain chance.
	if !t.Hourly {
		graph := b
		graph.Min.X += max(108, b.Dx()*3/5)
		if chance || amount {
			graph.Min.X = max(graph.Min.X, b.Min.X+164)
		}
		if graph.Dx() >= 30 && r.tessDailyCurve(graph, t, p, card, true) {
			b.Max.X = graph.Min.X - 3
		}
	}
	for i, d := range t.Days {
		row := image.Rect(b.Min.X, b.Min.Y+i*b.Dy()/len(t.Days), b.Max.X, b.Min.Y+(i+1)*b.Dy()/len(t.Days))
		if chance || amount {
			rain := row
			rain.Min.X = row.Max.X - max(50, row.Dx()/4)
			row.Max.X = rain.Min.X
			top := rain
			if amount && chance {
				top, rain = tessBand(rain, 0, 50), tessBand(rain, 50, 100)
			}
			if amount {
				r.tessRainValue(top, d, t, cool)
			}
			if chance {
				r.tessChance(rain, d, t, cool)
			}
		}
		name := row
		name.Max.X = row.Min.X + row.Dx()/3
		if t.Hourly {
			name.Max.X = max(name.Max.X, row.Min.X+34)
			if !t.Clock24h || d.HasOffset {
				name.Max.X = max(name.Max.X, row.Min.X+min(62, row.Dx()*55/100))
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

// The same wall clock on another day is not an adjacent sample.
// Repeated or skipped hours at a clock change also break the trace.
func tessConsecutiveHours(a, b tessera.Day) bool {
	if a.HasOffset || b.HasOffset {
		return a.HasOffset && b.HasOffset && b.HourOffset == a.HourOffset+1
	}
	x, err := time.Parse("15:04", a.Name)
	if err != nil {
		return false
	}
	y, err := time.Parse("15:04", b.Name)
	return err == nil && y.Hour() == (x.Hour()+1)%24 && y.Minute() == x.Minute()
}

// A chart can carry every sample without printing a row of tiny identical
// cloud icons. Keep the actual first and last timestamps and thin only the
// intermediate labels. Fall back to columns for gaps, repeats and bad times.
func hourMarks(b image.Rectangle, t tessera.Placed) []int {
	n := len(t.Days)
	if n < 3 || n > 48 || b.Dx() < 174 || b.Dy() < tessMinHourChartHeight {
		return nil
	}
	for i, d := range t.Days {
		if !d.HasHigh || d.HasLow || math.IsNaN(d.High) || math.IsInf(d.High, 0) || i > 0 && !tessConsecutiveHours(t.Days[i-1], d) {
			return nil
		}
	}
	// Long offset forecasts repeat the same clock hours. A uniform stride
	// can land on the same low every day. Reserve the endpoints and the
	// turns of the trace first, then fill long stretches between them.
	if t.Days[0].HasOffset {
		// An offset supplies whole hours. Budget for a compact clock on
		// narrow tiles, with a little more space for rain and its unit.
		cell := max(34, min(84, max(54, b.Dy()/5), b.Dx()*18/100))
		for _, d := range t.Days {
			if d.HasRain {
				cell = max(46, cell)
				break
			}
		}
		// Leave a half cell at either end and round up to whole hours.
		step := 1 + ((n-1)*cell-1)/(b.Dx()-cell)
		marks := []int{0}
		for i := 1; i < n; i++ {
			start := marks[len(marks)-1]
			if i < n-1 {
				if i-start < step || n-1-i < step {
					continue
				}
				a, v, z := t.Days[i-1].High, t.Days[i].High, t.Days[i+1].High
				if !(a < v && v >= z || a > v && v <= z) {
					continue
				}
			}
			parts := max(1, (i-start)/step)
			for j := 1; j <= parts; j++ {
				marks = append(marks, start+((i-start)*j+parts/2)/parts)
			}
		}
		return marks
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

// Day offsets are relative to the sender's midnight. Neither the local
// device date nor the first daily forecast establishes that weekday.
func tessHourHeading(d tessera.Day) string {
	switch {
	case !d.HasOffset:
		return ""
	case d.HourOffset < 0:
		return tr("ui_missed_yesterday")
	case d.HourOffset < 24:
		return tr("today")
	case d.HourOffset < 48:
		return tr("tomorrow")
	default:
		return fmt.Sprintf(tr("ui_cal_in_days"), d.HourOffset/24)
	}
}

func (r *paint) tessHourCaptions(b image.Rectangle, top int, days []tessera.Day, marks []int, x func(int) int, line, ink color.RGBA) {
	// The clocks share one day caption so the times stay legible.
	// A partial first or last day may have room only for its offset.
	left := b.Min.X
	for j, i := range marks {
		right := b.Max.X
		if j+1 < len(marks) {
			next := marks[j+1]
			if tessHourDayMarker(days[i]) == tessHourDayMarker(days[next]) {
				continue
			}
			right = (x(i) + x(next)) / 2
			r.fillRect(image.Rect(right, b.Min.Y, right+1, b.Max.Y), line)
		}
		day := image.Rect(left+2, top, right-2, b.Max.Y)
		caption := tessHourHeading(days[i])
		if f := r.textFacePx(false, 12); f != nil && r.width(f, caption) > day.Dx() {
			caption = tessHourDayMarker(days[i])
		}
		r.tessLine(day, caption, day.Dy()*3/4, false, ink)
		left = right
	}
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
	peak := tessRainPeak(t)
	chance = chance && b.Dy() >= 155
	head := tessBand(b, 0, 41)
	labels := b
	labels.Min.Y = b.Max.Y - min(52, max(20, b.Dy()/7))
	offsets := t.Days[0].HasOffset
	grouped := offsets && (t.Days[0].HourOffset < 0 || t.Days[n-1].HourOffset >= 24)
	if grouped {
		head.Max.Y = b.Min.Y + min(132, b.Dy()*35/100)
		labels = labels.Sub(image.Pt(0, min(34, max(18, b.Dy()/10))))
	}
	chart := b
	chart.Min.Y, chart.Max.Y = head.Max.Y, labels.Min.Y
	rain := chart
	if chance {
		rain.Min.Y = rain.Max.Y - min(46, max(18, b.Dy()/8))
		chart.Max.Y = rain.Min.Y
	}
	buckets := chart
	if peak >= 0 {
		height := min(66, max(24, b.Dy()/6))
		if chart.Dy()-height < 24 {
			height = 10
			if grouped && chart.Dy() >= 38 {
				height = 20 // four pixels for the bar, sixteen for its amount
			}
		}
		buckets.Min.Y = buckets.Max.Y - height
		chart.Max.Y = buckets.Min.Y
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
	if peak >= 0 {
		depth := min(buckets.Dy(), max(8, buckets.Dy()/3))
		if buckets.Dy() == 20 {
			depth = 4
		}
		width := max(1, span/(n-1)-1)
		for i, d := range t.Days {
			left := x(i) - width/2
			r.tessRainBar(image.Rect(left, buckets.Min.Y, left+width, buckets.Min.Y+depth), d, peak, low)
		}
		buckets.Min.Y += depth
	}
	if grouped {
		r.tessHourCaptions(image.Rect(b.Min.X, labels.Min.Y, b.Max.X, b.Max.Y), labels.Max.Y, t.Days, marks, x, line, p.text)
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
		if offsets {
			clock := tessForecastLabel(d, t)
			if !t.Clock24h && half < 19 {
				clock = strings.Replace(clock, " ", "", 1)
			}
			r.tessLine(cell(labels), clock, min(32, labels.Dy()*2/3, half*2/3), false, p.sub)
		} else {
			r.tessHourOrDay(cell(labels), d, t, min(36, labels.Dy()*2/3), p.sub)
		}
		if peak >= 0 {
			r.tessRainValue(cell(buckets), d, t, low)
		}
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
		if offsets && maxTemp > minTemp {
			// Relative colour follows the same range as the trace, in
			// either unit, without assuming an absolute heat threshold.
			ink = tessLegible(lerp(rainInk(), sunInk(), frac), card, p)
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

// Distribute leftover pixels between cells. Even one extra pixel in
// alternating cells can select a different font size for the same clock.
func tessForecastColumn(b image.Rectangle, i, n int) image.Rectangle {
	x := b.Min.X + i*b.Dx()/n
	return image.Rect(x, b.Min.Y, x+b.Dx()/n, b.Max.Y)
}

// The weather panel has its own trend view. Keep its short fallback
// plain and reserve space for a daily curve only on the tile.
func (r *paint) tessForecastColumns(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	r.tessWeatherColumns(b, t, p, card, false)
}

func (r *paint) tessWeatherColumns(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, daily bool) {
	cool := tessLegible(rainInk(), card, p)
	low, chance, icons := false, false, false
	for _, d := range t.Days {
		low = low || d.HasLow
		chance = chance || d.HasChance
		icons = icons || t.Icon != "" && d.Condition != ""
	}
	n := len(t.Days)
	// On a short daily tile keep the existing high/low curve. The
	// detail panel can show amounts even when there is no chart.
	if !daily || !low || b.Dy() >= 121 {
		b = r.tessRainStrip(b, t, p, card)
	}
	chance = chance && (b.Dy() >= 84 || !daily && b.Dy() >= tessMinHourChanceHeight)
	line, high := max(16, b.Dy()/5), max(17, b.Dy()/4)
	if chance && low && b.Dy() < 88 {
		line, high = 16, 16
	}
	chartHeight := 0
	if daily && low {
		// Start with the label rows and give the graph the rest. A
		// short or incomplete report can still use the plain columns.
		caption, reading := max(16, b.Dy()/7), max(16, b.Dy()/6)
		graph := b
		graph.Min.Y += caption + reading
		if icons {
			graph.Min.Y += max(14, b.Dy()/5)
		}
		graph.Max.Y -= caption
		if chance {
			graph.Max.Y -= caption
		}
		if r.tessDailyCurve(graph, t, p, card, false) {
			line, high, chartHeight = caption, reading, graph.Dy()
		}
	}
	for i, d := range t.Days {
		cell := tessForecastColumn(b, i, n)
		// Separate adjacent minus signs, units and probabilities as well
		// as their headings.
		gap := min(8, cell.Dx()/12)
		if daily && cell.Dx() < 48 || t.Hourly && cell.Dx() < 78 {
			gap = 1
		}
		cell.Min.X += gap
		cell.Max.X -= gap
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
			r.tessChance(take(line), d, t, cool)
		}
		if low {
			r.tessLine(take(line), tessMeasure(d.Low, d.HasLow, "°"), min(36, line*4/5), false, p.sub)
		}
		cell.Max.Y -= chartHeight
		r.tessLine(take(high), tessMeasure(d.High, d.HasHigh, "°"), min(50, b.Dy()/5), true, p.text)
		cell.Min.Y = title.Max.Y
		if t.Icon != "" {
			r.tessDayGlyph(cell, d, p, card)
		}
	}
}

// The first forecast can start tomorrow. Keep the supplied weekday
// with its range so the report cannot look like today's high and low.
func tessForecastRange(d tessera.Day) string {
	line := tessMeasure(d.High, true, "°") + "/" + tessMeasure(d.Low, true, "°")
	if d.Name != "" {
		line = d.Name + " " + line
	}
	return line
}
