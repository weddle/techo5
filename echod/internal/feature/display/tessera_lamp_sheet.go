//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

type lampRow struct {
	kind              int
	icon, label, unit string
	lo, hi, value     float64
}

func lampSaturation() string {
	switch screenLang() {
	case "de":
		return "Sättigung"
	case "es":
		return "Saturación"
	case "it":
		return "Saturazione"
	case "pt":
		return "Saturação"
	case "ru":
		return "Насыщенность"
	default:
		return "Saturation"
	}
}

// A thumb is shown only for a value reported in the active mode. A
// guessed white on a lamp set to blue would look like a real measurement.
func (v *lampView) rows() ([]lampRow, tessera.Placed) {
	t := v.tile
	l := *t.Lamp
	t.Lamp = &l
	if v.moving != 0 {
		t.On = true
		switch v.moving {
		case lampPartBrightness:
			l.Brightness = v.value
			t.On = v.value > 0
		case colorPartWhite:
			l.NowK = v.value
			t.HS, t.Kelvin, t.Color = nil, float64(v.value), color.RGBA{}
		case colorPartHue, lampPartSaturation:
			hs := [2]float64{0, 100}
			if t.HS != nil {
				hs = *t.HS
			}
			if v.moving == colorPartHue {
				hs[0] = float64(v.value)
				if hs[1] == 0 {
					hs[1] = 100
				}
			} else {
				hs[1] = float64(v.value)
			}
			l.NowK, t.HS, t.Kelvin, t.Color = 0, &hs, 0, color.RGBA{}
		}
	}
	var rows []lampRow
	if l.Color {
		hue, sat := -1., -1.
		if t.HS != nil {
			hue, sat = t.HS[0], t.HS[1]
		}
		rows = append(rows, lampRow{colorPartHue, "palette", tr("web_deck_color"), "°", 0, 360, hue})
		// Keep the rows fixed while dragging into or out of white.
		// Saturation only becomes actionable once we have a hue.
		rows = append(rows, lampRow{lampPartSaturation, "water-percent", lampSaturation(), "%", 0, 100, sat})
	}
	if l.White {
		rows = append(rows, lampRow{colorPartWhite, "thermometer", colorWord(0) + " → " + colorWord(1), " K", float64(l.MinK), float64(l.MaxK), float64(l.NowK)})
	}
	if l.Dim {
		level := l.Brightness
		if !t.On {
			level = 0
		}
		rows = append(rows, lampRow{lampPartBrightness, "brightness-6", tr("brightness"), "%", 0, 100, float64(level)})
	}
	if len(t.Presets) > 0 {
		rows = append(rows, lampRow{kind: lampPartKey})
	}
	return rows, t
}

