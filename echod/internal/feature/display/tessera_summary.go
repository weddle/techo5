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
	d := tesseraDomain(t.Entity)
	// Keep a selected swatch on the reading and its companion controls.
	// Security and fault indicators retain their own signal on normal cards.
	if ink, ok := swatches[t.Background]; ok {
		switch d {
		case "sensor", "weather", "text", "input_text", "number", "input_number", "select", "input_select",
			"climate", "water_heater", "humidifier", "fan":
			return tessLegible(ink, card, p)
		}
		if t.Display == "watch" || t.Shortcut {
			return tessLegible(ink, card, p)
		}
	}
	var ink color.RGBA
	switch d {
	case "text", "input_text", "button", "input_button":
		ink = p.accent
	case "screen":
		if t.Shortcut || t.Entity == "screen.energy_today" || t.Entity == "screen.solar_today" {
			ink = p.accent
		}
	case "scene":
		ink = swatches["purple"]
	case "person", "device_tracker":
		if t.State == "home" {
			ink = swatches["green"]
		}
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
		_, ink = weatherGlyph(t.State)
		switch t.State {
		case "clear-night":
			ink = swatches["purple"]
		case "lightning", "lightning-rainy":
			ink = boltInk()
		case "snowy", "hail":
			ink = snowInk()
		case "exceptional":
			ink = swatches["red"]
		}
	case "calendar":
		if t.On {
			ink = swatches["yellow"]
		}
	case "select", "input_select":
		ink = rgb(0x8296eb)
	case "number", "input_number":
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
	case "media_player":
		if t.On {
			ink = rgb(0x21b8fa)
		}
	case "alarm_control_panel":
		switch t.State {
		case "triggered":
			ink = rgb(0xff6556)
		case "armed_home", "armed_away", "armed_night", "armed_vacation", "armed_custom_bypass", "armed":
			ink = swatches["green"]
		case "pending", "arming", "disarming":
			ink = swatches["orange"]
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

// Leave room for graphs and confirmation before laying out the identity.
func (r *paint) tessSummary(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, adj dashAdjusting) {
	pad := min(28, max(4, min(b.Dx(), b.Dy())/15))
	body := b.Inset(pad)
	if body.Empty() {
		return
	}
	// A short page link reads across to a chevron. Taller shortcuts
	// stack the destination and caption under the badge. Both remain
	// a single tile with one hit area.
	if t.Shortcut && !t.Confirm && body.Dy() >= 84 && (t.Rows > 1 || t.FullPage || body.Dx() < 145 || body.Dy() > body.Dx()*3/2) {
		r.tessFullSummary(body, t, p, card)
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
	full := t.FullPage && !t.Confirm && len(t.Graph) == 0 && len(t.Controls) == 0 && t.Face == nil && body.Dx() >= 135 && body.Dy() >= 126
	if full || body.Dx() <= 2*body.Dy() && tessRoomySummary(body, t) {
		r.tessFullSummary(body, t, p, card)
		return
	}
	r.tessEntityRow(body, t, p, card)
}

// Use the tile, not a height-capped heading, to decide if the layout
// is wide. The heading needs room for the badge and both labels.
func tessRoomySummary(b image.Rectangle, t tessera.Placed) bool {
	return b.Dx() >= 100 && b.Dy() >= 116 && tessPlainIdentity(t)
}

func tessPlainIdentity(t tessera.Placed) bool {
	if t.Rows < 2 || t.Confirm || t.Face != nil || t.Display == "watch" || len(t.Graph) != 0 {
		return false
	}
	switch tesseraDomain(t.Entity) {
	case "alarm_control_panel", "binary_sensor", "lock", "person", "device_tracker", "sensor",
		"automation", "button", "input_button", "script", "scene", "switch", "input_boolean", "fan", "remote", "vacuum":
		return true
	}
	return false
}

// Keep the badge and both labels in one centered stack. Leave no hole
// when the sender deliberately suppresses the icon.
func (r *paint) tessFullSummary(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	w, h := b.Dx(), b.Dy()
	side, px := min(176, w*2/5, h/3), min(44, max(18, min(w, h)/9))
	if tessRoomySummary(b, t) {
		side, px = min(176, w/2, h*45/100), min(44, max(18, min(w, h)/7))
	}
	gap := 0
	if t.Icon != "" {
		gap = max(5, side/10)
		b.Min.Y += side + gap
	}
	ink := p.text
	if t.Gone {
		ink = lerp(card, p.text, .78)
	}
	first := r.tessEntityWords(b, t, px, true, ink, p.sub)
	if t.Icon != "" {
		x := b.Min.X + (w-side)/2
		r.tessEntityBadge(image.Rect(x, first-gap-side, x+side, first-gap), t, p, card)
	}
}

func (r *paint) tessEntityBadge(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	if t.Lamp != nil && t.Display != "watch" && !t.Gone && t.On && (t.HS != nil || t.Lamp.NowK > 0) {
		r.tessLampBadge(b, t, p, card)
		return
	}
	ink := tessSignal(t, p, card)
	shade := lerp(card, ink, .22)
	r.roundFill(b, float64(b.Dx())/2, shade, shade)
	size := b.Dx() * 3 / 5
	if t.Display == "watch" {
		// Small line icons need more of the disk. Keep the actual light's
		// hue on ordinary cards, where it also colors the level and keys.
		size = max(20, size)
		ink = tessLegible(ink, shade, p)
	}
	r.tessKeyIcon(t.Icon, b, size, ink)
}

// Keep the badge beside the words in compact and wide identity rows.
func (r *paint) tessEntityRow(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	r.tessHeadingRow(b, t, p, card, false)
}

func (r *paint) tessHeadingRow(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, fitValue bool) {
	if b.Empty() {
		return
	}
	w, h := b.Dx(), b.Dy()
	side := min(104, max(30, r.s(46), min(w, h)/4), w/3, h)
	center := w < 145 && h >= 68 || h > w*3/2
	show := t.Icon != "" && side >= 18 && (w >= 85 || center)
	if center {
		side = min(144, h*43/100, w/2)
	} else if t.Shortcut && !t.Confirm && t.Entity != "screen.settings" && w >= 145 {
		end := b
		end.Min.X = end.Max.X - min(44, max(20, r.s(24)), h/2)
		r.tessKeyIcon("chevron-right", end, end.Dx(), p.sub)
		b.Max.X = end.Min.X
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
	r.tessHeadingWords(b, t, px, center, text, p.sub, fitValue)
}

// Watch keeps the value prominent under a small identity row. Group both
// vertically so a shallow strip still has a badge and the ends of a tall
// tile don't separate the name from the reading.
func (r *paint) tessWatch(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	w, h := b.Dx(), b.Dy()
	center := h >= 118 && (t.FullPage || 2*h > 3*w)
	px := min(40, max(14, r.s(17), min(w, h)/13), max(12, h/4))
	if center {
		px = min(px, h/7)
	}
	side, above, room := 0, 0, w-4
	if t.Icon != "" {
		side = min(max(32, px*2), w/4, h/2)
		if center {
			side = min(144, w/2, h/4)
			above = side + max(2, side/12)
		} else {
			room -= side + max(2, side/9)
		}
	}
	title := min((h-above)/2, max(32, px*2))
	// On narrow columns the name may need three short lines beside
	// the badge. Give it spare space before clipping a word.
	if f := r.textFacePx(true, 16); f != nil && (len(t.Name) > 384 || r.width(f, t.Name) > room) {
		title = max(title, min(h-above-2*px, px*4+6))
	}
	reading := min(h-above-title, px*3)
	if t.Value == "" {
		reading = 0
	}
	y := b.Min.Y + (h-title-reading-above)/2
	head := image.Rect(b.Min.X, y+above, b.Max.X, y+above+title)
	if side > 0 {
		x, top := head.Min.X, head.Min.Y+(title-side)/2
		if center {
			x, top = x+(w-side)/2, y
		} else {
			head.Min.X += side + max(2, side/9)
		}
		r.tessEntityBadge(image.Rect(x, top, x+side, top+side), t, p, card)
	}
	value := t.Value
	t.Value = ""
	r.tessEntityWords(head, t, px, center, p.text, p.sub)
	if value == "" {
		return
	}
	b.Min.Y = head.Max.Y
	b.Max.Y = b.Min.Y + reading
	// Preserve paging for long subtitles and keep quantities on one line.
	if face := r.textFacePx(true, 16); face != nil && (len(value) > 384 || r.width(face, value) > w-4) {
		t.Name, t.Labels.Name = value, t.Labels.Value
		r.tessEntityWords(b, t, max(16, px), center, p.text, p.sub)
		return
	}
	b.Min.X += 2
	b.Max.X -= 2
	r.tessLabel(b, value, px*2+4, true, p.text, center)
}
