//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// The manager supplies wall minutes. Evaluate them in the frame's local
// calendar without adding elapsed hours across a daylight saving boundary.
type agendaFocus struct {
	minute        int
	current, next *tessera.Event
	active        int
	busyThrough   int
	known, soon   bool
}

func calendarFocus(a *tessera.Agenda, today, minute int) agendaFocus {
	f := agendaFocus{minute: today*1440 + minute}
	if a.Offline || today < a.First || today > a.Last {
		return f
	}
	f.known = !a.Incomplete
	for i := range a.Events {
		e := &a.Events[i]
		if e.AllDay || e.End <= f.minute {
			continue
		}
		if e.Start <= f.minute {
			f.active++
			if f.active == 1 || e.End > f.busyThrough {
				f.busyThrough = e.End
			}
			if f.current == nil || e.Start < f.current.Start {
				f.current = e
			}
		} else if f.next == nil || e.Start < f.next.Start {
			f.next = e
		}
	}
	if f.current != nil && f.next != nil && f.next.Start <= f.busyThrough {
		// The sign describes the room. Back-to-back bookings can keep it
		// busy longer than the appointment shown on the progress bar.
		upcoming := slices.Clone(a.Events)
		slices.SortFunc(upcoming, func(a, b tessera.Event) int { return a.Start - b.Start })
		for _, e := range upcoming {
			if e.Start > f.busyThrough {
				break
			}
			if !e.AllDay {
				f.busyThrough = max(f.busyThrough, e.End)
			}
		}
	}
	f.soon = f.known && f.current == nil && f.next != nil && a.Settings.Soon > 0 && f.next.Start-f.minute <= a.Settings.Soon
	return f
}

func (f agendaFocus) status() string {
	switch {
	case f.current != nil:
		return tr("tessera_calendar_busy")
	case !f.known:
		return tr("tessera_unavailable")
	case f.soon:
		return tr("tessera_calendar_soon")
	default:
		return tr("tessera_calendar_free")
	}
}

func (g *tessCalendar) shortWhen(m int) string {
	t := g.when(m)
	clock := tessTime(t, g.p.Tile.Clock24h)
	if sameDay(t, g.date(g.today)) {
		return clock
	}
	return locale.ShortDate(t, screenLang()) + " · " + clock
}

func calendarTitle(e *tessera.Event) string {
	if e == nil {
		return ""
	}
	if e.Private || e.Title == "" {
		return tr("tessera_calendar_busy")
	}
	return e.Title
}

// On small cells leave a stable title and one time or short countdown.
// Never promote an all-day birthday or a missing snapshot to busy or free.
func (g *tessCalendar) inlineFacts(f agendaFocus, compact bool) (string, string) {
	label, sub := f.status(), ""
	if e := f.current; e != nil {
		if g.a.Settings.Style == "" || g.a.Settings.Style == "events" {
			sub = fmt.Sprintf(tr("ui_cal_until_cap_s"), g.shortWhen(e.End))
			label = calendarTitle(e)
			if f.active > 1 {
				sub += "  +" + strconv.Itoa(f.active-1)
			}
		} else if f.known {
			sub = fmt.Sprintf(tr("ui_cal_until_cap_s"), g.shortWhen(f.busyThrough))
			if !compact && !e.Private && e.Title != "" {
				sub += " · " + e.Title
			}
		}
	} else if e := f.next; e != nil && f.known {
		if f.soon {
			sub = countdownText(g.when(f.minute), g.when(e.Start), g.when(e.End))
		} else {
			sub = tr("next") + " " + g.shortWhen(e.Start)
		}
		if !compact && !e.Private && e.Title != "" {
			sub += " · " + e.Title
		}
	}
	return label, sub
}

func (g *tessCalendar) progress(b image.Rectangle, e *tessera.Event, ink color.RGBA) {
	m := g.today*1440 + g.minute
	if b.Empty() || e == nil || e.AllDay || e.Start > m || e.End <= m {
		return
	}
	base := lerp(g.pal.card, ink, .18)
	g.roundFill(b, float64(b.Dy())/2, base, base)
	b.Max.X = b.Min.X + max(1, b.Dx()*(m-e.Start)/(e.End-e.Start))
	g.roundFill(b, float64(min(b.Dx(), b.Dy()))/2, ink, ink)
}

