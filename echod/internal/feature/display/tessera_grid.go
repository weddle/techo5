//go:build !dot && !spot

package display

import "image"

// Use a separate paint for local scaling. The parent owns the touch mutex,
// the framebuffer and the coordinates. No copy of a live lock is made.
func (r *paint) tessPaint(scale int) *paint {
	p := &paint{dst: r.dst, w: r.w, h: r.h, font: r.font, fontGen: r.fontGen,
		textSize: r.textSize, press: r.press, sNum: scale, sDen: drawnFor}
	k := p.faceKey()
	if k.size == 0 {
		k.size = 100
	}
	k.size = p.s(k.size)
	f := facesFor(k)
	p.fc = &f
	return p
}

// Size a tile by the rectangle it actually received. A four-column graph
// on a dense grid has room for full-size labels, even when a single-cell
// sensor next to it needs smaller text. Quantize the fallback sizes so
// adjacent spans can share font faces. The bar and dots keep page scale.
func (r *paint) tessScale(b image.Rectangle) int {
	if r.sDen != drawnFor {
		return r.sNum
	}
	limit := min(b.Dx()*drawnFor/150, b.Dy()*drawnFor/118)
	// A tablet may be only 240 px wide or high. Its whole-page scale
	// would put six-pixel labels on a perfectly usable 200 px card.
	base := max(r.sNum, min(960, min(b.Dx(), b.Dy())*5))
	if limit >= r.sNum && base == r.sNum {
		return r.sNum
	}
	return max(240, min(base, limit)/60*60)
}

type tessGrid struct {
	left, top, gap int
	width, height  int
}

// Reserve the same header on every page, even when a linked reading
// becomes passive. A tiny Panel needs room for a single row of keys.
func (r *paint) tessBarHeight() int {
	return max(tessMinKey, r.s(tessBarH))
}

func (r *paint) tessGrid(cols, rows, foot int) tessGrid {
	if cols < 1 || rows < 1 {
		return tessGrid{}
	}
	side, top, gap := r.s(tessSide), r.tessBarHeight(), r.s(tessGap)
	w := (r.w - 2*side - gap*(cols-1)) / cols
	h := (r.h - top - foot - gap*(rows-1)) / rows
	return tessGrid{side, top, gap, w, h}
}

func (g tessGrid) box(col, row, cols, rows int) image.Rectangle {
	x, y := g.left+col*(g.width+g.gap), g.top+row*(g.height+g.gap)
	return image.Rect(x, y, x+cols*g.width+(cols-1)*g.gap, y+rows*g.height+(rows-1)*g.gap)
}
