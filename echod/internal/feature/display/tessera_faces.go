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
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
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
		var zones []dashTile
		var task func(image.Rectangle, string)
		if grant, add, tick := t.TaskAccess(); add || tick {
			task = func(at image.Rectangle, id string) {
				zones = append(zones, dashTile{r: at, entity: t.Entity, tess: t.I + 1, ctl: id, tessGrant: grant})
			}
		}
		r.tessDocument(b, t, p, now, -1, task)
		return zones, true
	case "sky":
		r.tessSky(box, t, p, now)
	case "screen.clock", "screen.nightstand":
		return r.tessClock(b, t, p, card, now), true
	case "meter":
		r.tessMeter(b, t, p, card)
	case "agenda":
		r.tessAgenda(b, t, p, now)
	case "sun":
		// Standard and narrow Sun tiles keep their normal icon and subtitle.
		rise, set := f.SunTimes(t.Clock24h)
		if f.Style != "sunpath" || t.Cols < 2 || rise == "" || set == "" || t.State == "unknown" {
			return nil, false
		}
		r.tessSun(b, t, p, now)
	case "timer":
		// Use the standard body when the user chose inline controls.
		if len(t.Controls) > 0 {
			return nil, false
		}
		left, s := tessCountdown(f, now)
		r.tessLine(tessBand(b, 0, 30), t.Name, r.s(25), false, p.sub)
		r.tessLine(tessBand(b, 29, 82), s, r.s(72), true, p.text)
		ink := p.accent
		if t.State == "paused" {
			ink = p.sub
		}
		if f.Duration > 0 {
			bar := tessBand(b, 87, 94)
			w := int(float64(b.Dx()) * tessFrac(float64(left), 0, float64(f.Duration)))
			r.roundFill(bar, float64(bar.Dy())/2, lerp(card, ink, .25), lerp(card, ink, .25))
			if w > 0 {
				bar.Max.X = bar.Min.X + w
				r.roundFill(bar, float64(min(w, bar.Dy()))/2, ink, ink)
			}
		}
		if t.State == "paused" {
			r.mdiIconIn("pause", image.Rect(b.Min.X, b.Min.Y, b.Min.X+b.Dy()/5, b.Min.Y+b.Dy()/5), 16, p.sub)
		}
	case "screen.energy":
		r.tessEnergy(b, t, p, card)
	case "screen.energy_today", "screen.solar_today":
		r.tessEnergyDay(b, t, p, card)
	case "watch":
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

