//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Draw only the routes the Energy snapshot accounts for. The power
// totals alone cannot tell how much a given source sent to each destination.
type powerDiagram struct {
	*paint
	pal                     dashPal
	base                    color.RGBA
	radius, caption, column int
	lines, packedHome       bool
	when                    time.Time
	numbers                 tessera.NumberFormat
	hit                     func(image.Rectangle, string)
}

type powerPoint struct{ x, y float64 }

func (a powerPoint) add(b powerPoint) powerPoint { return powerPoint{a.x + b.x, a.y + b.y} }
func (a powerPoint) sub(b powerPoint) powerPoint { return powerPoint{a.x - b.x, a.y - b.y} }
func (a powerPoint) scale(k float64) powerPoint  { return powerPoint{a.x * k, a.y * k} }
func (a powerPoint) length() float64             { return math.Hypot(a.x, a.y) }

func (r *paint) tessPowerDiagram(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, now time.Time, hit func(image.Rectangle, string)) bool {
	q := t.Face.Power
	if q.Sources < 1 || q.Sources > 7 || len(q.Flows) != 7 || len(q.Watts) != 6 {
		return false
	}
	for _, w := range q.Flows {
		if w == nil || *w < 0 {
			return false
		}
	}
	for _, w := range q.Watts {
		if w < 0 {
			return false
		}
	}
	d := powerDiagram{paint: r, pal: p, base: card, lines: t.Face.Style == "lines", when: now, numbers: t.Numbers, hit: hit}
	if len(q.Equipment) == 0 {
		if src := powerSources(q); len(src) == 1 || q.Sources == 2 {
			home := q.Home
			if home == "" {
				home = t.Name
			}
			return d.pair(b, home, q, src)
		}
	}
	if min(b.Dx(), b.Dy()) < 192 || max(b.Dx(), b.Dy()) < 256 {
		return false
	}
	// Three ranks of circles. A fourth column is useful only when we
	// can keep the individual load labels readable. Transpose the nodes
	// in portrait but keep the lettering and controls upright.
	cols := 3
	portrait := b.Dy() > b.Dx()
	long := max(b.Dx(), b.Dy())
	if len(q.Equipment) > 2 && long >= 400 {
		cols = 4
	}
	nx, ny := cols, 3
	if portrait {
		nx, ny = ny, nx
	}
	dx := b.Dx() / nx
	capH := max(18, min(38, b.Dy()/(ny*6)))
	rad := min(125, dx*2/5, (b.Dy()-ny*capH-10)/(2*ny+1))
	if rad < 23 || dx < 64 {
		return false
	}
	d.radius, d.caption, d.column = rad, capH, dx
	center := func(col, row int) powerPoint {
		if portrait {
			col, row = row, col
		}
		x := b.Min.X + (2*col+1)*b.Dx()/(2*nx)
		pad := rad + capH + 4
		y := b.Min.Y + pad + row*(b.Dy()-2*pad)/(ny-1)
		return powerPoint{float64(x), float64(y)}
	}
	sun, grid, battery, home := center(1, 0), center(0, 1), center(1, 2), center(2, 1)
	a := float64(rad) * .39
	// Offset each line where it meets a node. Parallel paths between
	// the same endpoints have distinct lanes in the center corridor.
	cross := func(s, e powerPoint, vertical, horizontal float64, watts float64, key string) {
		v, h := powerPoint{vertical * a, 0}, powerPoint{0, horizontal * a}
		if portrait {
			v.x, v.y = v.y, v.x
			h.x, h.y = h.y, h.x
		}
		from, to := s.add(v), e.add(h)
		bend := powerPoint{from.x, to.y}
		if portrait {
			bend = powerPoint{to.x, from.y}
		}
		d.connect(from, bend, to, watts, key)
	}
	solar, in, storage := q.Sources&1 != 0, q.Sources&2 != 0, q.Sources&4 != 0
	flows := q.Flows
	if solar && in {
		cross(sun, grid, -1, -1, *flows[1], "return")
	}
	if solar && storage {
		d.connect(sun, sun, battery, *flows[2], "charge")
	}
	if solar {
		cross(sun, home, 1, -1, *flows[0], "solar")
	}
	if in {
		d.connect(grid, grid, home, *flows[3], "grid")
	}
	if storage {
		if in {
			if *flows[4] > 0 {
				cross(battery, grid, -1, 1, -*flows[4], "charge")
			}
			if *flows[6] > 0 || *flows[4] == 0 {
				cross(battery, grid, -1, 1, *flows[6], "return")
			}
		}
		cross(battery, home, 1, 1, *flows[5], "battery")
	}
	n := min((cols-2)*2, len(q.Equipment))
	for i, row := range q.Equipment[:n] {
		dest := center(2+i/2, (i%2)*2)
		name, key, icon, target := row.Name, energyColor(i), row.Icon(), ""
		var label string
		var value float64
		if i == n-1 && n < len(q.Equipment) {
			name, icon, target = energyWord("devices"), "view-grid", "devices"
			label = "+" + strconv.Itoa(len(q.Equipment)-i)
		} else {
			if name == "" {
				continue
			}
			if strings.HasPrefix(row.Entity, "sensor.") {
				target = "device:" + row.Entity
			}
			label = "—"
			if row.Watts != nil && *row.Watts >= 0 {
				value = *row.Watts
				label = d.watts(value)
			}
		}
		side := 0.0
		if i >= 2 {
			side = 1
		}
		cross(dest, home, 0, side*float64(2*(i%2)-1), -value, key)
		d.node(dest, i%2 == 0, key, name, icon, label, "", target)
	}
	if solar {
		d.node(sun, true, "solar", energyWord("solar"), "solar-power", d.watts(q.Watts[0]), "", "solar")
	}
	if in {
		key := "grid"
		if q.Watts[2] > q.Watts[1] {
			key = "return"
		}
		d.node(grid, portrait, key, energyWord("grid"), "transmission-tower", "→ "+d.watts(q.Watts[1]), "← "+d.watts(q.Watts[2]), "")
	}
	if storage {
		key := "battery"
		if q.Watts[4] > q.Watts[3] {
			key = "charge"
		}
		charge := ""
		if c := q.Charge; c != nil && *c >= 0 && *c <= 100 {
			charge = t.Numbers.Label(strconv.Itoa(int(math.Round(*c))), "%")
		}
		left, right := "↑ "+d.watts(q.Watts[3]), "↓ "+d.watts(q.Watts[4])
		if q.Watts[4] > 0 && q.Watts[3] == 0 {
			left, right = right, ""
		}
		if q.Watts[4] == 0 {
			right = ""
		}
		if right == "" {
			right = charge
		}
		d.node(battery, false, key, energyWord("battery"), "battery", left, right, "storage")
	}
	// With a load directly below Home the centre lane is occupied.
	// Keep its reading inside the circle on compact diagrams too.
	d.packedHome = (!portrait && n >= 2) || (portrait && n >= 3)
	d.node(home, false, "home", "", "home", d.watts(q.Watts[5]), "", "")
	total := *flows[0] + *flows[3] + *flows[5]
	if total > 0 && !math.IsInf(total, 0) {
		a0 := -math.Pi / 2
		for i, key := range []string{"solar", "grid", "battery"} {
			angle := 2 * math.Pi * (*flows[[]int{0, 3, 5}[i]] / total)
			if angle > 0 {
				r.aaRing(home.x, home.y, float64(rad), float64(max(3, rad/13)), a0, a0+angle, energyInk(key, p, card))
			}
			a0 += angle
		}
	}
	return true
}

