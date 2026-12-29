//go:build !dot && !spot

package display

import (
	"image"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// A notice occupies unused space beside controls. Never move a button,
// cover its label, or add a target to undo or repeat an action.
func actionSpace(area image.Rectangle, w, h int, keys []dashTile) image.Rectangle {
	if w > area.Dx() || h > area.Dy() {
		return image.Rectangle{}
	}
	for _, y := range []int{area.Min.Y, area.Max.Y - h} {
		right := area.Max.X
		for right-w >= area.Min.X {
			at := image.Rect(right-w, y, right, y+h)
			blocked := false
			for _, key := range keys {
				if at.Overlaps(key.r) {
					right = key.r.Min.X - 1
					blocked = true
					break
				}
			}
			if !blocked {
				return at
			}
		}
	}
	return image.Rectangle{}
}

// A small mark distinguishes a requested value from the reported one.
// Only a longer wait needs words. No response body is ever rendered.
func (r *paint) tessAction(b image.Rectangle, f tessera.ActionFeedback, p dashPal, keys []dashTile) {
	if f == tessera.ActionNone || min(b.Dx(), b.Dy()) < 8 {
		return
	}
	hue := p.accent
	var icon, label string
	switch f {
	case tessera.ActionPending:
	case tessera.ActionWaiting:
		icon, label = "timer-sand", tr("ui_waiting_for_home_assistant")
	case tessera.ActionOffline:
		hue, icon, label = swatches["orange"], "lan-disconnect", tr("not_connected")
	case tessera.ActionUnanswered:
		hue, icon, label = swatches["orange"], "timer-alert", tr("voice_timeout")
	case tessera.ActionRejected:
		hue, icon, label = swatches["red"], "alert-circle", tr("deck_failed")
	default:
		return
	}
	h := max(1, min(r.s(3), b.Dy()/12))
	w := min(max(12, r.s(52)), b.Dx()/2)
	x := b.Min.X + (b.Dx()-w)/2
	mark := image.Rect(x, b.Min.Y, x+w, b.Min.Y+h)
	ink := tessLegible(hue, p.card, p)
	r.roundFill(mark, float64(h)/2, ink, ink)
	if icon == "" {
		return
	}

	size := min(max(20, r.s(29)), min(b.Dx(), b.Dy())/3)
	if size < 14 {
		return
	}
	area := b.Inset(max(h+1, size/5))
	textWidth := r.width(r.tessBarFace(true, 16), label) + size/2
	slot := actionSpace(area, size+textWidth, size, keys)
	if slot.Empty() {
		slot = actionSpace(area, size, size, keys)
		if slot.Empty() {
			return
		}
		label = ""
	}
	rad := float64(size) / 2
	r.roundFill(slot, rad, p.bg, p.bg)
	ink = tessLegible(hue, p.bg, p)
	r.roundStroke(slot, rad, max(1, float64(size)/22), ink)
	symbol := slot
	symbol.Max.X = symbol.Min.X + size
	r.tessKeyIcon(icon, symbol, size*2/3, ink)
	if label != "" {
		text := slot
		text.Min.X = symbol.Max.X
		text.Max.X -= size / 3
		r.tessLine(text, label, max(10, size*3/5), true, p.text)
	}
}
