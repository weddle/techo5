//go:build !dot && !spot

package display

import (
	"image"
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

// No underlying item stays tappable. The four rectangles around Rename
// dismiss the sheet, including taps on Back, other rows and the background.
func (c *tessInfo) taskOptions(a *tessera.TaskOption) {
	c.zones = nil
	c.dimAll(.52)
	w, h := min(c.w-24, 720), min(c.h-36, max(148, min(260, c.h*2/5)))
	b := image.Rect(0, 0, w, h).Add(image.Pt((c.w-w)/2, (c.h-h)/2))
	c.roundFill(b, float64(min(30, h/7)), c.pal.card, c.pal.card)
	in := b.Inset(max(8, min(22, h/12)))
	button := in
	button.Min.Y = button.Max.Y - min(76, h/3, (in.Dx()-c.gap)/3)
	back := button
	back.Max.X = back.Min.X + back.Dy()
	button.Min.X = back.Max.X + c.gap
	c.button(button, infoKey{id: a.Rename, icon: "pencil", text: tr("web_firstrun_page_rename"), active: true})
	c.tessKeyIcon("arrow-left", back, back.Dy()/2, c.pal.text)
	for _, area := range []image.Rectangle{
		image.Rect(0, 0, c.w, button.Min.Y), image.Rect(0, button.Max.Y, c.w, c.h),
		image.Rect(0, button.Min.Y, button.Min.X, button.Max.Y), image.Rect(button.Max.X, button.Min.Y, c.w, button.Max.Y),
	} {
		c.hit(area, "edit:cancel")
	}
	in.Max.Y = button.Min.Y - c.gap
	warning := in
	warning.Min.Y = warning.Max.Y - min(60, max(34, warning.Dy()*2/5))
	c.taskWarning(warning, c.pal)
	in.Max.Y = warning.Min.Y
	c.taskLines(in, a.Name, true, c.pal)
}

// The sender can normalize or omit unsupported glyphs before the text
// reaches the screen. Make the effect of Save explicit at both stages.
func (r *paint) taskWarning(b image.Rectangle, pal dashPal) {
	r.taskLines(b, tr("tessera_task_replace"), false, pal)
}

func (r *paint) taskLines(b image.Rectangle, msg string, name bool, pal dashPal) {
	ink, minPx, maxPx := pal.sub, 12, 24
	if name {
		ink, minPx, maxPx = pal.text, 16, 32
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
		lines, cut := r.wrapClipCut(face, msg, b.Dx(), b.Dy()/step)
		if cut && px > minPx {
			continue
		}
		at := b
		at.Min.Y += (b.Dy() - len(lines)*step) / 2
		for _, line := range lines {
			at.Max.Y = at.Min.Y + step
			r.tessLine(at, line, px, name, ink)
			at.Min.Y = at.Max.Y
		}
		return
	}
}
