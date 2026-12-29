//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"golang.org/x/image/font"
)

// Size clock digits by their ink. Most fonts reserve space above and below
// digits for accents and descenders. On a bedside clock those empty margins
// would otherwise force the whole time down several sizes. Keep the set of
// faces bounded even on a resizable display.
func (r *paint) tessDigits(b image.Rectangle, digits string, limit int, center bool, ink color.RGBA) image.Rectangle {
	if b.Empty() || digits == "" {
		return image.Rectangle{}
	}
	for _, px := range [...]int{600, 512, 448, 384, 320, 288, 256, 224, 200, 180, 160, 144, 128, 112, 104, 96, 88, 80, 72, 64, 56, 52, 48, 44, 40, 36, 32, 28, 24, 22, 20, 18, 16, 14, 12} {
		if px > limit || px > b.Dy()*3/2 {
			continue
		}
		f := r.textFacePx(false, px)
		if f == nil {
			continue
		}
		raw, _ := font.BoundString(f, digits)
		bb := image.Rect(raw.Min.X.Floor(), raw.Min.Y.Floor(), raw.Max.X.Ceil(), raw.Max.Y.Ceil())
		if bb.Empty() || bb.Dx() > b.Dx() || bb.Dy() > b.Dy() {
			continue
		}
		x := b.Min.X - bb.Min.X
		if center {
			x += (b.Dx() - bb.Dx()) / 2
		}
		baseline := b.Min.Y + (b.Dy()-bb.Dy())/2 - bb.Min.Y
		r.text(f, digits, x, baseline, ink)
		return bb.Add(image.Pt(x, baseline))
	}
	return image.Rectangle{}
}

type bedsideLayout struct {
	clock           image.Rectangle
	disks, captions [3]image.Rectangle
	stacked         bool
}

// The three places retain their own slots, even when the middle is empty.
// Keep the group close to the digits on a tablet. On a short strip put
// the keys beside the time so the circles stay large enough to tap.
func planBedside(b image.Rectangle, keys [3]*tessera.Placed) bedsideLayout {
	w, h := b.Dx(), b.Dy()
	out := bedsideLayout{clock: b, stacked: h > 2*w}
	anyKey, names := false, false
	for _, k := range keys {
		if k == nil {
			continue
		}
		anyKey = true
		names = names || !k.Bare || k.Confirm
	}
	if !anyKey {
		return out
	}
	if w > 3*h {
		d := min(104, h*28/100)
		pitch := h / 3
		cx := b.Max.X - d
		if names {
			cx -= min(w/6, d*2)
		}
		out.clock.Max.X = cx - d
		for i := range keys {
			y := b.Min.Y + (h-3*pitch)/2 + i*pitch + (pitch-d)/2
			left := cx - d/2
			out.disks[i] = image.Rect(left, y, left+d, y+d)
			if names {
				out.captions[i] = image.Rect(left+d+d/6, y, b.Max.X-d/2, y+d)
			}
		}
		return out
	}
	d := min(124, max(48, h/7), h/4, w*2/9, max(46, w/7))
	pitch := min(w/3, d*3/2)
	label := 0
	if names {
		label = min(42, max(18, d/3))
	}
	gap := min(d/2, max(5, h/14))
	available := h - d - label - gap
	digits := min(available, w*2/5)
	if out.stacked {
		digits = min(available, w*3/2)
	}
	out.clock.Min.Y += max(0, (available-digits)/2)
	out.clock.Max.Y = out.clock.Min.Y + digits
	y := out.clock.Max.Y + gap
	for i := range keys {
		x := b.Min.X + (w-3*pitch)/2 + i*pitch
		l := x + (pitch-d)/2
		out.disks[i] = image.Rect(l, y, l+d, y+d)
		if names {
			out.captions[i] = image.Rect(x+1, y+d, x+pitch-1, y+d+label)
		}
	}
	return out
}

func (r *paint) tessNightstand(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, now time.Time) []dashTile {
	plan := planBedside(b, t.Face.Keys)
	clock := plan.clock
	hm, suffix, _ := strings.Cut(tessTime(now, t.Clock24h), " ")
	ink := lerp(card, p.text, .68)
	// Keep the meridiem clear of the minute digits. With 24-hour time
	// there is no secondary line.
	tail := image.Rectangle{}
	if suffix != "" {
		tail = clock
		tail.Min.Y = tail.Max.Y - min(52, max(16, clock.Dy()/12))
		clock.Max.Y = tail.Min.Y
	}
	var last image.Rectangle
	if plan.stacked {
		h, m, _ := strings.Cut(hm, ":")
		r.tessDigits(tessBand(clock, 0, 47), h, 600, true, ink)
		last = r.tessDigits(tessBand(clock, 53, 100), m, 600, true, ink)
	} else {
		last = r.tessDigits(clock, hm, 600, true, ink)
	}
	if !tail.Empty() {
		tail.Min.X = max(tail.Min.X, last.Max.X-max(42, tail.Dy()*2))
		r.tessLabel(tail, suffix, min(36, tail.Dy()*3/4), false, p.sub, false)
	}
	var zones []dashTile
	for i, k := range t.Face.Keys {
		disk, caption := plan.disks[i], plan.captions[i]
		if k == nil || disk.Dx() < 24 || !disk.In(b) {
			continue
		}
		d := disk.Dx()
		tint := tessSignal(*k, p, card)
		if light, ok := tessLightColor(*k); ok && k.On && !k.Gone {
			tint = tessLegible(light, card, p)
		}
		name := k.Name
		if k.Bare {
			name = ""
		}
		if k.Confirm {
			tint = tessLegible(swatches["red"], card, p)
			name = confirmLabel(k.Entity)
			if k.ConfirmPress || tesseraDomain(k.Entity) != "lock" && tesseraDomain(k.Entity) != "cover" {
				name = tr("ui_confirm")
			}
		}
		ground := lerp(card, tint, .2)
		if k.Gone {
			ground = lerp(card, p.sub, .08)
		}
		r.roundFill(disk, float64(d)/2, ground, ground)
		if tesseraDomain(k.Entity) == "alarm_control_panel" && (k.State == "pending" || k.State == "arming") && now.Second()%2 == 0 {
			r.roundStroke(disk, float64(d)/2, max(1, float64(d)/28), tint)
		}
		switch {
		case k.Confirm:
			r.tessKeyIcon("alert-outline", disk, d/2, p.text)
		case k.Reading:
			// A clipped measurement can give the wrong number. Keep the
			// complete value or separate the unit on a second line.
			if r.tessDigits(disk.Inset(d/12), k.Value, max(12, d/3), true, p.text).Empty() {
				pos := strings.LastIndexAny(k.Value, " °")
				if pos > 0 && d >= 36 {
					top, bottom := tessBand(disk, 16, 48), tessBand(disk, 52, 84)
					top.Min.X += d / 10
					top.Max.X -= d / 10
					if !r.tessDigits(top, strings.TrimSpace(k.Value[:pos]), d/3, true, p.text).Empty() {
						r.tessLine(bottom, strings.TrimSpace(k.Value[pos:]), d/4, false, p.text)
						break
					}
				}
				r.tessKeyIcon(k.Icon, disk, d/2, p.text)
			}
		default:
			r.tessKeyIcon(k.Icon, disk, d/2, tessLegible(tint, ground, p))
		}
		if name != "" && !caption.Empty() {
			r.tessLine(caption, name, min(30, max(13, d/5)), k.Confirm, p.sub)
		}
		// Captions and gaps never become an enlarged lock or action target.
		zones = append(zones, tessZone(disk, *k, ""))
	}
	return zones
}