// A single source and the house need only two circles.
func (d *powerDiagram) pair(b image.Rectangle, home string, q *tessera.Power, parts []powerSource) bool {
	vertical := b.Dy() > b.Dx()
	w, h := b.Dx(), b.Dy()
	d.caption = max(18, min(38, h/7))
	d.radius = min(125, w/5, (h-d.caption-10)/2)
	mid := b.Min.Add(b.Max).Div(2)
	mid.Y -= (d.caption + 3) / 2
	offset := image.Pt(min(w/4, d.radius*3), 0)
	d.column = 2 * offset.X
	if vertical {
		d.caption = max(18, min(38, h/12))
		d.column = w
		span := h - 2*(d.caption+4)
		d.radius = min(125, w*2/5, span/5)
		mid.Y = b.Min.Y + h/2
		offset = image.Pt(0, min(span/4, d.radius*3))
		// A single grid reading can move inside the circle to free both
		// captions. Keep room for the flow marker between the two rings
		// and leave long readings in the full-width caption instead.
		const labeled = 45
		room := min(w*2/5, offset.Y-8)
		if q.Sources == 2 && len(parts) == 1 && d.radius < labeled && room >= labeled {
			const inner = 2 * (labeled - labeled/8)
			if f := d.textFacePx(true, 14); f != nil && d.width(f, parts[0].label(d)) <= inner && d.width(f, d.watts(q.Watts[5])) <= inner {
				d.radius = labeled
			}
		}
	}
	// Compact circles have one caption. Keep both grid directions
	// in the summary when two readings cannot fit in the node.
	if d.radius < 21 || d.column < 60 || len(parts) > 1 && d.radius < 45 {
		return false
	}
	first, last := mid.Sub(offset), mid.Add(offset)
	from := powerPoint{float64(first.X), float64(first.Y)}
	to := powerPoint{float64(last.X), float64(last.Y)}
	src := parts[0]
	flow := *q.Flows[src.route]
	d.connect(from, from, to, flow, src.key)
	value, other := src.label(d), ""
	if len(parts) > 1 {
		other = parts[1].label(d)
	} else if src.sharesHome(q.Watts[5]) && flow == src.watts {
		value = ""
	}
	title := energyWord(src.key)
	if src.view == "storage" {
		title = energyWord("battery")
		if q.Charge != nil && *q.Charge >= 0 && *q.Charge <= 100 {
			level := d.numbers.Percent(int(math.Round(*q.Charge)))
			if value == "" {
				value = level
			} else {
				title += " · " + level
			}
		}
	}
	d.node(from, vertical, src.key, title, src.icon, value, other, src.view)
	key := "home"
	if flow > 0 {
		key = src.key
	}
	d.node(to, false, key, home, "home", d.watts(q.Watts[5]), "", "")
	return true
}

