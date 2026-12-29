//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"slices"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

func taskDay(days int, now time.Time, lang string) string {
	when := now.AddDate(0, 0, days)
	switch {
	case days == -1:
		return locale.Yesterday(lang)
	case days == 0:
		return locale.Today(lang)
	case days == 1:
		return locale.Tomorrow(lang)
	case days >= 2 && days < 7:
		return locale.Weekday(when, lang)
	default:
		return locale.ShortDate(when, lang)
	}
}

func taskStatus(d *tessera.Document) string {
	switch {
	case d.Waiting:
		return tr("ui_loading")
	case d.Failed:
		return tr("tessera_unavailable")
	case len(d.Rows) == 0 && d.OpenTasks > 0:
		return tr("tessera_unavailable")
	case len(d.Rows) == 0:
		return tr("drawer_todo_empty")
	}
	return ""
}

// One physical row is always one opaque item, even when its name is long.
// A status line, section heading or overflow count never checks a task.
func (r *paint) taskRow(at image.Rectangle, row tessera.TextRow, pal dashPal, now time.Time, px int, tick bool) string {
	if len(row.Cells) == 0 || len(row.Cells[0]) == 0 || at.Empty() {
		return ""
	}
	name := row.Cells[0][0].Text
	id := ""
	if tick {
		id = row.TaskKey()
	}
	if id != "" && r.press.on && r.press.at.In(at) {
		bg := lerp(pal.card, pal.accent, .16)
		r.roundFill(at, float64(at.Dy()/4), bg, bg)
	}
	icon := "checkbox-blank-circle-outline"
	ink, ring := pal.text, pal.sub
	switch row.Kind {
	case "done":
		icon, ink, ring = "check-circle", pal.sub, pal.sub
	case "late":
		ring = tessLegible(swatches["red"], pal.card, pal)
	}
	if row.Checking {
		ring = pal.accent
	}
	if !tick && row.Kind != "done" {
		icon = "circle-small"
	}
	mark := at
	mark.Max.X = mark.Min.X + min(48, at.Dy(), at.Dx()/4)
	r.tessKeyIcon(icon, mark, mark.Dx()*3/4, ring)
	at.Min.X = mark.Max.X + min(5, at.Dx()/40)
	px = min(px, at.Dy()*2/3)
	f := r.textFacePx(false, px)
	if f == nil {
		return id
	}
	if row.Due != nil {
		date := taskDay(*row.Due, now, screenLang())
		df := r.textFacePx(false, max(12, px*3/4))
		if df != nil {
			w := r.width(df, date) + max(6, px/3)
			if w <= at.Dx()/2 && r.width(f, name) <= at.Dx()-w-4 {
				r.tessLine(image.Rect(at.Max.X-w, at.Min.Y, at.Max.X, at.Max.Y), date, max(12, px*3/4), false, ring)
				at.Max.X -= w + 4
			}
		}
	}
	// Keep the label and its strike on the same baseline. Long names
	// can shrink a few steps, without changing the neighboring hits.
	for px > 16 && r.width(f, name) > at.Dx() {
		px -= 2
		f = r.textFacePx(false, px)
		if f == nil {
			return id
		}
	}
	m := f.Metrics()
	label := r.fit(f, name, at.Dx())
	base := (at.Min.Y + at.Max.Y + m.Ascent.Ceil() - m.Descent.Ceil()) / 2
	r.text(f, label, at.Min.X, base, ink)
	if row.Kind == "done" && label != "" {
		y := base - m.Ascent.Ceil()/3
		r.fillRect(image.Rect(at.Min.X, y, at.Min.X+r.width(f, label), y+max(1, px/16)), ink)
	}
	return id
}

