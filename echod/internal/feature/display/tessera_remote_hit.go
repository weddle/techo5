//go:build !dot

package display

import (
	"image"
	"strings"
)

func (t *dashTile) containsPoint(at image.Point) bool {
	if t.ctl == consoleArc {
		_, hit := dialFor(t.tessTrack).fraction(at)
		return hit
	}
	if strings.HasPrefix(t.ctl, consoleKey) {
		return consoleKeyHit(t.tessTrack, at)
	}
	if t.tessPanel && !t.tessTrack.Empty() && strings.HasPrefix(t.ctl, "command:") {
		return remoteSector(t.tessTrack, t.r, at)
	}
	return at.In(t.r)
}

func remoteSector(ring, label image.Rectangle, at image.Point) bool {
	if !at.In(ring) {
		return false
	}
	center := ring.Min.Add(ring.Max).Div(2)
	p := at.Sub(center)
	r2 := p.X*p.X + p.Y*p.Y
	if r2 > ring.Dx()*ring.Dx()/4 {
		return false
	}
	ok := ring.Inset(ring.Dx() / 3)
	if r2 <= ok.Dx()*ok.Dx()/4 {
		return center.In(label)
	}
	x, y := abs(p.X), abs(p.Y)
	if abs(x-y) < max(2, ring.Dx()/110) {
		return false
	}
	if x > y {
		if p.X < 0 {
			return label.Max.X <= center.X
		}
		return label.Min.X > center.X
	}
	if p.Y < 0 {
		return label.Max.Y <= center.Y
	}
	return label.Min.Y > center.Y
}
