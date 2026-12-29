//go:build !dot

package display

import (
	"image"
	"math"
)

const (
	consoleArc   = "console:arc"
	consoleKey   = "console:key:"
	consoleMore  = consoleKey + "details"
	consoleAngle = 2.4 // radians on either side of twelve o'clock
)

type consoleDial struct {
	x, y, radius, stroke float64
}

func dialFor(b image.Rectangle) consoleDial {
	d := float64(min(b.Dx(), b.Dy()))
	w := min(40, d*.14)
	return consoleDial{
		x: float64(b.Min.X+b.Max.X) / 2, y: float64(b.Min.Y+b.Max.Y) / 2,
		radius: (d-w)/2 - 1, stroke: w,
	}
}

func (c consoleDial) point(value float64) (float64, float64) {
	a := (2*value - 1) * consoleAngle
	return c.x + math.Sin(a)*c.radius, c.y - math.Cos(a)*c.radius
}

// Accept only the painted annulus. The open arc, the middle, and
// the caption below the dial are never projections onto its endpoints.
func (c consoleDial) fraction(pt image.Point) (float64, bool) {
	x, y := float64(pt.X)+.5-c.x, float64(pt.Y)+.5-c.y
	if math.Abs(math.Hypot(x, y)-c.radius) > c.stroke/2 {
		return 0, false
	}
	a := math.Atan2(x, -y)
	return .5 + a/(2*consoleAngle), math.Abs(a) <= consoleAngle
}

func consoleKeyHit(b image.Rectangle, pt image.Point) bool {
	x, y := float64(2*pt.X+1-b.Min.X-b.Max.X), float64(2*pt.Y+1-b.Min.Y-b.Max.Y)
	d := float64(min(b.Dx(), b.Dy()))
	return x*x+y*y <= d*d
}