func (r *paint) tessAgenda(b image.Rectangle, t tessera.Placed, p dashPal, now time.Time) {
	if b.Empty() || t.Face == nil || t.Face.Agenda == nil {
		return
	}
	a := t.Face.Agenda
	if a.Offline {
		t.On, t.Value = false, tr("tessera_unavailable")
		r.tessEntityRow(b, t, p, p.card)
		return
	}
	base := time.Date(a.Year, time.Month(a.Month), a.Day, 0, 0, 0, 0, time.UTC)
	// Reuse the calendar sheet's grids but keep the tile's one body target.
	c := tessInfo{paint: r, p: &tessera.Panel{Tile: t}, pal: p, gap: min(14, max(4, min(b.Dx(), b.Dy())/32))}
	today := daysBetween(base, now)
	g := tessCalendar{tessInfo: &c, a: a, base: base, day: today, today: today, minute: now.Hour()*60 + now.Minute()}
	f := calendarFocus(a, today, g.minute)
	t.On = f.current != nil
	if t.On && t.Icon == "calendar" {
		t.Icon = "calendar-check"
	}
	// Keep the room and availability signs on a single row. A standard
	// cell can fit the same heading and first appointment as the agenda.
	sign := a.Settings.Style == "room" || a.Settings.Style == "busy_free"
	compact := b.Dy() < 170 || b.Dx() < 110 || t.Rows == 1 && b.Dy() < 290
	if b.Dx() < 85 || b.Dy() < 80 || sign && compact {
		full := b
		if f.current != nil && b.Dy() >= 60 {
			strip := b
			strip.Min.Y = strip.Max.Y - min(9, max(3, strip.Dy()/24))
			g.progress(strip, f.current, g.source(f.current.Source))
			full.Max.Y = strip.Min.Y - c.gap
		}
		t.Name, t.Value = g.inlineFacts(f, b.Dx() < 255)
		r.tessEntityRow(full, t, p, p.card)
		return
	}
	if a.Settings.Style == "room" {
		sign := b
		if b.Dx() >= 620 && b.Dy() >= 260 {
			sign.Max.X = b.Min.X + b.Dx()/2 - c.gap/2
			b.Min.X = sign.Max.X + c.gap
			g.agendaColumn(b, today, true)
		}
		g.roomSign(sign, f)
		return
	}
	head := b
	head.Max.Y = head.Min.Y + max(34, min(b.Dy()/3, 92, max(50, r.s(50))))
	b.Min.Y = head.Max.Y + c.gap
	if a.Settings.Style == "busy_free" {
		t.Name, t.Value = g.inlineFacts(f, b.Dx() < 278)
		r.tessEntityRow(head, t, p, p.card)
	} else {
		g.agendaHeading(head, t, now)
	}
	if today < a.First || today > a.Last || a.Incomplete && len(a.Events) == 0 {
		r.tessLine(b, tr("tessera_unavailable"), 28, false, p.sub)
		return
	}
	if a.Settings.Style != "busy_free" && b.Dx() >= 880 && b.Dy() >= 445 {
		g.week(b)
		return
	}
	if a.Settings.Style != "busy_free" && b.Dx() >= 520 && b.Dy() >= 210 {
		n := min(4, max(2, b.Dx()/222), a.Last-today+1)
		for j := 0; j < n; j++ {
			x0 := b.Min.X + j*(b.Dx()+c.gap)/n
			x1 := b.Min.X + (j+1)*(b.Dx()+c.gap)/n - c.gap
			g.agendaColumn(image.Rect(x0, b.Min.Y, x1, b.Max.Y), today+j, true)
		}
		return
	}
	g.agendaColumn(b, today, false)
}

// Use local dates and keep the day number even on narrow portrait grids.
func (g *tessCalendar) agendaHeading(b image.Rectangle, t tessera.Placed, now time.Time) {
	b = g.tessHeadingBadge(b, t, g.pal)
	g.tessLabel(tessBand(b, 0, 52), t.Name, min(32, b.Dy()*2/5), true, g.pal.text, false)
	line := tessBand(b, 52, 100)
	lang := screenLang()
	date := locale.LongDate(now, lang)
	px := min(24, line.Dy()*4/5)
	if face := g.textFacePx(false, max(12, min(px, 16))); face != nil && g.width(face, date) > line.Dx() {
		date = locale.ShortDate(now, lang)
		if g.width(face, date) > line.Dx() {
			date = locale.ShortMonthDay(now, lang)
		}
	}
	g.tessLabel(line, date, px, false, g.pal.sub, false)
}

