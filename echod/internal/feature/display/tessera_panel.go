//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"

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
	if !d.tessSheet(t) && tessera.OpenPanel(t.tess-1, t.entity, t.tessRev) {
		d.wake()
	}
}

// A number helper has a unit of its own and may have fractional steps.
func tessLevelLabel(t tessera.Placed, a dashboard.Adjust, v float64) string {
	if a.Kind != "value" {
		// Keep the dashboard's existing rounding for temperatures and levels.
		label := a.Label(v)
		for _, unit := range []string{"°", "%"} {
			if number, ok := strings.CutSuffix(label, unit); ok {
				return t.Numbers.Label(number, unit)
			}
		}
		return label
	}
	unit := t.Unit
	if unit != "" {
		unit = " " + unit
	}
	return t.Numbers.Label(strconv.FormatFloat(math.Round(v*1e6)/1e6, 'f', -1, 64), unit)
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
	if p.Energy != nil {
		r.tessEnergyCard(p, rev, adj, pal)
		return
	}
	if t.Comfort != nil {
		r.tessComfortCard(p, rev, adj, pal)
		return
	}
	if t.Fan != nil {
		r.tessFanCard(p, rev, adj, pal)
		return
	}
	domain := tesseraDomain(t.Entity)
	if domain == "remote" {
		r.tessRemoteCard(p, rev, pal)
		return
	}
	if domain == "vacuum" {
		r.tessRobotOptions(p, rev, pal)
		return
	}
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
		// Only the range keys fill the last row on the history panel.
		// Include the empty strip below each key, leaving the gaps clear.
		hit := at
		if p.History != nil && at.Max.Y == r.h-pad {
			hit.Max.Y = r.h
		}
		bg, ink := card, pal.text
		if lit {
			bg, ink = pal.accent, pal.bg
			if picker {
				if c, ok := swatches[t.Background]; ok {
					bg = tessLegible(c, card, pal)
				}
				ink = tessChoiceInk(bg, pal)
			}
		}
		bg = r.pressTinted(r.press.on && r.press.at.In(hit), bg, ink)
		fill := at
		if p.Editor != nil && r.w < 270 {
			fill = fill.Inset(1)
		}
		r.roundFill(fill, float64(min(at.Dy()/2, r.s(16))), bg, bg)
		text, mark := at, at
		labelPx, iconPx := max(16, r.s(22)), max(18, r.s(26))
		// A keyboard row can be tall even on a narrow screen. Size its
		// legends to the keys, leaving the header and suggestions alone.
		if p.Editor != nil && strings.HasPrefix(id, "edit:") && id != "edit:cancel" && !strings.HasPrefix(id, "edit:suggest:") {
			labelPx = max(labelPx, min(40, at.Dy()/2, at.Dx()*3/4))
			iconPx = max(iconPx, min(48, at.Dy()*3/5, at.Dx()*4/5))
		}
		if icon != "" {
			if label != "" {
				mark.Max.X = mark.Min.X + min(mark.Dx()/3, mark.Dy())
				text.Min.X = mark.Max.X
			}
			if entry {
				r.tessKeyIcon(icon, mark, iconPx, ink)
			} else {
				r.mdiIconIn(icon, mark, 26, ink)
			}
		}
		if entry {
			padX := min(gap, text.Dx()/10)
			text.Min.X += padX
			text.Max.X -= padX
			if picker {
				r.tessOptionText(text, label, max(16, r.s(22), min(36, text.Dy()*2/5)), lit, ink)
			} else {
				r.tessLine(text, label, labelPx, lit, ink)
			}
		} else if f := r.textFace(false, 22); f != nil && label != "" {
			s := r.fit(f, label, max(0, text.Dx()-2*gap))
			r.text(f, s, text.Min.X+(text.Dx()-r.width(f, s))/2, text.Min.Y+text.Dy()/2+r.s(8), ink)
		}
		z := dashTile{r: hit, entity: t.Entity, tess: t.I + 1, ctl: id, tessPanel: true, tessRev: rev}
		if domain == "todo" {
			z.tessGrant, _, _ = t.TaskAccess()
		}
		zones = append(zones, z)
	}

	back := "panel-close"
	if p.Editor != nil {
		back = "edit:cancel"
	}
	key(image.Rect(left, pad, left+header, pad+header), back, "chevron-left", "", false)
	start := left + header + 2*gap
	titleEnd := right
	if list := t.Keys["toggle"]; len(list) > 0 && p.History == nil && domain != "switch" && domain != "input_boolean" {
		btn := list[0]
		key(image.Rect(right-header, pad, right, pad+header), btn.ID, btn.Icon, "", btn.Lit)
		titleEnd -= header + 2*gap
	}
	if p.CanEdit && p.Editor == nil {
		key(image.Rect(right-header, pad, right, pad+header), "edit:start", "pencil", "", true)
		titleEnd -= header + 2*gap
	}
	title, subtitle := t.Name, t.Value
	if p.History != nil {
		body := image.Rect(left, pad+header+gap, right, r.h-pad)
		if id := p.HistorySwitch; id != "" {
			at := image.Rect(right-header*3/2, pad, right, pad+header)
			down := r.press.on && r.press.at.In(at)
			tint := r.pressTinted(down, lerp(card, pal.sub, .24), pal.text)
			switchPal := pal
			switchPal.active = r.pressTinted(down, pal.active, inkOn(pal.active))
			r.tessPowerKey(at, t.On, switchPal, tint)
			zones = append(zones, dashTile{r: at, entity: t.Entity, tess: t.I + 1, ctl: id, tessPanel: true, tessRev: rev})
			titleEnd = at.Min.X - gap
		}
		// Reserve the full width for a scrubbed interval on narrow panels.
		// Keep the graph stationary as the selected point changes.
		var reading image.Rectangle
		if titleEnd-start < 200 && p.HistorySwitch != "" {
			reading = body
			reading.Max.Y = reading.Min.Y + 24
			body.Min.Y = reading.Max.Y + gap
		}
		rest := r.tessHistory(body, t, p.History, pal, adj, key)
		subtitle = historySubtitle(t, p.History, adj, rest)
		if !reading.Empty() {
			r.tessLine(reading, subtitle, 16, false, pal.sub)
			subtitle = ""
		}
		for i := range rest {
			rest[i].tessRev = rev
			rest[i].tessPanel = true
		}
		zones = append(zones, rest...)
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
		if p.Editor != nil && p.Editor.Renaming {
			r.taskWarning(head, pal)
		} else {
			if subtitle != "" {
				r.tessLine(tessBand(head, 50, 100), subtitle, max(16, r.s(21)), false, pal.sub)
				head = tessBand(head, 0, 50)
			}
			r.tessLine(head, title, max(16, r.s(24)), true, pal.text)
		}
	} else {
		r.text(fc.label, r.fit(fc.label, title, titleEnd-start), start, pad+r.s(26), pal.text)
		if f := r.textFace(false, 21); f != nil {
			r.text(f, r.fit(f, subtitle, titleEnd-start), start, pad+r.s(55), pal.sub)
		}
	}

	if p.History != nil {
		r.setDash(zones, r.h)
		return
	}
	if p.Editor != nil {
		r.tessEditor(p.Editor, pad+header+gap, pal, domain == "todo", key)
		r.drawAccentStrip(adj.accent, pal)
		r.setDash(zones, r.h)
		return
	}
	if t.Face != nil && t.Face.Document != nil {
		h := min(header, r.h/6)
		base := r.h - pad - h
		page, pages := r.tessDocument(image.Rect(left, pad+header+gap, right, base-gap), t, pal, p.Page)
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
	per, cols, tag := 6, 2, "choice:"
	if picker && (w < 350 || r.h > r.w) {
		cols = 1
		per = min(per, max(1, (r.h-2*pad-header-2*gap)/(28+gap)-1))
	}
	switch domain {
	case "humidifier", "water_heater":
		tag = "mode:"
	}
	pages := max(1, (len(t.Choices)+per-1)/per)
	page := min(max(0, p.ChoiceStart/per+p.Page), pages-1)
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
	for i := range zones {
		zones[i].tessRev = rev
		zones[i].tessPanel = true
	}
	r.setDash(zones, r.h)
}
