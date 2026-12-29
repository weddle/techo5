//go:build !dot && !spot

package display

import (
	"image"
	"math"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func (c *tessInfo) weatherCard() {
	t := c.p.Tile
	w := t.Weather
	t.Hourly = len(w.Hours) > 0 && (len(w.Daily) == 0 || c.p.Mode == "hours")
	t.Days = w.Daily
	var keys []infoKey
	if len(w.Hours) > 0 && len(w.Daily) > 0 {
		keys = []infoKey{{"panel-weather-days", "calendar-today", tr("ui_days"), !t.Hourly}, {"panel-weather-hours", "clock-outline", tr("ui_hour"), t.Hourly}}
		if min(c.h/9, c.w/6) < 52 {
			keys[0].text, keys[1].text = "", ""
		}
	}
	b := c.header(t.Name, keys...)
	// Reuse TECHO5's painted weather symbols with this framebuffer only.
	// The native weather page, service, units and location are unrelated.
	icons := &renderer{paint: paint{dst: c.dst, sNum: c.sNum, sDen: c.sDen}}
	// Wide cards keep the trend in columns. On a tall, narrow panel,
	// let the same pager use the available height instead of splitting a
	// two-day report into two-hour pages.
	vertical := b.Dx() < 520 && b.Dy() >= 390
	limit := 7
	if t.Hourly {
		t.Days, limit = w.Hours, 12
	}
	per := min(limit, max(1, b.Dx()/72))
	if vertical {
		per = min(limit, max(1, (b.Dy()-210)/48))
	}
	body, lo, hi := c.pager(b, len(t.Days), per)
	now := body
	if len(t.Days) > 0 {
		height := max(48, min(200, body.Dy()/5))
		if len(w.Readings) > 0 && body.Dx() < 680 && body.Dy() >= 280 {
			height = max(height, 148)
		}
		now.Max.Y = now.Min.Y + height
		body.Min.Y = now.Max.Y + c.gap
	}
	c.card(now, c.pal.rad, c.pal.card)
	c.currentWeather(icons, now.Inset(min(c.gap, now.Dy()/12)), t)
	if len(t.Days) == 0 {
		return
	}
	c.card(body, c.pal.rad, c.pal.card)
	body = body.Inset(min(c.gap, body.Dy()/14))
	t.Days = t.Days[lo:hi]
	if vertical {
		c.tessForecastRows(body, t, c.pal, c.pal.card)
		return
	}
	if body.Dy() < 175 || len(t.Days) < 2 {
		c.tessForecastColumns(body, t, c.pal, c.pal.card)
		return
	}
	c.weatherTrend(icons, body, t)
}

func (c *tessInfo) currentWeather(icons *renderer, b image.Rectangle, t tessera.Placed) {
	temp, cond, split := strings.Cut(t.Value, " · ")
	if !split {
		temp, cond = "", t.Value
	}
	values := t.Weather.Readings
	main := b
	// Optional observations share a strip below on portrait screens.
	if len(values) > 0 {
		grid := b
		if b.Dy() >= 100 && b.Dx() < 680 || b.Dy() >= b.Dx()/3 {
			main.Max.Y = b.Min.Y + max(40, b.Dy()/2)
			grid.Min.Y = main.Max.Y
		} else {
			main.Max.X = b.Min.X + min(b.Dx(), max(220, b.Dx()*2/5))
			grid.Min.X = main.Max.X
		}
		cols := min(len(values), grid.Dx()/102)
		if cols > 0 {
			rows := min(max(1, grid.Dy()/21), (len(values)+cols-1)/cols)
			cols = (min(rows*cols, len(values)) + rows - 1) / rows
			for j, m := range values[:min(len(values), cols*rows)] {
				col, row := j%cols, j/cols
				cell := image.Rect(grid.Min.X+grid.Dx()*col/cols, grid.Min.Y+grid.Dy()*row/rows, grid.Min.X+grid.Dx()*(col+1)/cols, grid.Min.Y+grid.Dy()*(row+1)/rows)
				mark := cell
				mark.Max.X = mark.Min.X + min(54, cell.Dx()/3)
				c.tessKeyIcon(m.Icon, mark, min(36, mark.Dx()*3/4, mark.Dy()*3/4), c.pal.sub)
				cell.Min.X = mark.Max.X
				c.tessLabel(cell, m.Value, min(30, cell.Dy()*3/5), false, c.pal.text, false)
			}
		}
	}
	// Center a current-only report rather than drawing an empty forecast.
	if len(t.Days) == 0 && main.Dx() > main.Dy() {
		main.Min.X += main.Dx() / 10
	}
	if t.Icon != "" && t.State != "" {
		icon := main
		icon.Max.X = icon.Min.X + min(148, icon.Dx()/5, icon.Dy())
		icons.weatherIcon(t.State, (icon.Min.X+icon.Max.X)/2, (icon.Min.Y+icon.Max.Y)/2, icon.Dx()*4/5)
		main.Min.X = icon.Max.X
	}
	if temp != "" {
		at := main
		at.Max.X = at.Min.X + min(320, main.Dx()/2, main.Dy()*5/2)
		c.tessLine(at, temp, min(104, at.Dy()*3/4), false, c.pal.text)
		main.Min.X = at.Max.X + c.gap/2
	}
	if daily := t.Weather.Daily; len(daily) > 0 && daily[0].HasHigh && daily[0].HasLow && main.Dy() >= 38 {
		line := tessForecastRange(daily[0])
		c.tessLabel(tessBand(main, 54, 100), line, min(36, main.Dy()/3, main.Dx()/7), false, c.pal.sub, false)
		main = tessBand(main, 0, 54)
	}
	c.tessLabel(main, cond, min(46, main.Dy()*2/3), true, c.pal.text, false)
}

// Plot only values present in the wire report. Highs and lows are separate
// series: a missing hour is a gap, not a zero or an interpolated reading.
func (c *tessInfo) weatherTrend(icons *renderer, b image.Rectangle, t tessera.Placed) {
	b = c.tessRainStrip(b, t, c.pal, c.pal.card)
	low, chance := false, false
	mn, mx := math.Inf(1), math.Inf(-1)
	for _, d := range t.Days {
		low, chance = low || d.HasLow, chance || d.HasChance
		if d.HasHigh {
			mn, mx = min(mn, d.High), max(mx, d.High)
		}
		if d.HasLow {
			mn, mx = min(mn, d.Low), max(mx, d.Low)
		}
	}
	p := c.pal
	cool := tessLegible(rainInk(), p.card, p)
	line := lerp(p.card, p.sub, .24)
	n := len(t.Days)
	end := 100
	if chance {
		end -= 12
	}
	if low {
		end -= 12
	}
	y := tessBand(b, 0, 38).Max.Y
	c.fillRect(image.Rect(b.Min.X, y, b.Max.X, y+1), line)
	for j, d := range t.Days {
		cell := image.Rect(b.Min.X+b.Dx()*j/n, b.Min.Y, b.Min.X+b.Dx()*(j+1)/n, b.Max.Y)
		if j != 0 {
			c.fillRect(image.Rect(cell.Min.X, y, cell.Min.X+1, cell.Max.Y), line)
		}
		name := tessBand(cell, 0, 16)
		c.tessHourOrDay(name, d, t, min(38, name.Dy()*2/3), p.text)
		if t.Icon != "" && d.Condition != "" {
			icon := tessBand(cell, 16, 37)
			icons.weatherIcon(d.Condition, (icon.Min.X+icon.Max.X)/2, (icon.Min.Y+icon.Max.Y)/2, min(98, icon.Dy()*4/5, icon.Dx()*4/5))
		}
		c.tessLine(tessBand(cell, 38, 54), tessMeasure(d.High, d.HasHigh, "°"), min(52, cell.Dy()/6), true, p.text)
		if low {
			c.tessLine(tessBand(cell, end, end+12), tessMeasure(d.Low, d.HasLow, "°"), min(38, cell.Dy()/9), false, p.sub)
		}
		if chance {
			c.tessLine(tessBand(cell, 88, 100), tessMeasure(d.Chance, d.HasChance, t.Numbers.PercentSign()), min(30, cell.Dy()/10), false, cool)
		}
	}
	graph := tessBand(b, 57, end-3)
	if graph.Empty() {
		return
	}
	for _, bottom := range []bool{true, false} {
		last := image.Point{}
		valid := false
		for j, d := range t.Days {
			v, ok := d.High, d.HasHigh
			if bottom {
				v, ok = d.Low, d.HasLow
			}
			if !ok {
				valid = false
				continue
			}
			f := .5
			if mx > mn {
				f = tessFrac(v, mn, mx)
			}
			pt := image.Pt(b.Min.X+b.Dx()*(2*j+1)/(2*n), graph.Max.Y-int(math.Round(f*float64(graph.Dy()))))
			ink := cool
			if !bottom {
				ink = lerp(cool, tessLegible(sunInk(), p.card, p), f)
			}
			if valid && (!t.Hourly || tessConsecutiveHours(t.Days[j-1], d)) {
				c.aaLine(float64(last.X), float64(last.Y), float64(pt.X), float64(pt.Y), float64(max(2, c.gap/5)), ink)
			}
			c.aaDisc(float64(pt.X), float64(pt.Y), float64(max(2, c.gap/4)), ink)
			last, valid = pt, true
		}
	}
}
