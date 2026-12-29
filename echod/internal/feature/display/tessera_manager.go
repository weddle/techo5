//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Only the tile body owns its manager presses. Explicit rows, the focused
// panel and blank cells never send callbacks.
func (d *Display) tessManager(t *dashTile, hold bool) bool {
	if t.tessGrant == 0 || t.ctl != "" || t.tessPanel {
		return false
	}
	local, handled := tessera.Press(t.tess-1, t.entity, t.tessRev, t.tessGrant, hold)
	if !handled {
		return false
	}
	d.tessManagerLocal(t, local)
	return true
}

func (d *Display) tessManagerLocal(t *dashTile, local string) {
	switch local {
	case "":
	case "card":
		if tesseraDomain(t.entity) == "camera" {
			go home.Get().ShowCamera(t.entity, cameraScreenTime())
		} else {
			d.tessDetail(t)
		}
	case "standby":
		d.apply(false, d.ceilingOrDefault(), false)
	case "settings":
		d.askFirst(func() { d.showSheet(true) })
	default:
		_ = d.tessShowPage(local)
	}
	d.wake()
}

func buttonColors(t tessera.Placed, card color.RGBA, pal dashPal) (color.RGBA, color.RGBA) {
	style := t.Button
	ink := pal.text
	if c := style.Color; c != nil && *c <= 0xffffff && !t.Passive && !t.Confirm {
		key := color.RGBA{uint8(*c >> 16), uint8(*c >> 8), uint8(*c), 255}
		card = lerp(card, key, 0.38)
		if style.Bold || *c == 0xffffff || *c == 0 {
			card = key
		}
		if colorContrast(ink, card) < 4.5 {
			white, black := color.RGBA{255, 255, 255, 255}, color.RGBA{0, 0, 0, 255}
			ink = white
			if colorContrast(card, black) > colorContrast(card, white) {
				ink = black
			}
		}
	}
	if t.Passive {
		ink = pal.sub
	}
	return card, ink
}

// Buttons have no state line, but may have a subtitle, or just an icon.
func (r *paint) tessButton(box image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA) {
	card, ink := buttonColors(t, card, pal)
	r.card(box, pal.rad, card)
	style := t.Button
	b := box.Inset(min(r.s(14), min(box.Dx(), box.Dy())/8))
	if b.Empty() {
		return
	}
	if t.Confirm {
		at := b.Min.Y + b.Dy()*2/3
		r.tessLine(image.Rect(b.Min.X, at, b.Max.X, b.Max.Y), tr("ui_confirm"), r.s(24), true, ink)
		b.Max.Y = at
	}
	label, sub := t.Name, t.Value
	if label == "" {
		label, sub = sub, ""
	}
	if style.HasIcon && (!t.Confirm || label == "") {
		size := 32
		if style.IconSize == "l" {
			size = 60
		}
		if label == "" {
			r.mdiIconIn(t.Icon, b, min(size, r.unscale(min(b.Dx(), b.Dy()))), ink)
			return
		}
		h := min(b.Dy()/2, b.Dx(), r.s(size))
		if sub != "" {
			h = min(h, b.Dy()-32)
		}
		if h >= r.s(16) {
			x := b.Min.X + (b.Dx()-h)/2
			if style.Align == "left" {
				x = b.Min.X
			}
			if style.Align == "right" {
				x = b.Max.X - h
			}
			r.mdiIconIn(t.Icon, image.Rect(x, b.Min.Y, x+h, b.Min.Y+h), min(size, r.unscale(h)), ink)
			b.Min.Y += h
		}
	}
	if sub != "" && !t.Confirm && b.Dy() >= 30 {
		area := tessBand(b, 54, 100)
		r.tessLine(area, sub, r.s(21), false, ink)
		b.Max.Y = area.Min.Y
	}
	size := map[string]int{"s": 22, "m": 30, "l": 44, "xl": 60}[style.Size]
	if size == 0 {
		size = 22
		if t.Rows > 1 {
			size = 30
		}
	}
	for _, px := range []int{60, 44, 36, 30, 26, 22, 18, 16, 14, 12} {
		if px > size {
			continue
		}
		f := r.textFace(true, px)
		if f == nil {
			continue
		}
		m := f.Metrics()
		h := m.Ascent.Ceil() + m.Descent.Ceil()
		if h > b.Dy() || h <= 0 {
			continue
		}
		lines := r.wrapLines(f, label, b.Dx())
		count := min(2, b.Dy()/h)
		if len(lines) > count && px > max(14, size*2/3) {
			continue
		}
		if len(lines) > count {
			lines[count-1] = strings.Join(lines[count-1:], " ")
			lines = lines[:count]
		}
		baseline := b.Min.Y + (b.Dy()-len(lines)*h)/2 + m.Ascent.Ceil()
		for _, line := range lines {
			v := r.fit(f, line, b.Dx())
			w := r.width(f, v)
			x := b.Min.X + (b.Dx()-w)/2
			if style.Align == "left" {
				x = b.Min.X
			}
			if style.Align == "right" {
				x = b.Max.X - w
			}
			r.text(f, v, x, baseline, ink)
			baseline += h
		}
		return
	}
}