func (r *paint) tessTaskTile(b image.Rectangle, t tessera.Placed, pal dashPal, now time.Time) []dashTile {
	d := t.Face.Document
	if d == nil || b.Empty() {
		return nil
	}
	g, add, tick := t.TaskAccess()
	if t.NoInline {
		add, tick = false, false
	}
	var zones []dashTile
	hit := func(at image.Rectangle, id string) {
		if id != "" && g != 0 && min(at.Dx(), at.Dy()) >= 28 {
			zones = append(zones, dashTile{r: at, entity: t.Entity, tess: t.I + 1, ctl: id, tessGrant: g})
		}
	}
	status := taskStatus(d)
	count := strconv.Itoa(d.OpenTasks)
	if d.Waiting || d.Failed {
		count = status
	}
	single := t.Cols <= 1 && t.Rows <= 1 || min(b.Dx(), b.Dy()) < 54
	// A large single or wide cell can fit a heading and two full
	// targets. Smaller cells keep the count and a read-only preview.
	head := max(38, min(64, b.Dy()/4, b.Dx()/4))
	list := b.Dx() >= 136 && b.Dy() >= head+2+2*34
	if !list && single && len(d.Rows) > 0 && !d.Waiting && !d.Failed && b.Dx() >= 124 && b.Dy() >= 64 {
		h := min(54, b.Dx()/4, max(30, b.Dy()/3))
		right := b.Max.X - min(b.Dx()/2, max(h, len(count)*h/2))
		r.tessLabel(image.Rect(b.Min.X, b.Min.Y, right-4, b.Min.Y+h), t.Name, min(32, h*2/3), true, pal.text, false)
		r.tessLine(image.Rect(right, b.Min.Y, b.Max.X, b.Min.Y+h), count, min(36, h*2/3), true, pal.accent)
		b.Min.Y += h + 2
		// Leave at least 30 px for each complete row.
		n := min(2, len(d.Rows), b.Dy()/30)
		rowH := min(56, b.Dy()/max(1, n))
		for _, row := range d.Rows[:n] {
			at := image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+rowH)
			r.taskRow(at, row, pal, now, min(rowH/2, max(14, b.Dx()/12)), false)
			b.Min.Y += rowH
		}
		return nil
	}
	wide := !list && b.Dx() >= b.Dy()*2 && b.Dx() >= 175
	if !list && (single || wide || b.Dy() < 96) {
		title := b
		if wide && !single {
			title.Max.X = title.Min.X + min(b.Dx()/3, 250)
			b.Min.X = title.Max.X + 6
		}
		r.tessLine(tessBand(title, 0, 47), t.Name, min(36, title.Dy()/3), true, pal.text)
		r.tessLine(tessBand(title, 47, 100), count, min(72, title.Dy()*2/5), true, pal.accent)
		if single || !wide || d.Waiting || d.Failed {
			return nil
		}
	} else {
		title := image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+head)
		if add && b.Dx() >= 95 {
			at := title
			at.Min.X = at.Max.X - head
			title.Max.X = at.Min.X - 4
			r.tessKeyIcon("plus-circle", at, head*4/5, pal.accent)
			hit(at, "edit:start")
		}
		// Keep Add on a narrow, tall tile even when a badge won't fit.
		if title.Dx() >= 90 {
			title = r.tessHeadingBadge(title, t, pal)
		}
		if d.Waiting || d.Failed {
			r.tessLabel(title, t.Name, min(32, head*2/3), true, pal.text, false)
		} else {
			r.tessLabel(tessBand(title, 0, 54), t.Name, head*2/5, true, pal.text, false)
			label := fmt.Sprintf(tr("tessera_task_open"), d.OpenTasks)
			if f := r.textFacePx(false, 12); f == nil || r.width(f, label) > title.Dx() {
				label = count
			}
			r.tessLabel(tessBand(title, 54, 100), label, head/3, false, pal.sub, false)
		}
		b.Min.Y += head + 2
	}
	if status != "" {
		r.tessLine(b, status, min(30, b.Dy()/2), false, pal.sub)
		return zones
	}
	h := max(28, min(56, b.Dy()/max(2, min(6, len(d.Rows))), b.Dx()/6))
	// Use the extra height on tall cells for larger targets. Keep the
	// type size related to the width so a narrow list stays legible.
	if fit := b.Dy() / len(d.Rows); d.MoreTasks == 0 && fit >= max(28, h*9/10) {
		h = min(fit, max(44, h))
	}
	n := min(len(d.Rows), b.Dy()/h)
	if single {
		n = min(n, 2)
	}
	if n == 0 {
		return zones
	}
	more := d.MoreTasks + len(d.Rows) - n
	if more > 0 && n > 1 && b.Dy()-n*h < 18 && !single {
		n--
		more++
	}
	room := b.Dy() - n*h
	y := b.Min.Y
	if more == 0 && wide {
		y += room / 2
	}
	for i, row := range d.Rows[:n] {
		at := image.Rect(b.Min.X, y, b.Max.X, y+h)
		if more > 0 && i == n-1 && room < 18 && b.Dx() > 110 {
			w := min(62, b.Dx()/4)
			r.tessLine(image.Rect(at.Max.X-w, y, at.Max.X, y+h), "+"+strconv.Itoa(more), min(24, h/2), false, pal.sub)
			at.Max.X -= w
		}
		hit(at, r.taskRow(at, row, pal, now, min(28, h/2, max(14, b.Dx()/12)), tick))
		y += h
	}
	if more > 0 && room >= 18 {
		r.tessLine(image.Rect(b.Min.X, y, b.Max.X, y+min(36, room)), "+"+strconv.Itoa(more), min(24, h/2), false, pal.sub)
	}
	return zones
}

