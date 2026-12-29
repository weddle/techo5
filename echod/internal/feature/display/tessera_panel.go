//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func (d *Display) tessDetail(t *dashTile) {
	if tesseraDomain(t.entity) == "light" {
		d.openTessLamp(t)
		return
	}
	if tesseraDomain(t.entity) == "vacuum" {
		d.tessRobotSheet(t)
		return
	}
	if !d.tessSheet(t.entity) && tessera.OpenPanel(t.tess-1, t.entity, t.tessRev) {
		d.wake()
	}
}

// A number helper has a unit of its own and may have fractional steps.
func tessLevelLabel(t tessera.Placed, a dashboard.Adjust, v float64) string {
	if a.Kind != "value" {
		return a.Label(v)
	}
	s := strconv.FormatFloat(math.Round(v*1e6)/1e6, 'f', -1, 64)
	if t.Unit != "" {
		s += " " + t.Unit
	}
	return s
}

func tessChoiceStep(t tessera.Placed) (prev, next, label string) {
	n := len(t.Choices)
	at := -1
	label = t.Value
	for i, c := range t.Choices {
		if c.Value == t.Selected {
			at, label = i, c.Label
			break
		}
	}
	if n < 2 {
		return "disabled:prev", "disabled:next", label
	}
	// Unknown current option: start at the beginning or end of the list.
	before := n - 1
	if at > 0 {
		before = at - 1
	}
	return "choice:" + t.Choices[before].Value, "choice:" + t.Choices[(at+1)%n].Value, label
}