func (g *tessCalendar) roomSign(b image.Rectangle, f agendaFocus) {
	ink := g.pal.sub
	if f.current != nil {
		ink = swatches["red"]
	} else if f.known {
		ink = swatches["green"]
		if f.soon {
			ink = swatches["orange"]
		}
	}
	bg := lerp(g.pal.card, ink, .27)
	ink = tessLegible(lerp(ink, g.pal.text, .55), bg, g.pal)
	g.roundFill(b, float64(min(26, g.gap*2)), bg, bg)
	b = b.Inset(min(g.gap*2, b.Dx()/13))
	row := tessBand(b, 0, 17)
	title := row
	if b.Dx() >= 220 {
		split := row.Min.X + row.Dx()*66/100
		title.Max.X = split - g.gap
		row.Min.X = split
		g.tessLine(row, tessTime(g.when(f.minute), g.p.Tile.Clock24h), min(29, b.Dx()/19), false, ink)
	}
	g.tessLabel(title, g.p.Tile.Name, min(31, max(17, b.Dx()/18)), false, ink, false)
	g.tessLabel(tessBand(b, 22, 55), f.status(), min(118, b.Dy()/4), true, ink, false)
	if !f.known && f.current == nil {
		return
	}
	var until, detail string
	if e := f.current; e != nil {
		if f.known {
			until = fmt.Sprintf(tr("ui_cal_until_cap_s"), g.shortWhen(f.busyThrough))
		}
		detail = calendarTitle(e)
		g.progress(tessBand(b, 96, 99), e, ink)
	} else if e := f.next; e != nil {
		until = fmt.Sprintf(tr("ui_cal_until_cap_s"), g.shortWhen(e.Start))
		detail = calendarTitle(e)
	}
	g.tessLabel(tessBand(b, 55, 75), until, min(50, b.Dy()/7), true, ink, false)
	g.tessLabel(tessBand(b, 76, 94), detail, min(36, b.Dy()/9), false, ink, false)
}

// Show running timed entries before an all-day item. Keep the order of
// the feed itself untouched since it also identifies event detail requests.
func (g *tessCalendar) agendaRows(day int, singleDay bool) []int {
	var rows []int
	at := day * 1440
	if day == g.today {
		at += g.minute
	}
	for i, e := range g.a.Events {
		if e.End > at && (!singleDay || e.Start < (day+1)*1440) {
			rows = append(rows, i)
		}
	}
	slices.SortStableFunc(rows, func(i, j int) int {
		a, b := g.a.Events[i], g.a.Events[j]
		current := func(e tessera.Event) bool { return e.Start <= at && !e.AllDay }
		if current(a) != current(b) {
			if current(a) {
				return -1
			}
			return 1
		}
		return a.Start - b.Start
	})
	return rows
}

func (g *tessCalendar) agendaColumn(b image.Rectangle, day int, singleDay bool) {
	rows := g.agendaRows(day, singleDay)
	if singleDay {
		bg := lerp(g.pal.card, g.pal.text, .06)
		g.roundFill(b, float64(g.gap), bg, bg)
		b = b.Inset(min(g.gap, b.Dx()/10))
		label := locale.ShortDate(g.date(day), screenLang())
		if day == g.today {
			label = locale.Today(screenLang())
		} else if day == g.today+1 {
			label = locale.Tomorrow(screenLang())
		}
		header := b
		header.Max.Y = header.Min.Y + min(36, max(24, header.Dy()/9))
		g.tessLabel(header, label, min(24, header.Dy()), true, g.pal.text, false)
		b.Min.Y = header.Max.Y + g.gap/2
	}
	if g.a.Settings.Style == "busy_free" {
		// Only a timed booking changes a room's availability.
		for len(rows) != 0 && g.a.Events[rows[0]].AllDay {
			rows = rows[1:]
		}
		if len(rows) > 1 {
			rows = rows[:1]
		}
	}
	if len(rows) == 0 {
		label := tr("ui_nothing_on_this_day")
		if g.a.Incomplete {
			label = tr("tessera_unavailable")
		} else if g.a.Settings.Style == "busy_free" {
			label = g.p.Tile.Name
		} else if !singleDay {
			label = tr("tessera_calendar_free")
		}
		g.tessLine(b, label, 24, false, g.pal.sub)
		return
	}
	n := min(len(rows), max(1, min(6, b.Dy()/82)))
	if b.Dx() < 215 && b.Dy() < 270 {
		n = 1
	}
	more := len(rows) - n
	if !singleDay {
		more += g.a.More
	}
	if more > 0 && b.Dy() >= 220 && g.a.Settings.Style != "busy_free" {
		count := b
		count.Min.Y = count.Max.Y - min(32, b.Dy()/10)
		g.tessLine(count, "+"+strconv.Itoa(more), 20, false, g.pal.sub)
		b.Max.Y = count.Min.Y
	}
	for k, i := range rows[:n] {
		row := image.Rect(b.Min.X, b.Min.Y+k*b.Dy()/n, b.Max.X, b.Min.Y+(k+1)*b.Dy()/n)
		row.Max.Y -= min(g.gap/2, row.Dy()/12)
		g.agendaEntry(row, g.a.Events[i], singleDay, k == 0)
	}
}

