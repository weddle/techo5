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

type tessGrid struct {
	left, top, gap int
	width, height  int
}

func (r *paint) tessGrid(cols, rows, foot int) tessGrid {
	if cols < 1 || rows < 1 {
		return tessGrid{}
	}
	side, top, gap := r.s(dashSide), r.s(tessBarH), r.s(dashGap)
	w := (r.w - 2*side - gap*(cols-1)) / cols
	h := (r.h - top - foot - gap*(rows-1)) / rows
	return tessGrid{side, top, gap, w, h}
}

func (g tessGrid) box(col, row, cols, rows int) image.Rectangle {
	x, y := g.left+col*(g.width+g.gap), g.top+row*(g.height+g.gap)
	return image.Rect(x, y, x+cols*g.width+(cols-1)*g.gap, y+rows*g.height+(rows-1)*g.gap)
}