// Keep each control and its label visible even on short, wide Panels.
func (r *renderer) tessLampSheet(v *lampView) {
	if v.settings {
		r.tessLampSettings(v)
		return
	}
	if v.listing {
		r.tessLampList(v)
		return
	}
	rows, t := v.rows()
	p := r.tessPalette()
	if c, ok := tessLightColor(t); ok {
		p.accent = tessLegible(c, p.card, p)
		p.active = p.accent
	}
	// A header with a single way back leaves the height for controls.
	// A touch outside the card still dismisses it.
	washOver(r.dst, r.dst.Rect, color.RGBA{0, 0, 0, 200})
	short := min(r.w, r.h)
	pad := min(28, max(6, short/40))
	gap := max(3, pad/2)
	header := max(32, min(88, short/9))
	standing := t.Lamp.Dim && !t.Lamp.Color && !t.Lamp.White
	side := len(t.Presets) > 0 && !standing && 2*r.w >= 3*r.h && r.w >= 480
	if side {
		rows = rows[:len(rows)-1]
	}
	cols := 1
	if r.w >= 2*r.h && len(rows) > 2 && r.w >= 640 && r.h < 450 {
		cols = 2
	}
	count := max(1, (len(rows)+cols-1)/cols)
	width := min(r.w-2*pad, 960+200*(cols-1))
	ideal := count*min(152, max(86, short/6)) + (count-1)*gap
	if standing || len(rows) == 0 {
		ideal = min(640, max(220, short*3/4))
		width = min(width, 680)
	}
	bodyH := min(r.h-pad*4-header-gap, max(130, ideal))
	height := bodyH + header + 2*pad + gap
	outer := image.Rect(0, 0, width, height).Add(image.Pt((r.w-width)/2, (r.h-height)/2))
	r.card(outer, min(float64(pad)*1.25, p.rad), p.card)
	b := outer.Inset(pad)
	top := image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+header)
	body := image.Rect(b.Min.X, top.Max.Y+gap, b.Max.X, b.Max.Y)
	var zones []colorZone
	add := func(a image.Rectangle, k int, id string) {
		zones = append(zones, colorZone{r: a, kind: k, key: id, lamp: v.owner})
	}
	back := image.Rect(top.Min.X, top.Min.Y, top.Min.X+header, top.Max.Y)
	control := lerp(p.card, p.text, .1)
	r.roundFill(back, float64(header)/2, control, control)
	r.tessKeyIcon("arrow-left", back, header*3/5, p.text)
	add(back, colorPartDone, "")
	power := image.Rect(top.Max.X-header, top.Min.Y, top.Max.X, top.Max.Y)
	c := control
	ink, key := p.text, "on"
	if v.tile.On {
		c, ink, key = p.active, tessChoiceInk(p.active, p), "off"
	}
	r.roundFill(power, float64(header)/2, c, c)
	r.tessKeyIcon("power", power, header*3/5, ink)
	add(power, lampPartKey, key)
	name := image.Rect(back.Max.X+gap, top.Min.Y, power.Min.X-gap, top.Max.Y)
	if v.menu != nil {
		key := image.Rect(name.Max.X-header, name.Min.Y, name.Max.X, name.Max.Y)
		r.roundFill(key, float64(header)/2, control, control)
		r.tessKeyIcon("tune", key, header*3/5, p.text)
		add(key, lampPartSettings, lampMenuKey(v.menu, 0))
		name.Max.X = key.Min.X - gap
	}
	if len(v.members) > 0 {
		w := min(max(tessMinKey, name.Dx()/3), header*2)
		key := image.Rect(name.Max.X-w, name.Min.Y, name.Max.X, name.Max.Y)
		r.roundFill(key, float64(header)/2, control, control)
		icon := key
		if w >= header*3/2 {
			icon.Max.X = key.Min.X + header
			r.tessLine(image.Rect(icon.Max.X-gap, key.Min.Y, key.Max.X-gap, key.Max.Y), strconv.Itoa(len(v.members)), header/2, true, p.text)
		}
		r.tessKeyIcon("lightbulb-group", icon, header*3/5, p.text)
		add(key, lampPartMembers, "")
		name.Max.X = key.Min.X - gap
	}
	if v.parentName != "" && name.Dy() >= 44 {
		r.tessLine(tessBand(name, 0, 38), v.parentName, min(24, header/3), false, p.sub)
		name = tessBand(name, 38, 100)
	}
	r.tessLine(name, t.Name, min(48, header*3/5), true, p.text)
	presets := func(a image.Rectangle, tile tessera.Placed) {
		for _, k := range r.tessPresetKeys(a, tile, p, p.card) {
			add(k.r, lampPartKey, k.ctl)
		}
	}
	switch {
	case side:
		n := len(t.Presets)
		size := min((body.Dy()-(n-1)*gap)/n, body.Dx()/5, 132)
		y := body.Min.Y + (body.Dy()-size*n-gap*(n-1))/2
		for i := range t.Presets {
			one := t
			one.Presets = t.Presets[i : i+1]
			presets(image.Rect(body.Max.X-size, y, body.Max.X, y+size), one)
			y += size + gap
		}
		body.Max.X -= size + pad
	case standing && len(t.Presets) > 0:
		h := min(body.Dy()/4, body.Dx()/len(t.Presets), 104)
		presets(image.Rect(body.Min.X, body.Max.Y-h, body.Max.X, body.Max.Y), t)
		body.Max.Y -= h + gap
	}
	switch {
	case standing:
		track := r.standingDimmer(body, rows[0], p, t.Numbers)
		zones = append(zones, colorZone{r: track, kind: lampPartBrightness, lo: 0, hi: 100, lamp: v.owner, vertical: true})
	case len(rows) == 0:
		badge := tessBand(body, 4, 76)
		s := min(badge.Dx(), badge.Dy())
		x := badge.Min.X + (badge.Dx()-s)/2
		status := body
		if t.Icon != "" {
			r.tessLampBadge(image.Rect(x, badge.Min.Y, x+s, badge.Min.Y+s), t, p, p.card)
			status = tessBand(body, 77, 100)
		}
		r.tessLine(status, t.Value, min(56, body.Dy()/5), true, p.text)
	default:
		xstep, ystep := (body.Dx()+gap)/cols, (body.Dy()+gap)/count
		for i, row := range rows {
			pos := body.Min.Add(image.Pt((i%cols)*xstep, (i/cols)*ystep))
			at := image.Rectangle{Min: pos, Max: pos.Add(image.Pt(xstep-gap, ystep-gap))}
			if i == len(rows)-1 && i%cols == 0 {
				at.Max.X = body.Max.X
			}
			if row.kind == lampPartKey {
				presets(at, t)
				continue
			}
			track, hit := r.tessLampTrack(at, t, row, p)
			if row.kind == lampPartSaturation && v.tile.HS == nil {
				continue
			}
			zones = append(zones, colorZone{r: track, hit: hit, kind: row.kind, lo: row.lo, hi: row.hi, lamp: v.owner})
		}
	}
	r.setColor(zones, outer)
}