func (g *tessCalendar) agendaEntry(b image.Rectangle, e tessera.Event, datedColumn, first bool) {
	minute := g.today*1440 + g.minute
	active := !e.AllDay && e.Start <= minute && e.End > minute
	ink := g.source(e.Source)
	bg := lerp(g.pal.card, ink, .11)
	if active {
		bg = lerp(g.pal.card, ink, .28)
	}
	ink = tessLegible(ink, bg, g.pal)
	g.roundFill(b, float64(min(16, b.Dy()/6)), bg, bg)
	b = b.Inset(max(2, min(g.gap, b.Dy()/11)))
	stripe := b
	stripe.Max.X = stripe.Min.X + max(3, min(6, b.Dx()/40))
	g.roundFill(stripe, float64(stripe.Dx())/2, ink, ink)
	b.Min.X = stripe.Max.X + min(g.gap, b.Dx()/12)
	if active && b.Dy() > 43 {
		bar := b
		bar.Min.Y = bar.Max.Y - max(3, min(9, bar.Dy()/22))
		g.progress(bar, &e, ink)
		b.Max.Y = bar.Min.Y - 2
	}
	top := tessBand(b, 0, 40)
	top.Max.Y = top.Min.Y + min(b.Dy()/2, max(16, top.Dy()))
	large := b.Dy() > 95
	if large {
		top.Max.Y = top.Min.Y + min(48, b.Dy()/3)
	}
	next := first && !datedColumn && !g.a.Incomplete && !e.AllDay && e.Start > minute && e.Start < (g.today+1)*1440
	if large && top.Dx() >= 385 && (active || next) {
		right := top
		right.Min.X += right.Dx() * 3 / 5
		top.Max.X = right.Min.X - g.gap
		detail := countdownText(g.when(minute), g.when(e.Start), g.when(e.End))
		if active {
			detail = fmt.Sprintf(tr("ui_d_min_left"), e.End-minute)
		}
		g.tessLine(right, detail, 22, false, g.pal.text)
	}
	stamp, size := g.agendaStamp(top.Dx(), e, datedColumn, next)
	g.tessLabel(top, stamp, size, false, g.pal.text, false)
	b.Min.Y = top.Max.Y
	px := min(32, b.Dy()*4/5)
	if large {
		px = min(64, b.Dy()/2)
	}
	g.tessLabel(b, calendarTitle(&e), px, true, g.pal.text, false)
}

// Leave the full interval intact before adding a Next prefix. If both
// endpoints won't fit, keep the day and the next change of state.
func (g *tessCalendar) agendaStamp(width int, e tessera.Event, datedColumn, next bool) (string, int) {
	start, end := g.when(e.Start), g.when(e.End)
	stamp := g.times(e)
	later := !datedColumn && e.Start >= (g.today+1)*1440
	if later && (e.AllDay || sameDay(start, end)) {
		stamp = locale.ShortDate(start, screenLang()) + " · " + stamp
	}
	fits := func(s string, px int) bool {
		face := g.textFacePx(false, px)
		return face != nil && g.width(face, s) <= width
	}
	if next {
		if s := tr("next") + " · " + stamp; fits(s, 16) {
			return s, 24
		}
	}
	if fits(stamp, 16) {
		return stamp, 24
	}
	if fits(stamp, 12) {
		return stamp, 18
	}
	clock24 := g.p.Tile.Clock24h
	if !later && !e.AllDay && !clock24 && sameDay(start, end) && start.Hour()/12 == end.Hour()/12 {
		if s := start.Format("3:04") + "–" + tessTime(end, false); fits(s, 12) {
			return s, 18
		}
	}
	short := func(at time.Time) string {
		clock := tessTime(at, clock24)
		s := locale.ShortMonthDay(at, screenLang()) + " · " + clock
		if !fits(s, 12) {
			s = locale.ShortWeekday(at, screenLang()) + " " + clock
		}
		return s
	}
	switch {
	case e.AllDay:
		stamp = locale.ShortMonthDay(start, screenLang()) + " · " + locale.AllDay(screenLang())
	case later:
		stamp = short(start)
	case e.Start <= g.today*1440+g.minute:
		stamp = fmt.Sprintf(tr("ui_cal_until_cap_s"), g.shortWhen(e.End))
		if !fits(stamp, 12) && !sameDay(end, g.date(g.today)) {
			stamp = short(end)
		}
	default:
		stamp = tessTime(start, clock24)
	}
	return stamp, 18
}