// tessPanel is a focused view on top of the dashboard, using the same key and
// slider rendering as the tile. Its hit list replaces the page's for the full
// frame. Only an explicit back key dismisses it.
func (r *paint) tessPanel(p *tessera.Panel, rev string, adj dashAdjusting, pal dashPal) {
	t := p.Tile
	if t.Comfort != nil {
		r.tessComfortCard(p, rev, adj, pal)
		return
	}
	if t.Fan != nil {
		r.tessFanCard(p, rev, adj, pal)
		return
	}
	domain := tesseraDomain(t.Entity)
	pad, gap := r.s(20), r.s(10)
	picker := domain == "select" || domain == "input_select"
	entry := picker || domain == "input_text" || domain == "text" || domain == "todo" || p.History != nil
	header := r.s(64)
	width := r.s(740)
	if entry {
		pad, gap, header, width = max(8, pad), max(5, gap), max(40, header), max(440, width)
	}
	if p.History != nil {
		width = max(680, min(1440, r.w-2*pad))
	}
	w := min(r.w-2*pad, width)
	left := (r.w - w) / 2
	right := left + w
	card := pal.card
	if t.Confirm {
		card = lerp(pal.card, swatches["red"], 0.3)
	}
	var zones []dashTile
	key := func(at image.Rectangle, id, icon, label string, lit bool) {
		bg, ink := card, pal.text
		if lit {
			bg, ink = pal.accent, pal.bg
		}
		bg = r.pressTinted(r.press.on && r.press.at.In(at), bg, ink)
		fill := at
		if p.Editor != nil && r.w < 270 {
			fill = fill.Inset(1)
		}
		r.roundFill(fill, float64(min(at.Dy()/2, r.s(16))), bg, bg)
		text, mark := at, at
		if icon != "" {
			if label != "" {
				mark.Max.X = mark.Min.X + min(mark.Dx()/3, mark.Dy())
				text.Min.X = mark.Max.X
			}
			if entry {
				r.tessKeyIcon(icon, mark, max(18, r.s(26)), ink)
			} else {
				r.mdiIconIn(icon, mark, 26, ink)
			}
		}
		if entry {
			padX := min(gap, text.Dx()/10)
			text.Min.X += padX
			text.Max.X -= padX
			r.tessLine(text, label, max(16, r.s(22)), lit, ink)
		} else if f := r.textFace(false, 22); f != nil && label != "" {
			s := r.fit(f, label, max(0, text.Dx()-2*gap))
			r.text(f, s, text.Min.X+(text.Dx()-r.width(f, s))/2, text.Min.Y+text.Dy()/2+r.s(8), ink)
		}
		zones = append(zones, dashTile{r: at, entity: t.Entity, tess: t.I + 1, ctl: id, tessPanel: true, tessRev: rev})
	}

	back := "panel-close"
	if p.Editor != nil {
		back = "edit:cancel"
	}
	key(image.Rect(left, pad, left+header, pad+header), back, "chevron-left", "", false)
	start := left + header + 2*gap
	titleEnd := right
	if list := t.Keys["toggle"]; len(list) > 0 && p.History == nil {
		btn := list[0]
		key(image.Rect(right-header, pad, right, pad+header), btn.ID, btn.Icon, "", btn.Lit)
		titleEnd -= header + 2*gap
	}
	if p.CanEdit && p.Editor == nil {
		icon := "pencil"
		if domain == "todo" {
			icon = "plus"
		}
		key(image.Rect(right-header, pad, right, pad+header), "edit:start", icon, "", true)
		titleEnd -= header + 2*gap
	}
	title, subtitle := t.Name, t.Value
	if p.History != nil {
		subtitle = historyReading(t, p.History, adj)
	}
	if t.Face != nil && t.Face.Document != nil && domain != "todo" {
		subtitle = ""
	}
	if t.Confirm && !t.ConfirmPress {
		subtitle = confirmLabel(t.Entity)
	}
	fc := r.faces()
	if entry {
		head := image.Rect(start, pad, titleEnd, pad+header)
		if subtitle != "" {
			r.tessLine(tessBand(head, 50, 100), subtitle, max(16, r.s(21)), false, pal.sub)
			head = tessBand(head, 0, 50)
		}
		r.tessLine(head, title, max(16, r.s(24)), true, pal.text)
	} else {
		r.text(fc.label, r.fit(fc.label, title, titleEnd-start), start, pad+r.s(26), pal.text)
		if f := r.textFace(false, 21); f != nil {
			r.text(f, r.fit(f, subtitle, titleEnd-start), start, pad+r.s(55), pal.sub)
		}
	}

	if p.History != nil {
		rest := r.tessHistory(image.Rect(left, pad+header+gap, right, r.h-pad), t, p.History, pal, adj, key)
		for i := range rest {
			rest[i].tessRev = rev
			rest[i].tessPanel = true
		}
		r.setDash(append(zones, rest...), r.h)
		return
	}
	if p.Editor != nil {
		r.tessEditor(p.Editor, pad+header+gap, pal, domain == "todo", key)
		r.setDash(zones, r.h)
		return
	}
	if t.Face != nil && t.Face.Document != nil {
		h := min(header, r.h/6)
		base := r.h - pad - h
		var task func(image.Rectangle, string)
		if p.CanTick {
			task = func(at image.Rectangle, key string) {
				zones = append(zones, dashTile{r: at, entity: t.Entity, tess: t.I + 1, ctl: key, tessPanel: true, tessRev: rev})
			}
		}
		page, pages := r.tessDocument(image.Rect(left, pad+header+gap, right, base-gap), t, pal, time.Now(), p.Page, task)
		if pages > 1 {
			if page > 0 {
				key(image.Rect(left, base, left+2*h, base+h), "panel-prev", "chevron-left", "", false)
			}
			if page+1 < pages {
				key(image.Rect(right-2*h, base, right, base+h), "panel-next", "chevron-right", "", false)
			}
			r.tessLine(image.Rect(left+2*h, base, right-2*h, base+h), fmt.Sprintf("%d / %d", page+1, pages), r.s(24), false, pal.sub)
		}
		r.setDash(zones, r.h)
		return
	}
	// Six options per page preserve a useful hit area even at 800 x 480.
	// Remote activities share the view with a directional pad and media keys.
	per, cols, tag := 6, 2, "choice:"
	if picker && (w < 350 || r.h > r.w) {
		cols = 1
		per = min(per, max(1, (r.h-2*pad-header-2*gap)/(28+gap)-1))
	}
	switch domain {
	case "humidifier", "water_heater":
		tag = "mode:"
	case "remote":
		per, tag = 4, "activity:"
	case "vacuum":
		tag = "routine:"
	}
	base := len(t.Choices)
	t.Choices = slices.Clip(t.Choices)
	for _, setting := range t.VacuumSettings {
		t.Choices = append(t.Choices, tessera.Choice{Value: setting.Key, Label: setting.Label})
	}
	pages := max(1, (len(t.Choices)+per-1)/per)
	page := min(max(0, p.Page), pages-1)
	list := t.Choices[page*per : min(len(t.Choices), (page+1)*per)]
	rows := tessControlRows(t)
	var controls []string
	for _, row := range rows {
		switch row {
		case "activities", "mode", "toggle", "remote", "routines":
		case "stepper":
			if len(list) == 0 {
				controls = append(controls, row)
			}
		default:
			controls = append(controls, row)
		}
	}
	listRows := (len(list) + cols - 1) / cols
	n := len(controls) + listRows
	if len(t.Commands) > 0 {
		n += 3
	}
	if pages > 1 {
		n++
	}
	y := pad + header + 2*gap
	avail := r.h - pad - y
	height := r.s(68)
	if entry {
		height = max(42, height)
	}
	h := min(height, (avail+gap)/max(1, n)-gap)
	if h < 1 || w < 1 {
		r.setDash(zones, r.h)
		return
	}
	y += max(0, (avail-n*(h+gap)+gap)/2)
	for _, row := range controls {
		at := image.Rect(left, y, right, y+h)
		zones = append(zones, r.tessControl(row, at, t, pal, card, adj, 1)...)
		y += h + gap
	}
	for i, c := range list {
		cw := (w - (cols-1)*gap) / cols
		x := left + i%cols*(cw+gap)
		if i%cols == 0 && i == len(list)-1 {
			cw = w
		}
		top := y + i/cols*(h+gap)
		id, icon, active := tag+c.Value, "", c.Value == t.Selected
		if picker && active {
			icon = "check"
		}
		if n := page*per + i - base; n >= 0 {
			opt := t.VacuumSettings[n]
			id, icon = opt.Key, opt.Icon
			if !t.ConfirmPress {
				active = opt.Active
			}
		}
		key(image.Rect(x, top, x+cw, top+h), id, icon, c.Label, active)
	}
	y += listRows * (h + gap)
	if pages > 1 {
		if page > 0 {
			key(image.Rect(left, y, left+2*h, y+h), "panel-prev", "chevron-left", "", false)
		}
		if page+1 < pages {
			key(image.Rect(right-2*h, y, right, y+h), "panel-next", "chevron-right", "", false)
		}
		label := fmt.Sprintf("%d / %d", page+1, pages)
		if entry {
			r.tessLine(image.Rect(left+2*h, y, right-2*h, y+h), label, max(16, r.s(20)), false, pal.sub)
		} else {
			r.text(fc.label, label, (r.w-r.width(fc.label, label))/2, y+h/2+r.s(9), pal.sub)
		}
		y += h + gap
	}
	if len(t.Commands) > 0 {
		// Rows of a five-column keypad. Directional controls surround OK,
		// volume controls are on the right and missing keys leave gaps.
		positions := [...]int{1, 11, 5, 7, 6, 0, 2, 12, 4, 14, 9}
		cw := min((w-4*gap)/5, h*2)
		x := (r.w - 5*cw - 4*gap) / 2
		for _, k := range t.Commands {
			if k.Position < 0 || k.Position >= len(positions) {
				continue
			}
			pos := positions[k.Position]
			start, top := x+pos%5*(cw+gap), y+pos/5*(h+gap)
			key(image.Rect(start, top, start+cw, top+h), k.ID, k.Icon, "", false)
		}
	}
	for i := range zones {
		zones[i].tessRev = rev
		zones[i].tessPanel = true
	}
	r.setDash(zones, r.h)
}