func (d *powerDiagram) watts(v float64) string {
	if v >= 1000 {
		text := strconv.FormatFloat(v/1000, 'f', 2, 64)
		return d.numbers.Label(strings.TrimRight(strings.TrimRight(text, "0"), "."), " kW")
	}
	return d.numbers.Label(strconv.FormatFloat(v, 'f', 0, 64), " W")
}

// An ellipsis on a reading can hide its unit or change its meaning.
// Try the two smaller text sizes before truncating a numeric label.
func (r *paint) powerReading(b image.Rectangle, text string, px int, bold bool, ink color.RGBA) {
	if f := r.textFacePx(bold, 16); f != nil && r.width(f, text) > b.Dx() {
		px = min(px, 14)
		if f := r.textFacePx(bold, 12); f != nil && r.width(f, text) > b.Dx() {
			text = strings.ReplaceAll(text, " ", "")
			if r.width(f, text) > b.Dx() {
				text = "—"
			}
		}
	}
	r.tessLine(b, text, px, bold, ink)
}

func (d *powerDiagram) node(pt powerPoint, above bool, key, title, icon, value, other, target string) {
	x, y, r := int(pt.x), int(pt.y), d.radius
	hue := energyInk(key, d.pal, d.base)
	d.aaDisc(pt.x, pt.y, float64(r), d.base)
	d.aaRing(pt.x, pt.y, float64(r), float64(max(2, r/21)), 0, 2*math.Pi, hue)
	rect := image.Rect(x-r, y-r, x+r, y+r)
	if target != "" {
		d.hit(rect, target)
	}
	label := image.Rect(x-d.column/2+1, y+r+3, x+d.column/2-1, y+r+d.caption+3)
	if above {
		label = label.Sub(image.Pt(0, 2*r+d.caption+6))
	}
	if value == "" {
		d.tessKeyIcon(icon, rect, min(104, r), d.pal.text)
		d.tessLine(label, title, min(28, d.caption), false, d.pal.sub)
		return
	}
	if r < 45 {
		// The glyph and signed reading are more useful than a clipped name.
		if key == "home" && d.packedHome {
			d.tessKeyIcon(icon, tessBand(rect, 5, 53), r*3/4, d.pal.text)
			d.powerReading(tessBand(rect.Inset(3), 48, 91), value, min(24, r/2), true, d.pal.text)
			return
		}
		if key == "return" && strings.HasPrefix(other, "←") {
			value = other
		}
		if (key == "battery" || key == "charge") && other != "" {
			both := other + "  " + value
			if face := d.textFacePx(true, 14); face != nil && d.width(face, both) <= label.Dx() {
				value = both
			}
		}
		d.tessKeyIcon(icon, rect, r, d.pal.text)
		d.powerReading(label, value, min(25, d.caption), true, d.pal.text)
		return
	}
	inner := rect.Inset(max(4, r/8))
	top := 52
	if other != "" {
		top = 38
	}
	area := tessBand(inner, 6, top)
	d.tessKeyIcon(icon, area, min(64, area.Dy()*4/5), d.pal.text)
	band := tessBand(inner, top, 85)
	if other != "" {
		band = tessBand(inner, top, 65)
		ink := d.pal.sub
		if strings.HasPrefix(other, "←") {
			ink = energyInk("return", d.pal, d.base)
		}
		d.powerReading(tessBand(inner, 65, 91), other, min(30, r/3), false, ink)
	}
	ink := d.pal.text
	if strings.HasPrefix(value, "→") {
		ink = energyInk("grid", d.pal, d.base)
	}
	d.powerReading(band, value, min(40, r*2/5), true, ink)
	if title != "" {
		d.tessLine(label, title, min(28, d.caption), false, d.pal.sub)
	}
}

