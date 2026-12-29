//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

func windowNames() (position, tilt string) {
	names := map[string][2]string{
		"de": {"Position", "Neigung"}, "es": {"Posición", "Inclinación"}, "fr": {"Position", "Inclinaison"},
		"it": {"Posizione", "Inclinazione"}, "pt": {"Posição", "Inclinação"}, "ru": {"Положение", "Наклон"},
	}
	if labels, ok := names[screenLang()]; ok {
		return labels[0], labels[1]
	}
	return "Position", "Tilt"
}

// Readings and active controls are independent. A garage door can report a
// percentage while allowing only a confirmed open and a direct close.
func (r *paint) tessWindowCard(p *tessera.Panel, rev string, adj dashAdjusting, pal dashPal, now time.Time) {
	t := p.Tile
	c := tessInfo{paint: r, p: p, rev: rev, pal: pal, gap: max(5, min(18, min(r.w, r.h)/58))}
	if p.Covers != nil && p.Covers.Rows != nil {
		c.coverList(p.Covers, adj)
		r.setDash(c.zones, r.h)
		return
	}
	read := *t.CoverInfo
	if adj.entity == t.Entity {
		switch adj.kind {
		case "position":
			read.Position = adj.value
		case "tilt":
			read.Tilt = adj.value
		}
	}
	position, tilt := windowNames()
	status, ok := locale.State(screenLang(), "cover", t.State)
	if !ok {
		status = t.State
	}
	var badges []infoKey
	if g := p.Covers; g != nil && g.Parent == "" {
		badges = append(badges, infoKey{id: "panel-covers", icon: "blinds-horizontal", text: strconv.Itoa(g.Count)})
	}
	if read.Battery >= 0 {
		badges = append(badges, infoKey{icon: "battery", text: t.Numbers.Percent(read.Battery), active: read.Battery < 20})
	}
	if len(t.Controls) == 1 && t.Controls[0] == "cover-status" {
		// Keep each reading separate from the state, even on a narrow
		// screen. No tracks or motor keys on a status-only card.
		b := c.header(t.Name, badges...)
		c.card(b, pal.rad, pal.card)
		b = b.Inset(c.gap)
		if read.Position >= 0 || read.Tilt >= 0 {
			main, sample := tessBand(b, 64, 100), tessBand(b, 64, 100)
			if read.Position >= 0 && read.Tilt >= 0 {
				main.Max.X, sample.Min.X = r.w/2-c.gap, r.w/2+c.gap
			}
			if read.Position >= 0 {
				c.windowLabel(main, position, read.Position)
			}
			if read.Tilt >= 0 {
				c.windowLabel(sample, tilt, read.Tilt)
			}
			b = tessBand(b, 0, 63)
		}
		c.pal.accent = tessSignal(t, pal, pal.card)
		c.windowSymbol(tessBand(b, 0, 63))
		c.tessLine(tessBand(b, 63, 100), status, min(72, b.Dy()/4), true, pal.text)
		r.setDash(c.zones, r.h)
		return
	}
	if read.Position >= 0 {
		status += " · " + t.Numbers.Percent(int(math.Round(read.Position)))
	}
	if read.Tilt >= 0 && (r.w >= 360 || read.Position < 0) {
		status += " · " + tilt + " " + t.Numbers.Percent(int(math.Round(read.Tilt)))
	}
	if t.Confirm {
		status = t.Value
	}
	if g := p.Covers; g != nil && g.Parent != "" && r.w >= 480 {
		status = g.Parent + " · " + status
	}
	b := c.statusHeader(t.Name, status, badges...)
	fabric := windowFabric(t, false)
	c.pal.accent = tessLegible(fabric, pal.card, pal)
	b = c.windowMotors(b)
	c.card(b, min(pal.rad, float64(min(b.Dx(), b.Dy())/7)), pal.card)
	pad := min(c.gap*3, max(5, b.Dx()/24))
	b.Min.X += pad
	b.Max.X -= pad
	b.Min.Y += c.gap
	b.Max.Y -= c.gap
	if t.Face == nil || t.Face.Window == nil || t.Level == nil && t.Tilt == nil {
		c.windowSymbol(b)
		r.setDash(c.zones, r.h)
		return
	}
	// Keep both percentages visible even on the smallest Panel canvas.
	main, sample := b, b
	if t.Tilt != nil && t.Level != nil {
		sample.Min.X = b.Max.X - max(58, b.Dx()/4)
		main.Max.X = sample.Min.X - c.gap*2
	}
	f := t.Face
	w := f.Window
	angle := w.Tilt
	if read.Tilt >= 0 {
		angle = w.SlatOpening(read.Tilt)
	}
	if t.Level != nil {
		at := c.windowLabel(main, position, read.Position)
		moving := (t.State == "opening" || t.State == "closing") && !(adj.entity == t.Entity && adj.kind == "position")
		ink := fabric
		if moving {
			ink = lerp(ink, pal.card, .55)
		}
		sideways := w.Closes == "left" || w.Closes == "right" || w.Closes == "sides"
		switch {
		case sideways:
			c.tessDrapes(at, f, pal.card, read.Position, ink, moving, now, func(hit, track image.Rectangle, left bool) {
				c.windowTrack(hit, track, t.Level, false, left)
			})
		default:
			reverse := (w.Closes == "bottom") != (w.Kind == "awning")
			var track image.Rectangle
			if f.Style == "flat" {
				track = c.flatShade(at, read.Position, reverse, moving, ink)
			} else {
				if w.Closes == "top" && (w.Kind == "blind" || w.Kind == "" && angle >= 0) {
					c.tessBlind(at, f, pal.card, ink, read.Position, angle, false, now)
				} else {
					pal.accent = ink
					c.tessWindow(at, t, pal, pal.card, now, adj)
				}
				track = c.tessWindowGrip(at, read.Position, reverse, false, moving)
			}
			c.windowTrack(at, track, t.Level, true, reverse)
		}
	}
	if t.Tilt != nil {
		at := c.windowLabel(sample, tilt, read.Tilt)
		ink := windowFabric(t, true)
		c.pal.accent = tessLegible(ink, pal.card, pal)
		// The visible blades use the calibrated angle. The independent
		// rail and the command always use the raw motor percentage.
		var track image.Rectangle
		if f.Style == "flat" {
			track = c.flatTilt(at, read.Tilt, ink)
		} else {
			c.tessBlind(at, f, pal.card, ink, 0, angle, true, now)
			track = c.tessWindowGrip(at, read.Tilt, false, true, false)
		}
		c.windowTrack(at, track, t.Tilt, true, false)
	}
	r.setDash(c.zones, r.h)
}