func (c *tessInfo) tasksCard(now time.Time) {
	t := c.p.Tile
	grant, _, _ := t.TaskAccess()
	defer func() {
		if c.p.Task != nil {
			c.taskOptions(c.p.Task)
		}
		for i := range c.zones {
			c.zones[i].tessGrant = grant
		}
	}()
	d := t.Face.Document
	title := t.Name
	if !d.Failed && !d.Waiting {
		title += " · " + strconv.Itoa(d.OpenTasks)
	}
	b := c.header(title)
	width := min(b.Dx(), max(600, min(1040, c.w*3/4)))
	b.Min.X = (c.w - width) / 2
	b.Max.X = b.Min.X + width
	if c.p.CanEdit && !d.Waiting && !d.Failed {
		h := max(34, min(78, b.Dy()/8))
		at := image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+h)
		c.button(at, infoKey{id: "edit:start", icon: "plus", text: tr("web_calendar_add"), active: true})
		b.Min.Y += h + c.gap
	}
	if status := taskStatus(d); status != "" {
		c.tessLine(b, status, min(38, b.Dy()/2), false, c.pal.sub)
		return
	}
	gap := max(2, c.gap/2)
	rowH := max(34, min(80, c.h/12))
	section := max(20, rowH*2/3)
	var clearKey string
	if grant != 0 {
		clearKey = d.ClearTaskKey()
		if clearKey != "" {
			section = max(36, section)
		}
	}
	reserved := 0
	if slices.ContainsFunc(d.Rows, func(row tessera.TextRow) bool { return row.DoneSection }) {
		reserved += section
	}
	if d.MoreTasks > 0 {
		reserved += section
	}
	per := max(1, (b.Dy()-reserved+gap)/(rowH+gap))
	if len(d.Rows) > per {
		per = max(1, (b.Dy()-reserved-max(28, min(64, c.h/14))-c.gap+gap)/(rowH+gap))
	}
	b, lo, hi := c.pager(b, len(d.Rows), per)
	rows := d.Rows[lo:hi]
	firstDone := slices.IndexFunc(rows, func(row tessera.TextRow) bool { return row.DoneSection })
	y := b.Min.Y
	for j, row := range rows {
		if j == firstDone {
			heading := image.Rect(b.Min.X, y, b.Max.X, y+section)
			if clearKey != "" {
				bin := heading
				bin.Min.X = bin.Max.X - section
				heading.Max.X = bin.Min.X - c.gap
				c.button(bin, infoKey{id: clearKey, icon: "delete-outline"})
			}
			c.tessLabel(heading, tr("done"), min(28, section*2/3), true, c.pal.sub, false)
			y += section
		}
		at := image.Rect(b.Min.X, y, b.Max.X, y+rowH)
		c.roundFill(at, float64(min(18, rowH/4)), c.pal.card, c.pal.card)
		inside := at
		inside.Min.X += gap
		inside.Max.X -= gap * 2
		key := c.taskRow(inside, row, c.pal, now, min(34, rowH/2), c.p.CanTick)
		if key == "" && grant != 0 {
			key = d.TaskRow(row)
		}
		if key != "" {
			c.hit(at, key)
		}
		y += rowH + gap
	}
	if hi == len(d.Rows) && d.MoreTasks > 0 {
		c.tessLine(image.Rect(b.Min.X, y-gap, b.Max.X, b.Max.Y), "+"+strconv.Itoa(d.MoreTasks), min(26, section*2/3), false, c.pal.sub)
	}
}