func (r *paint) tessClock(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, now time.Time) []dashTile {
	f := t.Face
	clock := b
	var zones []dashTile
	if f.Kind == "screen.nightstand" {
		hasKeys := false
		for _, k := range f.Keys {
			hasKeys = hasKeys || k != nil
		}
		if hasKeys {
			clock = tessBand(b, 0, 67)
			area := tessBand(b, 70, 99)
			for i, key := range f.Keys {
				if key == nil {
					continue
				}
				a := image.Rect(area.Min.X+i*area.Dx()/3, area.Min.Y, area.Min.X+(i+1)*area.Dx()/3, area.Max.Y).Inset(r.s(4))
				bg := lerp(card, p.sub, .12)
				if key.On {
					bg = lerp(card, p.active, .27)
				}
				if key.Confirm {
					bg = lerp(card, swatches["red"], .44)
				}
				r.roundFill(a, float64(min(a.Dy(), a.Dx()))/5, bg, bg)
				tint := p.text
				if key.Gone {
					tint = p.sub
				}
				top := a
				if !key.Bare || key.Confirm {
					top = tessBand(a, 0, 60)
					name := key.Name
					if key.Confirm {
						name = confirmLabel(key.Entity)
					}
					r.tessLine(tessBand(a, 56, 94), name, r.s(21), false, tint)
				}
				switch {
				case key.Confirm:
					r.mdiIconIn("alert-outline", top, 26, tint)
				case key.Reading:
					r.tessLine(top, key.Value, r.s(36), true, tint)
				default:
					r.mdiIconIn(key.Icon, top, 32, tint)
				}
				zones = append(zones, tessZone(a, *key, ""))
			}
		}
	}
	if r.tessLibrary(clock, t, p, card, now) {
		return zones
	}
	switch f.Style {
	case "dial":
		dial := min(clock.Dx(), clock.Dy())
		r.wcDial(float64(clock.Min.X+clock.Dx()/2), float64(clock.Min.Y+clock.Dy()/2), dial, true, f.Seconds, now, p, card)
	default:
		digits := clock
		text, suffix, _ := strings.Cut(tessTime(now, t.Clock24h), " ")
		if clock.Dy() >= 100 || f.Kind == "screen.nightstand" {
			digits = tessBand(clock, 3, 73)
			date := locale.ShortDate(now, screenLang())
			if f.Style == "flip" && suffix != "" {
				date = suffix + " · " + date
			}
			r.tessLine(tessBand(clock, 73, 98), date, r.s(28), false, p.sub)
		} else if f.Style == "flip" && suffix != "" {
			digits = tessBand(clock, 0, 73)
			r.tessLine(tessBand(clock, 73, 100), suffix, r.s(22), false, p.sub)
		}
		if f.Style == "flip" {
			left, right, _ := strings.Cut(text, ":")
			size := min(256, (digits.Dx()/2-8)*4/5)
			for i, part := range []string{left, right} {
				cell := image.Rect(digits.Min.X+digits.Dx()*i/2, digits.Min.Y, digits.Min.X+digits.Dx()*(i+1)/2, digits.Max.Y).Inset(max(2, r.s(2)))
				fill := lerp(card, p.sub, .18)
				r.roundFill(cell, float64(min(cell.Dy(), cell.Dx()))/9, fill, fill)
				r.tessLine(cell.Inset(3), part, size, true, p.text)
				y := cell.Min.Y + cell.Dy()/2
				r.aaLine(float64(cell.Min.X), float64(y), float64(cell.Max.X), float64(y), 1.5, card)
			}
		} else {
			if suffix != "" {
				text += " " + suffix
			}
			r.tessLine(digits, text, 320, true, p.text)
		}
	}
	return zones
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
			labels := a.Dy() >= 30
			if labels {
				left, right := tessBand(b, 84, 100), tessBand(b, 84, 100)
				left.Max.X = left.Min.X + left.Dx()/3
				right.Min.X = right.Max.X - right.Dx()/3
				r.tessLine(left, strconv.FormatFloat(m.Min, 'f', -1, 64), r.s(17), false, p.sub)
				r.tessLine(right, strconv.FormatFloat(m.Max, 'f', -1, 64), r.s(17), false, p.sub)
				a = tessBand(b, 68, 83)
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

// A timer, calendar and sun tile have no separate clock. They are recomputed
// on the same cadence as the dashboard clock.
func (r *paint) tessAgenda(b image.Rectangle, t tessera.Placed, p dashPal, now time.Time) {
	a := t.Face.Agenda
	from := func(n int) time.Time {
		return time.Date(a.Year, time.Month(a.Month), a.Day, n/60, n%60, 0, 0, now.Location())
	}
	head := tessBand(b, 0, 25)
	r.tessLine(head, t.Name, r.s(23), true, p.accent)
	var upcoming []tessera.Event
	for _, e := range a.Events {
		if from(e.End).After(now) {
			upcoming = append(upcoming, e)
		}
	}
	if len(upcoming) == 0 {
		r.tessLine(tessBand(b, 32, 82), tr("ui_nothing_on_this_day"), r.s(23), false, p.sub)
		return
	}
	n := min(len(upcoming), max(1, min(6, b.Dy()/max(54, r.s(67)))))
	more := len(upcoming) - n + a.More
	rows := tessBand(b, 26, 100)
	if more > 0 && b.Dy() > r.s(90) {
		rows = tessBand(b, 25, 84)
		r.tessLine(tessBand(b, 84, 100), fmt.Sprintf("+%d", more), r.s(16), false, p.sub)
	}
	for i := range n {
		e := upcoming[i]
		at := from(e.Start)
		label := tessTime(at, t.Clock24h)
		if e.AllDay {
			label = locale.ShortDate(at, screenLang())
		} else if at.YearDay() != now.YearDay() || at.Year() != now.Year() {
			label = locale.ShortDate(at, screenLang()) + " · " + label
		}
		title := e.Title
		if e.Private || title == "" {
			title = "•••"
		}
		row := tessBand(rows, i*100/n, (i+1)*100/n)
		r.tessLine(tessBand(row, 0, 43), label, r.s(20), false, p.sub)
		r.tessLine(tessBand(row, 39, 99), title, r.s(29), true, p.text)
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

// A compact live power diagram. Keep grid import and export and battery
// charge and discharge separate, as sent by Screen Manager.
func (r *paint) tessEnergy(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	q := t.Face.Power
	r.tessLine(tessBand(b, 0, 23), t.Name, r.s(25), false, p.sub)
	if q == nil {
		r.tessLine(tessBand(b, 30, 85), tr("tessera_unavailable"), r.s(24), false, p.sub)
		return
	}
	r.tessLine(tessBand(b, 22, 56), tessWatts(q.Watts[5]), r.s(62), true, p.text)
	type item struct {
		icon     string
		watts    float64
		charging bool
	}
	var sources []item
	if q.Sources&1 != 0 {
		sources = append(sources, item{"solar-power", q.Watts[0], false})
	}
	if q.Sources&2 != 0 {
		if q.Watts[1] > 0 || q.Watts[2] == 0 {
			sources = append(sources, item{"transmission-tower", q.Watts[1], false})
		}
		if q.Watts[2] > 0 {
			sources = append(sources, item{"transmission-tower", q.Watts[2], true})
		}
	}
	if q.Sources&4 != 0 {
		if q.Watts[3] > 0 || q.Watts[4] == 0 {
			sources = append(sources, item{"battery", q.Watts[3], false})
		}
		if q.Watts[4] > 0 {
			sources = append(sources, item{"battery-charging", q.Watts[4], true})
		}
	}
	for i, s := range sources {
		a := tessBand(b, 58, 99)
		a.Min.X = b.Min.X + b.Dx()*i/len(sources)
		a.Max.X = b.Min.X + b.Dx()*(i+1)/len(sources)
		c := p.accent
		arrow := "↑ "
		if s.charging {
			c = swatches["green"]
			arrow = "↓ "
		}
		c = tessLegible(c, card, p)
		if a.Dy() > 30 && a.Dx() > 28 {
			r.mdiIconIn(s.icon, tessBand(a, 0, 45), max(12, min(38, r.unscale(a.Dy()*2/5))), c)
			a = tessBand(a, 44, 100)
		}
		if a.Dx() < 76 {
			arrow = ""
		}
		a.Min.X += 3
		a.Max.X -= 3
		if a.Dx() < 38 {
			continue
		}
		r.tessLine(a, arrow+tessWatts(s.watts), r.s(23), true, c)
	}
}

func (r *paint) tessEnergyDay(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	q := t.Face.Energy
	r.tessLine(tessBand(b, 0, 25), t.Name, r.s(23), false, p.sub)
	if q == nil || q.Total == nil {
		r.tessLine(tessBand(b, 30, 82), tr("tessera_unavailable"), r.s(24), false, p.sub)
		return
	}
	r.tessLine(tessBand(b, 23, 57), fmt.Sprintf("%.2f kWh", *q.Total), r.s(48), true, p.text)
	var sum [25]float64
	n := 0
	for _, layer := range q.Series {
		n = max(n, min(len(sum), len(layer)))
		for i, v := range layer[:min(len(layer), len(sum))] {
			if v != nil && *v > 0 && *v < 1e9 {
				sum[i] += *v
			}
		}
	}
	highest := 0.
	for _, s := range sum {
		highest = max(highest, s)
	}
	a := tessBand(b, 62, 97)
	if n == 0 || highest == 0 {
		return
	}
	for i := 0; i < n; i++ {
		h := int(sum[i] / highest * float64(a.Dy()))
		col := p.accent
		if h == 0 {
			h = 1
			col = lerp(card, p.sub, .4)
		}
		cell := image.Rect(a.Min.X+a.Dx()*i/n, a.Max.Y-h, a.Min.X+a.Dx()*(i+1)/n-1, a.Max.Y)
		if cell.Dx() > 0 {
			r.roundFill(cell, 1, col, col)
		}
	}
}