func (c *tessInfo) windowTrack(hit, track image.Rectangle, l *tessera.Level, vertical, reverse bool) {
	c.hit(hit, "slider")
	z := &c.zones[len(c.zones)-1]
	z.adjust = &dashboard.Adjust{Entity: z.entity, Kind: l.Kind, Min: l.Min, Max: l.Max, Value: l.Value, Step: l.Step}
	z.tessTrack, z.tessVertical, z.tessReverse = track, vertical, reverse
}

func (c *tessInfo) windowLabel(b image.Rectangle, name string, v float64) image.Rectangle {
	label := b
	label.Min.Y = b.Max.Y - min(68, max(38, b.Dy()/8))
	c.tessLine(tessBand(label, 0, 58), c.p.Tile.Numbers.Percent(int(math.Round(v))), 36, true, c.pal.text)
	c.tessLine(tessBand(label, 58, 100), name, 20, false, c.pal.sub)
	b.Max.Y = label.Min.Y - c.gap/2
	return b
}

func (c *tessInfo) windowSymbol(b image.Rectangle) {
	p := c.pal
	t := c.p.Tile
	if t.Confirm {
		p.accent = tessLegible(swatches["red"], p.card, p)
		c.tessLine(tessBand(b, 74, 100), t.Value, 28, true, p.accent)
		b = tessBand(b, 0, 72)
	}
	center := b.Min.Add(b.Max).Div(2)
	radius := min(84, min(b.Dx(), b.Dy())/3)
	c.aaDisc(float64(center.X), float64(center.Y), float64(radius), lerp(p.card, p.accent, .2))
	c.tessKeyIcon(t.Icon, b, radius, p.accent)
}