// Route a measured flow between two nodes. Negative values run from
// the second endpoint back to the first, along the same elbow.
func (d *powerDiagram) connect(start, bend, end powerPoint, watts float64, key string) {
	if watts < 0 {
		start, end, watts = end, start, -watts
	}
	hue := energyInk(key, d.pal, d.base)
	width := max(1.25, float64(d.radius)/38)
	if watts == 0 {
		hue = lerp(d.base, hue, .30)
	} else if d.lines {
		if watts >= 2000 {
			width *= 2.8
		} else if watts >= 500 {
			width *= 1.9
		}
	}
	u, v := bend.sub(start), end.sub(bend)
	r := float64(d.radius)
	var path [16]powerPoint
	n := 2
	if u.length() < r+2 || v.length() < r+2 {
		delta := end.sub(start)
		if delta.length() <= 2*r {
			return
		}
		inset := delta.scale(r / delta.length())
		path[0], path[1] = start.add(inset), end.sub(inset)
	} else {
		a, b := u.scale(1/u.length()), v.scale(1/v.length())
		s := min(r*.92, u.length()-r, v.length()-r)
		n = len(path)
		path[0], path[n-1] = start.add(a.scale(r)), end.sub(b.scale(r))
		for i := 1; i < n-1; i++ {
			f := float64(i-1) / float64(n-3)
			path[i] = bend.sub(a.scale(s * (1 - f) * (1 - f))).add(b.scale(s * f * f))
		}
	}
	length := 0.0
	for i := 1; i < n; i++ {
		u, v := path[i-1], path[i]
		d.aaLine(u.x, u.y, v.x, v.y, width, hue)
		length += v.sub(u).length()
	}
	if watts <= 0 || length < 6 {
		return
	}
	pos := .5
	if n == 2 && length > 1.6*r {
		// Straight runs cross at the centre. Put fixed arrows to the
		// source side so simultaneous imports and charging stay distinct.
		pos = .25
	}
	if !d.lines {
		// Advance only on existing dashboard frames, with no idle timer.
		period := 6.0 - 4.4*math.Min(1, watts/2000)
		pos = math.Mod(float64(d.when.UnixMilli())/1000/period, 1)
		if pos < 0 {
			pos++
		}
	}
	dist := length * pos
	for i := 1; i < n; i++ {
		start := path[i-1]
		delta := path[i].sub(start)
		span := delta.length()
		if span <= 0 {
			continue
		}
		if dist > span {
			dist -= span
			continue
		}
		p := start.add(delta.scale(dist / span))
		if !d.lines {
			d.aaDisc(p.x, p.y, min(8, r*.105, length/4), hue)
			return
		}
		size := math.Min(length/3, math.Min(r*.33, 19))
		tip := delta.scale(size / span)
		across := powerPoint{-tip.y, tip.x}.scale(.46)
		a, b := p.add(tip.scale(.48)), p.sub(tip.scale(.39))
		for _, side := range []powerPoint{b.add(across), b.sub(across)} {
			d.aaLine(a.x, a.y, side.x, side.y, max(2, width), hue)
		}
		return
	}
}
