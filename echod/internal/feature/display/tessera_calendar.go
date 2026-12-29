//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// Event offsets are local clock readings, not elapsed minutes from a UTC
// instant. Use an unzoned calendar for arithmetic even across DST changes.
type tessCalendar struct {
	*tessInfo
	a                  *tessera.Agenda
	day, today, minute int
	base               time.Time
}

func (c *tessInfo) calendarCard(now time.Time) {
	a := c.p.Tile.Face.Agenda
	if a.Offline {
		c.tessLine(c.header(c.p.Tile.Name), tr("tessera_unavailable"), 32, true, c.pal.sub)
		return
	}
	base := time.Date(a.Year, time.Month(a.Month), a.Day, 0, 0, 0, 0, time.UTC)
	g := tessCalendar{tessInfo: c, a: a, base: base, today: daysBetween(base, now), minute: now.Hour()*60 + now.Minute()}
	pos := c.p.Calendar
	if pos.Selected {
		g.day = pos.Day
	} else if g.today >= a.First && g.today <= a.Last {
		g.day = g.today
	}
	g.day = max(a.First, min(a.Last, g.day))
	mode := c.p.Mode
	switch mode {
	case "day", "week", "month", "up_next":
	default:
		mode = "day"
		if c.w >= 680 && c.h >= 360 {
			mode = "week"
		}
	}
	if pos.Menu {
		g.views(c.header(c.p.Tile.Name), mode)
		return
	}
	if pos.Event != "" {
		b := c.header(c.p.Tile.Name)
		for i, e := range a.Events {
			if !g.hidden(e) && a.EventKey(i) == pos.Event {
				switch {
				case pos.Detail != nil:
					e = *pos.Detail
				case pos.Loading:
					e.Note = tr("ui_loading")
				case pos.Missing:
					e.Note = tr("tessera_unavailable")
				}
				g.details(b, e)
				return
			}
		}
		// Never retarget a tap after a feed update.
		c.tessLine(b, tr("tessera_unavailable"), 28, false, c.pal.sub)
		return
	}
	button := infoKey{"panel-cal-menu", "chevron-down", calendarModeName(mode), false}
	b := c.header(c.p.Tile.Name, button, infoKey{"panel-cal-today", "calendar-today", locale.Today(screenLang()), false})
	if mode == "up_next" {
		g.list(b, true)
		return
	}
	b = g.navigation(b, mode)
	switch mode {
	case "month":
		g.month(b)
	case "week":
		g.week(b)
	default:
		if b.Dy() >= 190 {
			head := b
			head.Max.Y = b.Min.Y + min(80, b.Dy()/6)
			g.dayStrip(head, g.weekStart())
			b.Min.Y = head.Max.Y + c.gap
		}
		if b.Dx() < 360 || b.Dy() < 195 || g.a.Incomplete || g.a.More > 0 || !g.timeGrid(b, g.day, 1) {
			g.list(b, false)
		}
	}
}

func calendarModeName(mode string) string {
	switch mode {
	case "day":
		return tr("day")
	case "week":
		return tr("week")
	case "month":
		return tr("month")
	default:
		return locale.Upcoming(screenLang())
	}
}

func (g *tessCalendar) views(b image.Rectangle, mode string) {
	keys := []infoKey{}
	for _, id := range []string{"up_next", "day", "week", "month"} {
		keys = append(keys, infoKey{id: "panel-cal-" + id, text: calendarModeName(id), active: id == mode})
	}
	if len(g.a.Sources) > 1 {
		for n, src := range g.a.Sources {
			visible := g.p.Calendar.Hidden&(1<<n) == 0
			icon := "checkbox-blank-outline"
			if visible {
				icon = "checkbox-marked"
			}
			keys = append(keys, infoKey{id: "panel-cal-source:" + strconv.Itoa(n), text: src.Name, icon: icon})
		}
	}
	rows := (len(keys) + 1) / 2
	h := min(82, (b.Dy()+g.gap)/rows-g.gap, b.Dx()/5)
	w := min(404, (b.Dx()-g.gap)/2)
	x, y := (g.w-2*w-g.gap)/2, b.Min.Y+(b.Dy()-(h+g.gap)*rows+g.gap)/2
	for i, k := range keys {
		at := image.Pt(x+i%2*(w+g.gap), y+i/2*(h+g.gap))
		g.button(image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}, k)
	}
}

func (g *tessCalendar) date(day int) time.Time { return g.base.AddDate(0, 0, day) }
func (g *tessCalendar) when(m int) time.Time   { return g.base.Add(time.Duration(m) * time.Minute) }
func (g *tessCalendar) weekStart() int {
	if g.a.Settings.WeekStart == "monday" {
		return g.day - (int(g.date(g.day).Weekday())+6)%7
	}
	return g.day
}