// The main motor and the slats can have different sets of supported
// actions. Keep them in separate groups and carry the disabled identifier
// through touch-up so an endpoint cannot be reactivated under a finger.
func (c *tessInfo) windowMotors(b image.Rectangle) image.Rectangle {
	t := c.p.Tile
	main, slats := t.Keys["buttons"], t.Keys["tilt"]
	if len(slats) == 0 {
		slats = t.Keys["tilt-buttons"]
	}
	n := len(main) + len(slats)
	if n == 0 {
		return b
	}
	side := c.w >= 2*c.h && c.h <= 600
	gap := c.gap
	height := max(32, min(88, min(c.w, c.h)/10))
	if side {
		// One vertical rail per motor leaves the entire height for travel.
		for _, keys := range [][]tessera.ControlKey{slats, main} {
			if len(keys) == 0 {
				continue
			}
			rail := b
			rail.Min.X = rail.Max.X - height*2
			b.Max.X = rail.Min.X - gap
			h := min(height, (rail.Dy()+gap)/len(keys)-gap)
			y := (rail.Min.Y + rail.Max.Y - len(keys)*(h+gap) + gap) / 2
			for _, key := range keys {
				c.motorKey(image.Rect(rail.Min.X, y, rail.Max.X, y+h), key)
				y += h + gap
			}
		}
		return b
	}
	row := b
	row.Min.Y = row.Max.Y - height
	b.Max.Y = row.Min.Y - gap
	// Group each motor's keys under its own slider on landscape displays.
	if len(main) > 0 && len(slats) > 0 {
		secondary := row
		secondary.Min.X = row.Max.X - max(row.Dx()/4, len(slats)*(32+gap)-gap)
		row.Max.X = secondary.Min.X - 2*gap
		c.windowKeys(secondary, slats)
	} else if len(main) == 0 {
		main = slats
	}
	c.windowKeys(row, main)
	return b
}

func (c *tessInfo) windowKeys(at image.Rectangle, keys []tessera.ControlKey) {
	if len(keys) == 0 {
		return
	}
	gap := c.gap
	width := min((at.Dx()+gap)/len(keys)-gap, at.Dy()*4)
	x := (at.Min.X + at.Max.X - len(keys)*(width+gap) + gap) / 2
	for _, key := range keys {
		c.motorKey(image.Rect(x, at.Min.Y, x+width, at.Max.Y), key)
		x += width + gap
	}
}

func (c *tessInfo) motorKey(b image.Rectangle, key tessera.ControlKey) {
	pal := c.pal
	id := key.ID
	if key.Disabled {
		id = "disabled:" + id
		c.pal.text = lerp(pal.card, pal.sub, .55)
	}
	k := infoKey{id: id, icon: key.Icon, active: key.Lit && !key.Disabled}
	if id == "open" && c.p.Tile.Confirm {
		c.pal.accent = tessLegible(swatches["red"], pal.card, pal)
		k.active = true
		k.text = confirmLabel(c.p.Tile.Entity)
	}
	c.button(b, k)
	c.pal = pal
}

// A flat cover deliberately omits the sky and fabric. The fill and grip
// share the same track, including at the two ends of travel.
func (c *tessInfo) flatShade(b image.Rectangle, value float64, reverse, moving bool, cloth color.RGBA) image.Rectangle {
	radius := max(4, min(36, min(b.Dx(), b.Dy())/8))
	rail := lerp(c.pal.card, cloth, .22)
	c.roundFill(b, float64(radius), rail, rail)
	track := b
	track.Min.Y += radius
	track.Max.Y -= radius
	v := tessFrac(value, 0, 100)
	if !reverse {
		v = 1 - v
	}
	y := track.Min.Y + int(math.Round(float64(track.Dy()-1)*v))
	fill := b
	if reverse {
		fill.Min.Y = y - radius
	} else {
		fill.Max.Y = y + radius
	}
	c.roundFill(fill, float64(radius), cloth, cloth)
	if !moving {
		grip := tessLegible(c.pal.text, cloth, c.pal)
		c.aaLine(float64(b.Min.X+b.Dx()/3), float64(y), float64(b.Max.X-b.Dx()/3), float64(y), float64(max(2, radius/5)), grip)
	}
	return track
}

