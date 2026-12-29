//go:build !dot && !spot

package display

import (
	"image"
	"image/color"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// A section reserves room only inside its original cells. Paint and touch
// share one mapping, including tiles spanning several of the inner rows.
type tessSection struct {
	tessera.Section
	outer, body image.Rectangle
	gap         int
	palette     dashPal
}

func (r *paint) tessSections(g tessGrid, list []tessera.Section, pal dashPal) []tessSection {
	if len(list) == 0 {
		return nil
	}
	frames := make([]tessSection, 0, len(list))
	for _, s := range list {
		if s.Place != "" {
			continue
		}
		b := g.box(s.Col, s.Row, s.Cols, s.Rows)
		pad := max(1, min(g.gap, g.width/12, g.height/11))
		// On compact grids a heading must still leave room for a usable
		// card. An exceptionally small panel loses trim before hit space.
		h := min(max(20, r.s(39)), min(b.Dy()/3, b.Dy()-(s.Rows-1)*g.gap-s.Rows*44-pad))
		if h < 16 || b.Dx() < 56 || g.width < 48 {
			continue
		}
		f := tessSection{Section: s, outer: b, body: b.Inset(pad), gap: g.gap, palette: pal}
		f.body.Min.Y = b.Min.Y + h
		frame := tessFramePalette(pal, s.Contrast)
		if s.InvertTiles {
			f.palette = frame
		}
		f.palette.bg = frame.bg
		r.card(b, min(float64(min(b.Dx(), b.Dy()))/4, frame.rad+float64(pad)), frame.bg)
		f.heading(r, frame, pad)
		frames = append(frames, f)
	}
	return frames
}

func tessFramePalette(p dashPal, contrast bool) dashPal {
	if !contrast {
		p.bg = lerp(p.bg, p.text, .16)
		return p
	}
	if luma(p.bg.R, p.bg.G, p.bg.B) < 128 {
		p.bg = color.RGBA{209, 214, 220, 255}
		p.card = color.RGBA{249, 250, 251, 255}
		p.text = color.RGBA{24, 28, 32, 255}
		p.sub = color.RGBA{69, 77, 88, 255}
	} else {
		p.bg = color.RGBA{25, 28, 32, 255}
		p.card = color.RGBA{50, 54, 60, 255}
		p.text = color.RGBA{247, 248, 249, 255}
		p.sub = color.RGBA{187, 195, 204, 255}
	}
	p.accent = tessLegible(p.accent, p.card, p)
	p.active = tessLegible(p.active, p.card, p)
	return p
}

func (f tessSection) heading(r *paint, p dashPal, pad int) {
	h := f.body.Min.Y - f.outer.Min.Y
	inset := max(pad, h/3)
	line := image.Rect(f.outer.Min.X+inset, f.outer.Min.Y, f.outer.Max.X-inset, f.body.Min.Y)
	size := min(40, max(12, h*3/5))
	if f.Icon != "" && line.Dx() >= size*3 {
		at := line
		at.Max.X = at.Min.X + size
		r.tessKeyIcon(f.Icon, at, size, p.text)
		line.Min.X = at.Max.X + max(3, pad*2/3)
	}
	if f.Summary != "" && line.Dx() >= size*4 {
		// Bound the reading independently. A long summary must not push
		// the group name out or run into the adjacent tile.
		for _, px := range [...]int{32, 28, 24, 22, 20, 18, 16, 14, 12} {
			if px > max(12, size*4/5) {
				continue
			}
			face := r.textFacePx(false, px)
			if face == nil || face.Metrics().Ascent.Ceil()+face.Metrics().Descent.Ceil() > line.Dy() {
				continue
			}
			text := r.fit(face, f.Summary, line.Dx()*2/5)
			if w := r.width(face, text); w > 0 && w <= line.Dx()*2/5 {
				x := line.Max.X - w
				r.text(face, text, x, line.Min.Y+h/2+tessMidline(face), p.sub)
				line.Max.X = x - max(4, pad)
			}
			break
		}
	}
	r.tessLabel(line, f.Title, size, true, p.text, false)
}

func tessSectionCell(g tessGrid, frames []tessSection, t tessera.Placed, p dashPal) (image.Rectangle, dashPal) {
	for _, f := range frames {
		x, y := t.Col-f.Col, t.Row-f.Row
		if x < 0 || y < 0 || x+t.Cols > f.Cols || y+t.Rows > f.Rows {
			continue
		}
		// Distribute leftover pixels too, so the last inside row terminates
		// precisely at the lower padding even when the grid pitch is odd.
		step := func(start, span, n, count int) int {
			return start + (n*(span+f.gap)+count/2)/count
		}
		bx := func(n int) int { return step(f.body.Min.X, f.body.Dx(), n, f.Cols) }
		by := func(n int) int { return step(f.body.Min.Y, f.body.Dy(), n, f.Rows) }
		return image.Rect(bx(x), by(y), bx(x+t.Cols)-f.gap, by(y+t.Rows)-f.gap), f.palette
	}
	return g.box(t.Col, t.Row, t.Cols, t.Rows), p
}