func (g *tessCalendar) navigation(b image.Rectangle, mode string) image.Rectangle {
	chosen := g.date(g.day)
	label := locale.LongDate(chosen, screenLang())
	prev, next := g.day-1, g.day+1
	switch mode {
	case "week":
		d := g.weekStart()
		label = locale.ShortMonthDay(g.date(d), screenLang()) + " – " + locale.ShortMonthDay(g.date(d+6), screenLang())
		prev, next = d-7, d+7
		if d > g.a.First {
			prev = max(prev, g.a.First)
		}
	case "month":
		label = locale.MonthYear(chosen, screenLang())
		first := chosen.AddDate(0, 0, 1-chosen.Day())
		prev, next = daysBetween(g.base, first)-1, daysBetween(g.base, first.AddDate(0, 1, 0))
	}
	line := b
	line.Max.Y = line.Min.Y + max(27, min(60, g.h/15))
	w := min(line.Dy()*2, b.Dx()/5)
	if prev >= g.a.First {
		g.button(image.Rect(line.Min.X, line.Min.Y, line.Min.X+w, line.Max.Y), infoKey{id: fmt.Sprint("panel-cal-at:", prev), icon: "chevron-left"})
	}
	if next <= g.a.Last {
		g.button(image.Rect(line.Max.X-w, line.Min.Y, line.Max.X, line.Max.Y), infoKey{id: fmt.Sprint("panel-cal-at:", next), icon: "chevron-right"})
	}
	b.Min.Y = line.Max.Y + g.gap
	line.Min.X += w
	line.Max.X -= w
	g.tessLine(line, label, min(32, line.Dy()*2/3), true, g.pal.text)
	return b
}

func (g *tessCalendar) hidden(e tessera.Event) bool { return g.p.Calendar.Hidden&(1<<e.Source) != 0 }
func (g *tessCalendar) source(index int) color.RGBA {
	if index < len(g.a.Sources) {
		if c := g.a.Sources[index].Color; c.A != 0 {
			return tessLegible(c, g.pal.card, g.pal)
		}
	}
	return g.pal.accent
}
func (g *tessCalendar) times(e tessera.Event) string {
	if e.AllDay {
		return locale.AllDay(screenLang())
	}
	start, end := g.when(e.Start), g.when(e.End)
	left, right := tessTime(start, g.p.Tile.Clock24h), tessTime(end, g.p.Tile.Clock24h)
	if !sameDay(start, end) {
		left = locale.ShortWeekday(start, screenLang()) + " " + left
		right = locale.ShortWeekday(end, screenLang()) + " " + right
	}
	return left + " – " + right
}
func (g *tessCalendar) entry(i int, b image.Rectangle) {
	e := g.a.Events[i]
	ink := g.source(e.Source)
	bg := lerp(g.pal.card, ink, .2)
	g.roundFill(b, float64(min(11, b.Dy()/5)), bg, bg)
	g.fillRect(image.Rect(b.Min.X, b.Min.Y, b.Min.X+min(5, b.Dx()/12), b.Max.Y), ink)
	if id := g.a.EventKey(i); id != "" {
		g.hit(b, id)
	}
	margin := min(g.gap, b.Dx()/13)
	b.Min.X += margin + 2
	b.Max.X -= margin
	if !e.AllDay && b.Dy() >= 46 && b.Dx() >= 110 {
		g.tessLabel(tessBand(b, 50, 98), g.times(e), min(24, b.Dy()*2/5), false, tessLegible(ink, bg, g.pal), false)
		b = tessBand(b, 2, 50)
	} else if !e.AllDay && b.Dx() >= 240 {
		// A short block still needs exact times, especially when its
		// minimum touch height is longer than the appointment.
		clock := b
		clock.Min.X = b.Max.X - min(260, b.Dx()/2)
		g.tessLine(clock, g.times(e), min(20, b.Dy()*2/3), false, tessLegible(ink, bg, g.pal))
		b.Max.X = clock.Min.X - g.gap
	}
	// Keep complete words together. Fall back to one abbreviated line
	// if an individual word is wider than the appointment.
	title := calendarTitle(&e)
	if b.Dy() >= 38 && b.Dx() >= 42 && strings.Contains(title, " ") {
		for _, size := range []int{22, 20, 18, 16, 14} {
			face := g.textFacePx(true, size)
			if face == nil {
				continue
			}
			m := face.Metrics()
			h := m.Ascent.Ceil() + m.Descent.Ceil()
			if 2*h > b.Dy() {
				continue
			}
			if lines := g.wrap(face, title, b.Dx()); len(lines) == 2 && lines[0]+" "+lines[1] == title && g.width(face, lines[0]) <= b.Dx() && g.width(face, lines[1]) <= b.Dx() {
				y := b.Min.Y + (b.Dy()-2*h)/2 + m.Ascent.Ceil()
				for n, line := range lines {
					g.text(face, line, b.Min.X, y+n*h, g.pal.text)
				}
				return
			}
		}
	}
	g.tessLabel(b, title, min(24, b.Dy()*3/4), true, g.pal.text, false)
}

