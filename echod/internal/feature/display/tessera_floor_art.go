//go:build !dot && !spot

package display

import (
	"image"
	"math"
)

// Offset, bevelled planks. The same grain and flecks stay put from one
// frame to the next, even when the robot reverses.
func (r *paint) floorWood(b image.Rectangle, radius int) {
	h := max(13, radius*4/5)
	w := h * 6
	for i, y := 0, b.Min.Y; y < b.Max.Y; i, y = i+1, y+h {
		for j, x := 0, b.Min.X-int(float64(w)*rnd(i, 0)); x < b.Max.X; j, x = j+1, x+w {
			seed := i*79 + j
			tone := lerp(rgb(0x58402e), rgb(0x74543d), rnd(seed, 1))
			board := image.Rect(x, y, x+w, y+h)
			r.vgradient(board, tone, lerp(tone, rgb(0x3d261d), .15))
			r.span(y, x, x+w, lerp(tone, rgb(0x231911), .46))
			r.span(y+1, x+1, x+w, lerp(tone, rgb(0xffdb96), .12))
			r.fillRect(image.Rect(x, y, x+1, y+h), lerp(tone, rgb(0x231911), .42))
			for k := range 8 {
				at := x + 1 + int(float64(w)*.6*rnd(seed, 2+k))
				line := y + 2 + int(float64(h-3)*rnd(seed, 12+k))
				width := int(float64(w) * (.05 + .35*rnd(seed, 22+k)))
				tint := rgb(0x3f2419)
				if k%2 == 0 {
					tint = rgb(0xf1bc77)
				}
				r.span(line, at, min(at+width, x+w), lerp(tone, tint, .08))
			}
		}
	}
}

// The specks and the transparent swath use the same completed segment.
func (p floorPath) stripe(row int) (left, right int, clean bool) {
	if row < 0 || row >= p.rows || row > p.lane && !p.reverse || row < p.lane && p.reverse {
		return 0, 0, false
	}
	left, right = p.left, p.right
	if row == p.lane {
		if row%2 == 0 {
			right = p.end
		} else {
			left = p.end
		}
	}
	return left, right, true
}

func (r *paint) floorSurface(b image.Rectangle, p floorPath, wood bool) {
	tint, dust := rgb(0x009a90), rgb(0xe0d8c8)
	if wood {
		r.floorWood(b, p.radius)
		tint, dust = rgb(0xffda94), rgb(0x1f1209)
	} else {
		r.vgradient(b, rgb(0x34373b), rgb(0x24262a))
	}
	// Leave the surface clear when parked. Unavailable and idle robots
	// have no illustrative lanes.
	if p.lane < 0 {
		return
	}
	for i := range min(260, max(18, b.Dx()*b.Dy()/2900)) {
		x := float64(b.Min.X) + rnd(i, 0)*float64(b.Dx())
		y := float64(b.Min.Y) + rnd(i, 1)*float64(b.Dy())
		row := int(math.Round((y - float64(p.top)) / float64(p.pitch)))
		if left, right, ok := p.stripe(row); ok {
			dx := max(0., float64(left)-x, x-float64(right))
			dy := y - float64(p.top+row*p.pitch)
			if math.Hypot(dx, dy) < float64(p.pitch)/2+2 {
				continue
			}
		}
		r.fxDisc(x, y, .6+rnd(i, 2)*float64(p.radius)/50, dust, .26+.3*rnd(i, 3))
	}
	// A translucent stripe leaves the grain visible. Clip the round ends
	// at their centres so they don't double the opacity of the middle.
	for row := range p.rows {
		left, right, ok := p.stripe(row)
		if !ok {
			continue
		}
		mid := p.top + row*p.pitch
		half := p.pitch / 2
		alpha := uint8(62 + 24*(row%2))
		if wood {
			alpha -= 15
		}
		washOver(r.dst, image.Rect(left, mid-half, right, mid+half), washOf(tint, alpha))
		end := func(x int) { r.fxDisc(float64(x), float64(mid), float64(half), tint, float64(alpha)/255) }
		r.clipped(image.Rect(b.Min.X, mid-half, left, mid+half), func() { end(left) })
		r.clipped(image.Rect(right, mid-half, b.Max.X, mid+half), func() { end(right) })
	}
}

