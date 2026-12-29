//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"image/color"
	"time"
)

// The automatic wake still owns the whole screen. A manually opened
// pending or triggered panel shares the warning colors but stays a modal.
func (r *renderer) alarmDialog(v *alarmView, pal dashPal) {
	urgent := alarmActive(v.now.State)
	if urgent {
		pal.card = color.RGBA{166, 31, 35, 255}
		pal.bg = color.RGBA{51, 10, 12, 255}
		pal.text = color.RGBA{255, 255, 255, 255}
		pal.accent = pal.text
		pal.sub = color.RGBA{255, 214, 214, 255}
	}
	n := len(v.buttons)
	stack := r.h >= 440 && r.w < r.h || n == 1 && (r.h >= 440 || r.w < 420)
	w := min(r.w, 1280, max(640, r.h*2))
	h := min(r.h, max(580, w*3/2))
	if !v.keypad {
		w = min(w, 780)
		if !v.alert {
			// Do not turn a code-free action into a screen-sized key.
			h = min(h, 220+max(1, (n+1)/2)*88)
		}
	} else if stack {
		w = min(w, 880, h*6/5)
	}
	d := r.tessDialog(w, h, pal, v.alert)
	name := v.now.Name
	if name == "" {
		name = v.now.Entity
	}
	state := alarmWord(v.now.State)
	if v.alert && v.left > 0 {
		secs := int((v.left + time.Second - 1) / time.Second)
		state += fmt.Sprintf(" · %d:%02d", secs/60, secs%60)
	}
	head := min(120, d.body.Dy()/5)
	if v.locked > 0 {
		// Keep two lines for the refusal and its time unit on a short panel.
		head = min(head, d.body.Dy()/6)
	}
	d.header(head, name, state, alarmWord("done"), alarmPartDone, urgent)

	// Reserve the mask even while it is empty. No digit moves a key, and
	// no empty slots imply a code length absent from the sender. During
	// lockout the disabled keypad gives this space to the countdown.
	if v.keypad && v.locked == 0 {
		dots := d.body
		dots.Max.Y = dots.Min.Y + min(48, d.body.Dy()/11)
		d.alarmDots(dots, v)
		d.body.Min.Y = dots.Max.Y
	}
	if say := v.notice(); say != "" {
		msg := d.body
		limit := msg.Dy() / 3
		if v.keypad {
			rows := max(4, n)
			if stack {
				rows = 4 + (n+1)/2
			}
			limit = min(limit, msg.Dy()-rows*(tessMinKey+d.gap))
		}
		msg.Max.Y = msg.Min.Y + min(100, limit)
		ink := tessLegible(swatches["red"], pal.card, pal)
		if urgent || v.noKey {
			ink = pal.text
		}
		d.label(msg, say, 28, 3, true, false, ink)
		d.body.Min.Y = msg.Max.Y + d.gap
	}
	modes, keys := d.body, d.body
	cols := 1
	if v.keypad {
		if stack {
			cols = min(2, max(1, n))
			rows := (n + cols - 1) / cols
			modes.Max.Y = modes.Min.Y + (modes.Dy()+d.gap)*rows/(rows+4) - d.gap
			keys.Min.Y = modes.Max.Y + d.gap
		} else {
			modes.Max.X = modes.Min.X + max(98, modes.Dx()*2/5-d.gap/2)
			keys.Min.X = modes.Max.X + d.gap
		}
		d.alarmPad(keys, v, urgent)
	} else if n > 1 && (w >= 480 || h < 400) {
		cols = 2
	}
	for i, b := range v.buttons {
		box := dialogCell(modes, i, cols, (n+cols-1)/cols, d.gap)
		if i == n-1 && n%cols != 0 {
			box.Max.X = modes.Max.X
		}
		fill, fg := lerp(pal.card, pal.text, .14), pal.text
		if (b.coded && b.service == v.chosen) || (urgent && !b.coded) {
			fill, fg = pal.accent, pal.bg
		}
		if b.coded && (v.locked > 0 || v.busy) {
			fill, fg = lerp(pal.card, pal.text, .05), pal.sub
		}
		d.button(box, alarmPartAction, i, "", fill)
		d.label(box.Inset(1), alarmWord(b.word), min(40, box.Dy()*3/5), 2, true, true, fg)
	}
	r.finishAlarm(v, d.zones, d.card, pal)
}

func (d *tessDialog) alarmDots(box image.Rectangle, v *alarmView) {
	n := max(v.digits, v.slots)
	if n == 0 {
		return
	}
	step := min(box.Dx()/n, box.Dy(), 42)
	rad := max(2, step/3)
	x, y := box.Min.X+(box.Dx()-(n-1)*step)/2, box.Min.Y+box.Dy()/2
	for i := range n {
		if i < v.digits {
			d.disc(x, y, rad, d.pal.accent)
		} else {
			d.disc(x, y, rad, d.pal.sub)
			d.disc(x, y, rad-max(1, rad/3), d.pal.card)
		}
		x += step
	}
}

func (d *tessDialog) alarmPad(box image.Rectangle, v *alarmView, urgent bool) {
	pal := d.pal
	for i, key := range alarmKeys {
		if key == "enter" && v.sends {
			continue
		}
		at := dialogCell(box, i, 3, 4, d.gap)
		fill, fg := lerp(pal.card, pal.text, .14), pal.text
		if urgent {
			fill = color.RGBA{38, 29, 32, 255}
		}
		switch {
		case v.locked > 0 || v.busy:
			fill, fg = lerp(pal.card, pal.text, .05), pal.sub
		case key == "enter" && v.digits > 0 && v.chosen != "":
			fill, fg = pal.accent, pal.bg
		}
		d.button(at, alarmPartKey, i, "", fill)
		if key == "clear" || key == "enter" {
			word := alarmWord(key)
			if f := d.textFacePx(false, 12); f != nil && d.width(f, word) > at.Dx()-2 {
				icon := "backspace-outline"
				if key == "enter" {
					icon = "check-bold"
				}
				d.tessKeyIcon(icon, at, at.Dy()*2/3, fg)
			} else {
				d.label(at.Inset(1), word, min(36, at.Dy()/2), 1, false, true, fg)
			}
		} else {
			d.label(at, key, min(88, at.Dy()*2/3), 1, true, true, fg)
		}
	}
}