func (g *tessCalendar) list(b image.Rectangle, next bool) {
	var events []int
	if next {
		// Order the visible rows without disturbing their detail keys.
		events = slices.DeleteFunc(g.agendaRows(g.today, false), func(i int) bool { return g.hidden(g.a.Events[i]) })
	} else {
		for i, e := range g.a.Events {
			if !g.hidden(e) && e.Start < (g.day+1)*1440 && e.End > g.day*1440 {
				events = append(events, i)
			}
		}
	}
	if g.a.More > 0 {
		h := min(38, max(18, b.Dy()/12))
		g.tessLine(image.Rect(b.Min.X, b.Max.Y-h, b.Max.X, b.Max.Y), fmt.Sprintf("+%d", g.a.More), h*2/3, false, g.pal.sub)
		b.Max.Y -= h
	}
	if len(events) == 0 {
		s := tr("ui_nothing_on_this_day")
		if next {
			s = locale.NothingSoon(screenLang())
		}
		if g.a.Incomplete || next && (g.today < g.a.First || g.today > g.a.Last) {
			s = tr("tessera_unavailable")
		}
		if g.a.More > 0 || g.p.Calendar.Hidden != 0 {
			s = "—"
		}
		g.tessLine(b, s, 30, false, g.pal.sub)
		return
	}
	// Reserve the same page capacity throughout the list so that the
	// larger first appointment never shifts rows between pages.
	lead := next && b.Dx() >= 360 && b.Dy() >= 230
	per := max(1, b.Dy()/78)
	if lead {
		per = 1 + (b.Dy()-110)/78
	}
	b, lo, hi := g.pager(b, len(events), per)
	if lead && lo == 0 {
		i := events[0]
		at := b
		room := b.Dy() - (hi-1)*(48+g.gap)
		at.Max.Y = at.Min.Y + min(228, room, max(120, b.Dy()*2/5))
		g.agendaEntry(at, g.a.Events[i], false, true)
		if id := g.a.EventKey(i); id != "" {
			g.hit(at, id)
		}
		lo++
		if lo == hi {
			return
		}
		b.Min.Y = at.Max.Y + g.gap
	}
	h := min(124, (b.Dy()+g.gap)/(hi-lo)-g.gap)
	for n, i := range events[lo:hi] {
		y := b.Min.Y + n*(h+g.gap)
		at := image.Rect(b.Min.X, y, b.Max.X, y+h)
		if next {
			label := at
			label.Max.X = label.Min.X + min(236, label.Dx()/4)
			start := g.when(g.a.Events[i].Start)
			date := locale.ShortDate(start, screenLang())
			if label.Dx() < 96 {
				date = locale.ShortMonthDay(start, screenLang())
			}
			g.tessLine(label, date, min(26, h/3), false, g.pal.sub)
			at.Min.X = label.Max.X + g.gap
		}
		g.entry(i, at)
	}
}

func (g *tessCalendar) details(b image.Rectangle, e tessera.Event) {
	if e.Private {
		return
	}
	date := locale.LongDate(g.when(e.Start), screenLang())
	if last := g.when(e.End - 1); !sameDay(last, g.when(e.Start)) {
		date += " – " + locale.ShortDate(last, screenLang())
	}
	lines := []string{calendarTitle(&e), date + " · " + g.times(e)}
	if e.Source < len(g.a.Sources) {
		lines = append(lines, g.a.Sources[e.Source].Name)
	}
	lines = append(lines, e.Location, e.Note)
	px := max(15, min(30, min(g.w, g.h)/20))
	face := g.textFacePx(false, px)
	var words []string
	for _, line := range lines {
		if line == "" {
			continue
		}
		words = append(words, g.wrapLines(face, line, b.Dx()-4*g.gap)...)
	}
	b, lo, hi := g.pager(b, len(words), max(1, (b.Dy()-max(40, g.h/12))/(2*px)))
	g.card(b, g.pal.rad, g.pal.card)
	b = b.Inset(g.gap)
	for i, line := range words[lo:hi] {
		row := image.Rect(b.Min.X, b.Min.Y+i*2*px, b.Max.X, b.Min.Y+(i+1)*2*px)
		ink := g.pal.text
		if lo+i == 0 {
			ink = g.source(e.Source)
		}
		g.tessLabel(row, line, px, lo+i == 0, ink, false)
	}
}