// A dim-only bulb gets a large fader, including on a tall, narrow display.
func (r *paint) standingDimmer(b image.Rectangle, row lampRow, p dashPal, numbers tessera.NumberFormat) image.Rectangle {
	label := tessBand(b, 79, 100)
	text := "—"
	if row.value >= 0 {
		text = numbers.Percent(int(row.value))
	}
	r.tessLine(label, text, min(80, max(18, label.Dy()*3/4)), true, p.text)
	area := tessBand(b, 1, 76)
	width := min(area.Dx()*2/3, max(44, area.Dy()/2))
	x := area.Min.X + (area.Dx()-width)/2
	track := image.Rect(x, area.Min.Y, x+width, area.Max.Y)
	c := lerp(p.card, p.active, .18)
	rad := float64(min(width, area.Dy())) * .22
	r.roundFill(track, rad, c, c)
	if row.value > 0 {
		fill := track
		fill.Min.Y = track.Max.Y - max(2, track.Dy()*int(row.value)/100)
		// Clip the same rounded track at the level. A short rounded
		// rectangle of its own would protrude past the bottom corners.
		dst := r.dst
		r.dst = dst.SubImage(fill).(*image.RGBA)
		r.roundFill(track, rad, p.active, lerp(p.active, p.card, .2))
		r.dst = dst
	}
	if row.value < 0 {
		return track
	}
	handle := max(3, width/16)
	mark := image.Rect(x+width/4, area.Min.Y, x+width*3/4, area.Min.Y+handle)
	mark = mark.Add(image.Pt(0, (area.Dy()-handle)*max(0, 100-max(int(row.value), 0))/100))
	// The mark can straddle the fill, even at the bottom of a short
	// track. Keep a light core and a dark rim at both ends.
	r.roundFill(mark, float64(handle)/2, rgb(0x181a1d), rgb(0x181a1d))
	r.roundFill(mark.Inset(max(1, handle/5)), float64(handle)/2, rgb(0xffffff), rgb(0xffffff))
	return track
}

