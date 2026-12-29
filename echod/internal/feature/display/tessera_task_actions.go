//go:build !dot && !spot

package display

import (
	"image"
	"strconv"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

var taskMenu = tessera.OpenTaskMenu

// Hold and a deliberate left swipe in the full list reveal the same offer.
// Neither is a tap, including when the manager refuses the request.
func (d *Display) tessTaskOptions(t *dashTile, at image.Point) {
	if !t.tessPanel || t.tessGrant == 0 || tesseraDomain(t.entity) != "todo" ||
		!(strings.HasPrefix(t.ctl, "edit:tick:") || strings.HasPrefix(t.ctl, "edit:untick:") || strings.HasPrefix(t.ctl, "edit:row:")) {
		return
	}
	d.mu.Lock()
	p := d.pageShown
	ready := p.dash && p.dashSheet && p.phase == "idle" && d.on && d.dashShowing && d.dashHolds && !d.drawer && !d.sheet && !d.appsPop && !p.ring && !p.call && !p.pin && !p.alert
	d.mu.Unlock()
	if ready && !d.colorOpen() && !d.panelActive() && !d.cardAt(at) && t.sameTessZone(d.tileAt(at.X, at.Y)) && t.tessCurrent() {
		taskMenu(t.tess-1, t.entity, t.tessRev, t.ctl, t.tessGrant)
	}
}

// The list underneath cannot receive a hit, even between buttons.
// Deletion is a separate, one-use prompt. Keep its final key away from
// the right-hand key that opens it.
func (c *tessInfo) taskOptions(a *tessera.TaskOption) {
	c.zones = nil
	c.dimAll(.52)
	w, h := min(c.w-24, 720), min(c.h-24, max(212, min(310, c.h*2/5)))
	b := image.Rect(0, 0, w, h).Add(image.Pt((c.w-w)/2, (c.h-h)/2))
	c.roundFill(b, float64(min(30, h/7)), c.pal.card, c.pal.card)
	in := b.Inset(max(12, min(22, h/14)))
	keys := in
	keys.Min.Y = keys.Max.Y - min(76, h/4, keys.Dx()/5)
	in.Max.Y = keys.Min.Y - c.gap
	rename := tr("web_firstrun_page_rename")
	var first, second infoKey
	switch {
	case a.Confirm != "":
		label, question := a.Name, tr("tessera_task_remove")
		if a.Completed > 0 {
			label += " · " + tr("done") + " " + strconv.Itoa(a.Completed)
			question = tr("tessera_task_clear")
		}
		identified := c.taskLines(tessBand(in, 0, 58), label, true, c.pal)
		scope := c.taskLines(tessBand(in, 58, 100), question, false, c.pal)
		if identified && scope {
			first = infoKey{id: a.Confirm, text: tr("ui_delete")}
		}
		second = infoKey{id: "edit:cancel", text: tr("cancel"), active: true}
	default:
		if a.Rename != "" {
			back := keys
			back.Max.X = back.Min.X + back.Dy()
			c.tessKeyIcon("arrow-left", back, back.Dy()/2, c.pal.text)
			keys.Min.X = back.Max.X + c.gap
			first = infoKey{id: a.Rename, icon: "pencil", text: rename, active: true}
			warning := tessBand(in, 62, 100)
			msg := tr("tessera_task_replace")
			if a.Remove != "" {
				msg = rename + " · " + msg
			}
			c.taskLines(warning, msg, false, c.pal)
			in.Max.Y = warning.Min.Y
		} else if a.Remove != "" {
			first = infoKey{id: "edit:cancel", text: tr("cancel"), active: true}
		}
		c.taskLines(in, a.Name, true, c.pal)
		if a.Remove != "" {
			second = infoKey{id: a.Remove, icon: "delete-outline", text: tr("web_remove")}
			if a.Rename == "" && keys.Dx() < 24+6*keys.Dy() {
				// On narrow lists the icon would crowd out the action name.
				second.icon = ""
			}
		}
	}
	// Four dismissal regions surround the row of actions. The gutter
	// between two actions also cancels, never confirming a near miss.
	for _, area := range []image.Rectangle{
		image.Rect(0, 0, c.w, keys.Min.Y), image.Rect(0, keys.Max.Y, c.w, c.h),
		image.Rect(0, keys.Min.Y, keys.Min.X, keys.Max.Y), image.Rect(keys.Max.X, keys.Min.Y, c.w, keys.Max.Y),
	} {
		c.hit(area, "edit:cancel")
	}
	if first.id != "" && second.id != "" {
		mid := (keys.Min.X + keys.Max.X) / 2
		left := keys
		left.Max.X = mid - 12
		c.button(left, first)
		c.hit(image.Rect(mid-12, keys.Min.Y, mid+12, keys.Max.Y), "edit:cancel")
		keys.Min.X = mid + 12
	} else if second.id == "" {
		second = first
	}
	if second.id != "" {
		c.button(keys, second)
	} else {
		c.hit(keys, "edit:cancel")
	}
}

// The sender can normalize or omit unsupported glyphs before the text
// reaches the screen. Make the effect of Save explicit at both stages.
func (r *paint) taskWarning(b image.Rectangle, pal dashPal) {
	r.taskLines(b, tr("tessera_task_replace"), false, pal)
}

// A confirmation is safe to offer only if every word and glyph fits.
// The wrapping code turns whitespace (including nonbreaking spaces)
// into line breaks or ordinary spaces.
func (r *paint) taskLines(b image.Rectangle, msg string, name bool, pal dashPal) bool {
	words := func(s string) string { return strings.Join(strings.Fields(s), "") }
	ink, maxPx := pal.sub, 24
	if name {
		ink, maxPx = pal.text, 32
	}
	for _, px := range []int{32, 28, 24, 20, 18, 16, 14, 12} {
		if px > maxPx {
			continue
		}
		face := r.textFacePx(name, px)
		if face == nil {
			continue
		}
		m := face.Metrics()
		step := m.Ascent.Ceil() + m.Descent.Ceil() + 1
		if step > b.Dy() {
			continue
		}
		lines := r.tessLabelLines(face, msg, b.Dx(), b.Dy()/step, false, 0)
		cut := len(lines) == 0 || words(strings.Join(lines, "")) != words(msg)
		if cut && px > 12 {
			continue
		}
		at := b
		at.Min.Y += (b.Dy() - len(lines)*step) / 2
		for _, line := range lines {
			for _, ch := range line {
				if _, ok := face.GlyphAdvance(ch); !ok {
					cut = true
				}
			}
			at.Max.Y = at.Min.Y + step
			r.tessLine(at, line, px, name, ink)
			at.Min.Y = at.Max.Y
		}
		return !cut
	}
	return false
}