// A flat slat control shows an edge-on view of the blades. The grip is
// always at the motor position, including on blinds open in the middle.
func (c *tessInfo) flatTilt(b image.Rectangle, value float64, cloth color.RGBA) image.Rectangle {
	base := lerp(c.pal.card, cloth, .2)
	radius := max(4, min(24, min(b.Dx(), b.Dy())/8))
	c.roundFill(b, float64(radius), base, base)
	count := min(10, max(2, b.Dy()/44))
	size := float64(min(b.Dx()/3, b.Dy()/count)) / 3
	x := float64(b.Min.X+b.Max.X) / 2
	angle := windowTiltAngle(c.p.Tile, value)
	dx, dy := size*math.Cos(angle), size*math.Sin(angle)
	for j := 0; j < count; j++ {
		y := float64(b.Min.Y) + float64(b.Dy())*(float64(j)+.5)/float64(count)
		c.aaLine(x-dx, y-dy, x+dx, y+dy, max(2, size/3), lerp(base, cloth, .45))
	}
	track := b
	track.Min.Y += radius
	track.Max.Y -= radius
	y := float64(track.Max.Y-1) - float64(track.Dy()-1)*tessFrac(value, 0, 100)
	c.aaLine(x-float64(b.Dx())*.28, y, x+float64(b.Dx())*.28, y, max(4, float64(radius)/2), c.pal.accent)
	return track
}

// A split curtain has two independent hit boxes, each mapped over the
// full travel of one panel. Both still address the same HA position.
func (r *paint) tessDrapes(b image.Rectangle, f *tessera.Face, card color.RGBA, position float64, cloth color.RGBA, moving bool, now time.Time, add func(image.Rectangle, image.Rectangle, bool)) {
	pane, frame := r.tessWindowPane(b, f, card, cloth, now)
	top := max(2, min(16, pane.Dy()/18))
	r.roundFill(image.Rect(pane.Min.X, pane.Min.Y, pane.Max.X, pane.Min.Y+top), float64(top)/2, frame, frame)
	side := func(hit image.Rectangle, left bool) {
		track := hit.Intersect(pane)
		radius := min(28, max(5, min(track.Dy(), track.Dx())/10))
		track.Min.X += radius + 1
		track.Max.X -= radius + 1
		x := int(math.Round(float64(track.Dx()-1) * tessFrac(position, 0, 100)))
		if left {
			x = track.Max.X - 1 - x
		} else {
			x += track.Min.X
		}
		panel := hit.Intersect(pane)
		panel.Min.Y += top / 2
		if left {
			panel.Max.X = x
		} else {
			panel.Min.X = x
		}
		edge := lerp(cloth, card, .35)
		if f.Style == "flat" {
			edge = cloth
		}
		r.roundFill(panel, 2, cloth, edge)
		if f.Style != "flat" {
			step := max(4, min(32, panel.Dx()/8))
			for u := panel.Min.X; u < panel.Max.X; u += step {
				w := min(step/3, panel.Max.X-u)
				r.roundFill(image.Rect(u, panel.Min.Y, u+w, panel.Max.Y), 1, edge, cloth)
			}
		}
		if !moving {
			y := (pane.Min.Y + pane.Max.Y) / 2
			r.aaDisc(float64(x), float64(y), float64(radius), color.RGBA{247, 247, 248, 255})
			r.tessKeyIcon("unfold-more-vertical", image.Rect(x-radius, y-radius, x+radius, y+radius), radius*3/2, color.RGBA{57, 58, 68, 255})
		}
		add(hit, track, left)
	}
	if f.Window.Closes == "sides" {
		x := (b.Min.X + b.Max.X) / 2
		side(image.Rect(b.Min.X, b.Min.Y, x, b.Max.Y), true)
		side(image.Rect(x, b.Min.Y, b.Max.X, b.Max.Y), false)
	} else {
		side(b, f.Window.Closes == "left")
	}
}