// The measured track runs between the two thumb centers. Its hit area
// also includes both end caps and vertical padding, but no caption.
func (r *paint) tessLampTrack(b image.Rectangle, t tessera.Placed, row lampRow, p dashPal) (track, hit image.Rectangle) {
	bg := lerp(p.card, p.text, .065)
	h := b.Dy()
	r.roundFill(b, float64(min(20, h/5)), bg, bg)
	pad := min(26, max(6, h/5))
	show := row.value >= row.lo && row.value <= row.hi
	text := "—"
	if show {
		text = t.Numbers.Label(strconv.Itoa(int(math.Round(row.value))), row.unit)
	}
	px := min(30, max(14, h/4))
	hit = b
	label := b
	label.Min.X += min(pad, b.Dx()/16)
	label.Max.X -= min(pad, b.Dx()/16)
	compact := h < 48
	if !compact {
		label.Max.Y = label.Min.Y + min(h-32, h*45/100)
		hit.Min.Y = label.Max.Y
	}
	right := label
	right.Min.X = right.Max.X - min(label.Dx()/3, px*4)
	r.tessLine(right, text, px, true, p.text)
	left := label
	left.Max.X = right.Min.X - 2
	if compact {
		// A short row cannot stack a readable label above a touch band.
		// Keep its icon and value on opposite sides of the slider.
		left.Max.X = left.Min.X + min(34, h)
		r.tessKeyIcon(row.icon, left, h*2/3, p.text)
		if label.Dx() >= 340 {
			name := image.Rect(left.Max.X+3, left.Min.Y, left.Max.X+114, left.Max.Y)
			r.tessLabel(name, row.label, px, false, p.text, false)
			left.Max.X = name.Max.X
		}
		hit.Min.X = left.Max.X + 3
		hit.Max.X = right.Min.X - 3
		pad = (h+3)/4 + 1 // keep both rounded ends inside the hit area
	} else {
		// At portrait widths give the words room before the decorative icon.
		if label.Dy() >= 16 && left.Dx()-label.Dy() >= 120 {
			icon := image.Rect(left.Min.X, left.Min.Y, left.Min.X+label.Dy(), left.Max.Y)
			r.tessKeyIcon(row.icon, icon, min(36, label.Dy()*3/4), p.text)
			left.Min.X = icon.Max.X + pad/3
		}
		r.tessLabel(left, row.label, px, false, p.text, false)
	}
	track = hit
	track.Min.X += pad
	track.Max.X -= pad
	band := tessBand(track, 25, 75)
	cy := float64(band.Min.Y+band.Max.Y) / 2
	rad := float64(band.Dy()) / 2
	span := float64(max(track.Dx()-1, 1))
	value := tessFrac(row.value, row.lo, row.hi)
	tint := func(f float64) color.RGBA {
		switch row.kind {
		case colorPartWhite:
			return lerp(kelvinRGB(row.lo+(row.hi-row.lo)*f), color.RGBA{170, 213, 255, 255}, f*f*.55)
		case colorPartHue:
			return hueRGB(f * 360)
		case lampPartSaturation:
			if !show {
				return lerp(bg, p.text, .12)
			}
			return lerp(color.RGBA{255, 255, 255, 255}, hueRGB(t.HS[0]), f)
		default:
			if show && f <= value {
				return p.active
			}
			return lerp(bg, p.text, .17)
		}
	}
	// The track ends are outside the measured span. Its first and last
	// pixels, and the center of the thumb at each endpoint, are reachable.
	r.aaDisc(float64(band.Min.X), cy, rad, tint(0))
	r.aaDisc(float64(band.Max.X), cy, rad, tint(1))
	for x := band.Min.X; x < band.Max.X; x++ {
		c := tint(float64(x-band.Min.X) / span)
		r.fillRect(image.Rect(x, band.Min.Y, x+1, band.Max.Y), c)
	}
	if show {
		x := float64(band.Min.X) + value*span
		mark := min(float64(pad)-.5, rad*1.35)
		r.aaDisc(x, cy, mark, color.RGBA{28, 31, 36, 255})
		r.aaDisc(x, cy, mark*.91, color.RGBA{255, 255, 255, 255})
		r.aaDisc(x, cy, mark*.72, tint(value))
	}
	return track, hit
}
