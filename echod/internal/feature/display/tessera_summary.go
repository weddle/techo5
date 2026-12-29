//go:build !dot && !spot

package display

import (
	"image"
	"image/color"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Keep the signal in both the glyph and the second line. A color is a
// hint, never the only way to distinguish locked from unlocked or on from off.
func tessSignal(t tessera.Placed, p dashPal, card color.RGBA) color.RGBA {
	inactive := lerp(p.sub, card, .13)
	if t.Gone {
		return inactive
	}
	var ink color.RGBA
	switch tesseraDomain(t.Entity) {
	case "sensor":
		ink = rgb(0x44afff)
		switch t.Icon {
		case "thermometer", "thermometer-low", "thermometer-high":
			ink = rgb(0xff9246)
		case "water-percent", "water", "water-outline":
			ink = rgb(0x27c5ae)
		}
	case "sun":
		switch t.State {
		case "above_horizon":
			ink = swatches["yellow"]
		case "below_horizon":
			ink = rgb(0x9698fa)
		}
	case "weather":
		ink = rgb(0x99b6c5)
	case "calendar":
		if t.On {
			ink = swatches["yellow"]
		}
	case "number", "input_number", "select", "input_select":
		ink = rgb(0x2cc6ae)
	case "lock":
		switch t.State {
		case "locked":
			ink = rgb(0x65cb75)
		case "unlocked", "jammed":
			ink = rgb(0xfe786e)
		}
	case "cover":
		if t.On {
			ink = rgb(0xb68ce5)
		}
	case "climate", "water_heater":
		if t.On {
			ink = rgb(0xff8940)
			if t.State == "cool" || t.State == "dry" {
				ink = rgb(0x45bcff)
			}
		}
	case "fan", "humidifier":
		if t.On {
			ink = rgb(0x19c9d9)
		}
	case "vacuum":
		if t.State == "error" {
			ink = swatches["red"]
		} else if t.On || t.State == "returning" {
			ink = swatches["mint"]
		}
	case "media_player", "remote":
		if t.On {
			ink = rgb(0x21b8fa)
		}
	case "alarm_control_panel":
		if t.State == "triggered" {
			ink = rgb(0xff6556)
		}
	}
	switch {
	case ink.A != 0:
		return tessLegible(ink, card, p)
	case t.On:
		return p.active
	default:
		return inactive
	}
}

// A regular entity uses a single centered row with the name over the
// value. Keep its badge proportional to the cell even in a very wide row.
func (r *paint) tessSummary(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, adj dashAdjusting) {
	pad := min(28, max(4, min(b.Dx(), b.Dy())/15))
	body := b.Inset(pad)
	if body.Empty() {
		return
	}
	if !t.Gone && len(t.Graph) != 0 && !t.Confirm && adj.entity != t.Entity && b.Dx() >= r.s(128) && b.Dy() >= r.s(86) {
		graph := body
		if t.Rows == 1 && t.Cols >= 2 && body.Dx() > 185 {
			graph.Min.X += body.Dx() * 47 / 100
			body.Max.X = graph.Min.X - pad
		} else {
			graph.Min.Y += body.Dy() * 45 / 100
			body.Max.Y = graph.Min.Y - pad/2
		}
		line := p.accent
		if c, ok := swatches[t.Background]; ok {
			line = tessLegible(c, card, p)
		}
		r.historyLine(graph, t.Graph, line)
	}
	if t.Confirm {
		word := confirmLabel(t.Entity)
		if t.ConfirmPress {
			word = tr("ui_confirm")
		}
		// A second tap applies to this same tile. Keep the action visible
		// even when there isn't room for a separate confirmation pill.
		// In a wide row use the actual localized action width. A cover's
		// Open often leaves much more room for its name than Unlock.
		button := r.width(r.faces().button, word) + r.s(44)
		if body.Dx() > 2*body.Dy() && body.Dy() >= 2*r.s(20) && body.Dx()-button-r.s(8) >= max(106, r.s(98)) {
			body.Max.X = r.pillButton(body.Max.X, body.Min.Y+body.Dy()/2, word, btnDanger) - r.s(8)
		} else if body.Dy() >= 88 {
			foot := tessBand(body, 59, 100)
			r.roundFill(foot, float64(foot.Dy())/2, rgb(0x992f23), rgb(0x992f23))
			r.tessLine(foot.Inset(3), word, min(42, foot.Dy()*2/3), true, rgb(0xffffff))
			body.Max.Y = foot.Min.Y - pad/2
		} else {
			t.Value = word
		}
	}
	if t.Lamp != nil && !t.Gone && !t.Confirm {
		t.Value = lampWords(t, adj, body.Dx()*2/3)
	}
	if t.FullPage && !t.Confirm && len(t.Graph) == 0 && len(t.Controls) == 0 && t.Face == nil && body.Dx() >= 135 && body.Dy() >= 126 {
		r.tessFullSummary(body, t, p, card)
		return
	}
	r.tessEntityRow(body, t, p, card)
}

// A full-page plain tile puts the icon and both lines in one centered
// stack. Leave no hole when the sender deliberately suppresses the icon.
func (r *paint) tessFullSummary(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	w, h := b.Dx(), b.Dy()
	side, gap := 0, 0
	if t.Icon != "" {
		side = min(176, w*2/5, h/3)
		gap = max(5, side/10)
		b.Min.Y += side + gap
	}
	ink := p.text
	if t.Gone {
		ink = lerp(card, p.text, .78)
	}
	first := r.tessEntityWords(b, t, min(44, max(18, min(w, h)/9)), true, ink, p.sub)
	if side != 0 {
		x := b.Min.X + (w-side)/2
		r.tessEntityBadge(image.Rect(x, first-gap-side, x+side, first-gap), t, p, card)
	}
}

func (r *paint) tessEntityBadge(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	if t.Lamp != nil && !t.Gone && t.On && (t.HS != nil || t.Lamp.NowK > 0) {
		r.tessLampBadge(b, t, p, card)
		return
	}
	ink := tessSignal(t, p, card)
	shade := lerp(card, ink, .22)
	r.roundFill(b, float64(b.Dx())/2, shade, shade)
	r.tessKeyIcon(t.Icon, b, b.Dx()*3/5, ink)
}

// tessEntityRow also labels inline controls, so adding the control doesn't
// turn a device name into a large centered title or move the icon to the top.
func (r *paint) tessEntityRow(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	if b.Empty() {
		return
	}
	w, h := b.Dx(), b.Dy()
	side := min(104, max(30, r.s(46), min(w, h)/4), w/3, h)
	center := w < 145 && h >= 68 || h > w*3/2
	show := t.Icon != "" && side >= 18 && (w >= 85 || center)
	if center {
		side = min(144, h*43/100, w/2)
	}
	if show {
		x, y := b.Min.X, b.Min.Y+(h-side)/2
		if center {
			y = b.Min.Y + max(0, (h-side-min(80, h/2))/2)
			x += (w - side) / 2
			b.Min.Y = y + side + max(2, side/10)
		} else {
			b.Min.X += side + max(4, side/5)
		}
		r.tessEntityBadge(image.Rect(x, y, x+side, y+side), t, p, card)
	}
	if b.Empty() {
		return
	}
	text := p.text
	if t.Gone {
		text = lerp(card, p.text, .78)
	}
	px := min(44, max(16, r.s(18), min(w, h)/10))
	r.tessEntityWords(b, t, px, center, text, p.sub)
}