func (r *paint) floorMachine(p floorPath, state string, charging bool) {
	cx, cy, rad := float64(p.center.X), float64(p.center.Y), float64(p.radius)
	rim := max(1., rad*.04)
	// The plinth rests on the left edge, with two exposed contacts.
	x, y := p.home.X-p.radius*3/2, p.home.Y
	dock := image.Rect(x-p.radius/4, y-p.radius*4/5, x+p.radius*2/3, y+p.radius*4/5)
	r.roundShadow(dock, rad*.19, rad*.2, 2, .47)
	r.roundFill(dock, rad*.19, rgb(0x454f59), rgb(0x212730))
	r.roundStroke(dock, rad*.19, rim, rgb(0x667480))
	for _, sign := range []float64{-1, 1} {
		y := float64(y) + sign*rad*.35
		r.aaLine(float64(x)+rad*.43, y, float64(x)+rad*.63, y, rad*.13, rgb(0xd4b378))
	}
	led := rgb(0x82929a)
	if charging {
		led = rgb(0x62edaf)
	}
	r.aaDisc(float64(x)+rad*.24, float64(y), max(1., rad*.055), led)

	// Coordinates on the chassis are in radii along and across its nose.
	// Only the robot turns. The light and shadow stay fixed to the room.
	sin, cos := math.Sincos(p.heading)
	point := func(u, v float64) (float64, float64) {
		return cx + rad*(u*cos-v*sin), cy + rad*(u*sin+v*cos)
	}
	disc := p.disc(p.center)
	r.roundShadow(disc, rad, rad*.3, max(2, p.radius/9), .63)
	for _, a := range []float64{-.08, .59, 1.27} {
		x0, y0 := point(.57, .57)
		x1, y1 := point(.57+.48*math.Cos(a), .57+.48*math.Sin(a))
		r.aaLine(x0, y0, x1, y1, rim, rgb(0x8f9fa6))
	}
	r.roundFill(disc, rad, rgb(0xbdcacf), rgb(0x667682))
	r.aaRing(cx, cy, .94*rad, rim, 0, 2*math.Pi, rgb(0x41515d))
	body := disc.Inset(max(2, p.radius/11))
	r.roundFill(body, float64(body.Dx())/2, rgb(0xf1f5f7), rgb(0xb6c1ca))
	r.aaRing(cx, cy, .83*rad, rim*.72, p.heading-.99, p.heading+.99, rgb(0x8698a3))
	r.aaRing(cx, cy, .94*rad, max(2., rim*2.3), p.heading-.45, p.heading+.45, rgb(0x25323d))
	// An inset light, bright enough to read at the narrowest tile size.
	light := rgb(0x62737d)
	switch state {
	case "cleaning", "returning":
		light = rgb(0x02f0cc)
	case "paused":
		light = rgb(0xffb92c)
	case "error":
		light = rgb(0xff3934)
	}
	x0, y0 := point(.60, -.17)
	x1, y1 := point(.60, .17)
	width := max(1.7, rad*.09)
	r.fxLine(x0, y0, x1, y1, width*3.6, light, .18)
	r.aaLine(x0, y0, x1, y1, width+2, rgb(0x34434e))
	r.aaLine(x0, y0, x1, y1, width, light)
	// Raised lidar turret, with a darker sensor window and a glass glint.
	tx, ty := point(-.18, 0)
	r.fxDisc(tx, ty+.055*rad, rad*.37, rgb(0x4c5c68), .28)
	r.aaDisc(tx, ty, rad*.35, rgb(0x62737e))
	r.aaDisc(tx, ty, rad*.30, rgb(0xf4f7f8))
	r.aaDisc(tx, ty+.020*rad, rad*.26, rgb(0xd3dce1))
	sx, sy := point(-.04, 0)
	r.aaDisc(sx, sy, max(1.5, rad*.077), rgb(0x2b414e))
	if p.radius >= 24 {
		r.aaDisc(sx-rim/2, sy-rim/2, rim*.57, rgb(0xa4e7fc))
		for i := -2; i <= 2; i++ {
			x, y := point(-.72, float64(i)*.09)
			r.aaDisc(x, y, rad*.023, rgb(0x71818d))
		}
	}
	if state == "unavailable" || state == "unknown" || state == "" {
		r.fxDisc(cx, cy, rad, rgb(0x394148), .52)
	}
}
