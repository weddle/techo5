//go:build !dot && !spot

package display

import (
	"image"
	"math/bits"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

func (g *tessCalendar) dayCell(b image.Rectangle, day int, month, selectOnly bool) {
	loaded := day >= g.a.First && day <= g.a.Last
	ink := g.pal.text
	if !loaded {
		ink = g.pal.sub
	} else {
		action := "panel-cal-date:"
		if selectOnly {
			action = "panel-cal-at:"
		}
		g.hit(b, action+strconv.Itoa(day))
	}
	var mask uint8
	if j := day - g.a.GridOffset; j >= 0 && j < len(g.a.Grid) {
		mask = g.a.Grid[j] &^ g.p.Calendar.Hidden
	}
	var titles [3]int
	count := 0
	for i, e := range g.a.Events {
		if !g.hidden(e) && e.Start < (day+1)*1440 && e.End > day*1440 {
			mask |= 1 << e.Source
			if month && loaded && count < len(titles) {
				titles[count] = i
				count++
			}
		}
	}
	bg := g.pal.card
	if day == g.day && loaded {
		bg = lerp(bg, g.pal.accent, .17)
	}
	g.roundFill(b.Inset(1), float64(min(10, b.Dy()/5)), bg, bg)
	label := strconv.Itoa(g.date(day).Day())
	if !month && b.Dx() >= 88 {
		label = locale.DayAndNumber(g.date(day), screenLang())
	}
	line := b
	line.Max.Y -= min(12, b.Dy()/4)
	if count > 0 && b.Dy() >= 60 && b.Dx() >= 66 {
		// Keep a distinct date and the source dots. Longer lists are
		// available through the date, never through tiny title buttons.
		n := min(count, (line.Dy()-24)/18)
		end := line.Max.Y
		line.Max.Y = line.Min.Y + min(32, line.Dy()/2, line.Dy()-n*18)
		room := end - line.Max.Y
		for j, i := range titles[:n] {
			e := g.a.Events[i]
			title := image.Rect(b.Min.X+4, line.Max.Y+j*room/n, b.Max.X-4, line.Max.Y+(j+1)*room/n)
			g.tessLine(title, calendarTitle(&e), min(21, title.Dy()*3/4), false, tessLegible(g.source(e.Source), bg, g.pal))
		}
	}
	if day == g.today {
		ink = tessLegible(swatches["red"], bg, g.pal)
	}
	g.tessLine(line, label, min(30, line.Dy()*3/4), day == g.today, ink)
	n := bits.OnesCount8(mask)
	if n > 0 {
		step := min(10, (b.Dx()-2)/n, b.Dy()/4)
		x := (b.Min.X + b.Max.X - step*(n-1)) / 2
		for m := mask; m != 0; m &= m - 1 {
			g.aaDisc(float64(x), float64(b.Max.Y-min(6, b.Dy()/8)), float64(step)/3, g.source(bits.TrailingZeros8(m)))
			x += step
		}
	}
}

func (g *tessCalendar) dayStrip(b image.Rectangle, start int) {
	for i := range 7 {
		g.dayCell(image.Rect(b.Min.X+i*b.Dx()/7, b.Min.Y, b.Min.X+(i+1)*b.Dx()/7, b.Max.Y), start+i, false, false)
	}
}

func (g *tessCalendar) month(b image.Rectangle) {
	split := b.Dx() >= 955 && b.Dx() > b.Dy()*3/2
	if split {
		side := b
		side.Min.X = b.Max.X - b.Dx()/3
		b.Max.X = side.Min.X - g.gap
		label := side
		label.Max.Y = label.Min.Y + min(58, label.Dy()/5)
		g.tessLine(label, locale.LongDate(g.date(g.day), screenLang()), min(29, label.Dy()*2/3), true, g.pal.text)
		side.Min.Y = label.Max.Y + g.gap
		g.list(side, false)
	}
	d := g.date(g.day)
	first := d.AddDate(0, 0, 1-d.Day())
	// The feed's six-week source mask can extend beyond the displayed
	// month. Give space only to ISO weeks that include a day in it.
	leading := (int(first.Weekday()) + 6) % 7
	offset := daysBetween(g.base, first) - leading
	weeks := (leading + first.AddDate(0, 1, -1).Day() + 6) / 7
	if g.a.Settings.WeekNumbers {
		b.Min.X += min(54, b.Dx()/10)
	}
	title := min(50, max(0, b.Dy()-weeks*24), b.Dy()/10)
	if title >= 16 {
		for j := range 7 {
			cell := image.Rect(b.Min.X+j*b.Dx()/7, b.Min.Y, b.Min.X+(j+1)*b.Dx()/7, b.Min.Y+title)
			g.tessLine(cell, locale.ShortWeekday(g.date(offset+j), screenLang()), min(25, title*3/4), true, g.pal.sub)
		}
		b.Min.Y += title
	}
	for i := range weeks {
		y0, y1 := b.Min.Y+i*b.Dy()/weeks, b.Min.Y+(i+1)*b.Dy()/weeks
		if g.a.Settings.WeekNumbers {
			_, week := g.date(offset + i*7).ISOWeek()
			g.tessLine(image.Rect(g.gap, y0, b.Min.X, y1), strconv.Itoa(week), min(23, (y1-y0)/2), false, g.pal.sub)
		}
		for j := range 7 {
			cell := image.Rect(b.Min.X+j*b.Dx()/7, y0, b.Min.X+(j+1)*b.Dx()/7, y1)
			g.dayCell(cell, offset+i*7+j, true, split)
		}
	}
}

func (g *tessCalendar) week(b image.Rectangle) {
	start := g.weekStart()
	head := b
	head.Max.Y = b.Min.Y + min(68, max(30, b.Dy()/9))
	compact := b.Dx() < 550 || b.Dy() < 235
	if !compact {
		head.Min.X += min(80, b.Dx()/10)
	}
	g.dayStrip(head, start)
	b.Min.Y = head.Max.Y + g.gap
	if compact {
		g.list(b, false)
		return
	}
	g.timeGrid(b, start, 7)
}

// A week can defer crowded appointments to the individual day. The day
// itself must fit every appointment or use the paged list. Plan the blocks
// before painting or registering any controls, using only local row numbers.
func (g *tessCalendar) timeGrid(b image.Rectangle, start, days int) bool {
	single := days == 1
	var events []hass.Event
	var above [7][]int
	bands := 0
	first, last := 24, 0
	today := g.today >= start && g.today < start+days
	if today {
		first, last = max(0, g.minute/60-1), min(24, g.minute/60+2)
	}
	for i, e := range g.a.Events {
		if g.hidden(e) || e.End <= start*1440 || e.Start >= (start+days)*1440 {
			continue
		}
		if e.AllDay || e.End-e.Start >= 1440 {
			for j := range days {
				day := start + j
				if e.Start < (day+1)*1440 && e.End > day*1440 {
					above[j] = append(above[j], i)
					bands = max(bands, len(above[j]))
				}
			}
			continue
		}
		events = append(events, hass.Event{Calendar: strconv.Itoa(i), Start: g.when(e.Start), End: g.when(e.End)})
		if single {
			first = min(first, max(0, e.Start-start*1440)/60)
			last = max(last, (min(1440, e.End-start*1440)+59)/60)
			continue
		}
		if !sameDay(g.when(e.Start), g.when(e.End-1)) {
			// layoutDay clips both sides of a short overnight event.
			first, last = 0, 24
			continue
		}
		first = min(first, g.when(e.Start).Hour())
		last = max(last, g.when(e.End-1).Hour()+1)
	}
	axis := min(80, b.Dx()/10)
	hours := g.a.Settings.Hours
	if single {
		if len(events) == 0 || bands > 3 {
			return false
		}
		// The manager's fixed hours apply to Week. Day covers every
		// appointment. On today's page give spare hours to what comes next.
		hours = [2]int{}
		if today {
			last = min(24, max(last, first+agendaSpan))
		}
		axis = 80
	}
	first, last = agendaHours(first, last, hours)
	b.Min.X += axis
	band := b
	if bands > 0 {
		if !single {
			bands = min(bands, max(1, min(3, b.Dy()/125)))
		}
		band.Max.Y = band.Min.Y + bands*max(28, min(42, b.Dy()/14))
		b.Min.Y = band.Max.Y + g.gap
	}
	body := b
	body.Min.Y += 10
	body.Max.Y -= 5
	step := float64(body.Dy()) / float64(last-first)
	if single && step < 16 {
		return false
	}
	y := func(h float64) int { return body.Min.Y + int((h-float64(first))*step) }
	type slot struct {
		index int
		box   image.Rectangle
	}
	var slots []slot
	for j := range days {
		day := start + j
		if day < g.a.First || day > g.a.Last {
			continue
		}
		x0, x1 := b.Min.X+j*b.Dx()/days, b.Min.X+(j+1)*b.Dx()/days
		date := g.date(day)
		for _, e := range layoutDay(events, date, 27/step) {
			if single {
				// The shared layout expands very short appointments when
				// assigning columns. Keep their real start on the day axis.
				e.s0 = max(0, e.ev.Start.Sub(date).Hours())
				e.s1 = min(24, e.ev.End.Sub(date).Hours())
			}
			if e.s1 <= float64(first) || e.s0 >= float64(last) {
				continue
			}
			left, right := x0+e.col*(x1-x0)/e.cols, x0+(e.col+1)*(x1-x0)/e.cols
			top := max(body.Min.Y, y(e.s0))
			bottom := min(body.Max.Y, max(y(e.s1)-1, top+24))
			if single && (bottom-top < 24 || right-left < 160 || bottom-top < 46 && right-left < 285) {
				return false
			}
			if bottom-top < 24 || right-left < 28 {
				continue
			}
			i, _ := strconv.Atoi(e.ev.Calendar)
			slots = append(slots, slot{i, image.Rect(left+2, top, right-2, bottom)})
		}
	}
	if single && len(slots) != len(events) {
		return false
	}
	ink := lerp(g.pal.card, g.pal.sub, .19)
	g.fillRect(b, g.pal.card)
	stride := 1 + int(23/step)
	marker := today && g.minute >= first*60 && g.minute < last*60
	row := y(float64(g.minute) / 60)
	for h := first; h < last; h++ {
		at := y(float64(h))
		g.fillRect(image.Rect(b.Min.X, at, b.Max.X, at+1), ink)
		if (h-first)%stride == 0 && (!marker || at+24 <= row || row+24 <= at) {
			g.tessLine(image.Rect(b.Min.X-axis, at-12, b.Min.X-4, at+12), tessTime(g.when(60*h), g.p.Tile.Clock24h), 20, false, g.pal.sub)
		}
	}
	if marker {
		// Keep the time guide behind titles, including overlapping events.
		g.fillRect(image.Rect(b.Min.X, row, b.Max.X, row+1), tessLegible(swatches["red"], g.pal.card, g.pal))
	}
	for j := range days {
		day := start + j
		x0, x1 := b.Min.X+j*b.Dx()/days, b.Min.X+(j+1)*b.Dx()/days
		g.fillRect(image.Rect(x0, b.Min.Y, x0+1, b.Max.Y), ink)
		if day < g.a.First || day > g.a.Last {
			continue
		}
		for row := range min(bands, len(above[j])) {
			top := band.Min.Y + row*band.Dy()/bands
			slot := image.Rect(x0+1, top, x1-1, top+band.Dy()/bands-2)
			if row == bands-1 && len(above[j]) > bands {
				g.button(slot, infoKey{id: "panel-cal-date:" + strconv.Itoa(day), text: "+" + strconv.Itoa(len(above[j])-row)})
			} else {
				g.entry(above[j][row], slot)
			}
		}
	}
	if marker {
		x := b.Min.X + (g.today-start)*b.Dx()/days
		now := tessLegible(swatches["red"], g.pal.card, g.pal)
		g.aaDisc(float64(x+4), float64(row), 4, now)
		label := image.Rect(b.Min.X-axis, row-12, b.Min.X, row+12)
		g.roundFill(label, 10, now, now)
		g.tessLine(label, tessTime(g.when(g.minute), g.p.Tile.Clock24h), 18, true, g.pal.bg)
	}
	for _, block := range slots {
		g.entry(block.index, block.box)
	}
	return true
}

const agendaSpan = 11

// Fit a readable working day around the appointments and current time.
// Leave an explicitly configured range alone, including a full 24 hours.
func agendaHours(first, last int, hours [2]int) (int, int) {
	if hours[0] >= 0 && hours[1] <= 24 && hours[0] < hours[1] {
		return hours[0], hours[1]
	}
	if first >= last {
		return 8, 20
	}
	width := max(agendaSpan, last-first)
	first = max(0, min(24-width, first-(width-(last-first))/2))
	return first, first + width
}
