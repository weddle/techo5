//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"image/draw"
)

// The dialog owns one coordinate system for the paint, hit targets and
// screenshot mask. Scale margins from the short edge, including on portrait
// screens where the dashboard's width scale can be very small.
type tessDialog struct {
	*renderer
	pal        dashPal
	card, body image.Rectangle
	gap        int
	zones      []mediaZone
}

func (r *renderer) tessDialog(width, height int, pal dashPal, full bool) *tessDialog {
	gap := min(16, max(3, min(r.w, r.h)/60))
	x, y := (r.w-min(width, r.w))/2, (r.h-min(height, r.h))/2
	box := image.Rect(x, y, r.w-x, r.h-y).Inset(gap)
	card := box
	if full {
		card = r.dst.Rect
		pal.rad = 0
	} else {
		draw.Draw(r.dst, r.dst.Rect, image.NewUniform(color.RGBA{0, 0, 0, 150}), image.Point{}, draw.Over)
		pal.rad = min(pal.rad, float64(gap*2))
	}
	r.card(card, pal.rad, pal.card)
	return &tessDialog{renderer: r, pal: pal, card: card, body: box.Inset(gap * 3 / 2), gap: gap}
}

// Equally spaced cells, giving the remaining pixels to the last cells.
func dialogCell(b image.Rectangle, i, cols, rows, gap int) image.Rectangle {
	x, y := i%cols, i/cols
	w, h := b.Dx()+gap, b.Dy()+gap
	return image.Rect(b.Min.X+x*w/cols, b.Min.Y+y*h/rows, b.Min.X+(x+1)*w/cols-gap, b.Min.Y+(y+1)*h/rows-gap)
}

// Fit the selected font by real metrics, including screen text scaling.
// Short localized key labels can wrap. An overlong device name keeps its
// own bounds even if it has no spaces.
func (d *tessDialog) label(b image.Rectangle, text string, px, rows int, bold, center bool, ink color.RGBA) {
	if text == "" || b.Empty() {
		return
	}
	for _, size := range [...]int{88, 72, 60, 52, 46, 40, 36, 32, 28, 24, 22, 20, 18, 16, 14, 12, 10, 9, 8, 7} {
		if size > max(14, px) {
			continue
		}
		f := d.textFacePx(bold, size)
		if f == nil {
			continue
		}
		m := f.Metrics()
		line := m.Ascent.Ceil() + m.Descent.Ceil()
		if line <= 0 || line > b.Dy() {
			continue
		}
		lines, cut := d.wrapClipCut(f, text, b.Dx(), min(rows, b.Dy()/line))
		if cut && d.atTextSize(size) > max(12, min(16, px/2)) {
			continue
		}
		y := b.Min.Y + (b.Dy()-line*len(lines))/2 + m.Ascent.Ceil()
		for _, s := range lines {
			x := b.Min.X
			if center {
				x += (b.Dx() - d.width(f, s)) / 2
			}
			if d.width(f, s) <= b.Dx() {
				d.text(f, s, x, y, ink)
			}
			y += line
		}
		return
	}
}

func (d *tessDialog) button(at image.Rectangle, kind, index int, id string, fill color.RGBA) {
	d.roundFill(at, float64(min(d.gap*3/2, at.Dy()/3)), fill, fill)
	d.zones = append(d.zones, mediaZone{r: at, kind: kind, index: index, id: id})
}

// Reserve Done before allocating any controls. It is separate from the
// primary action and the entire area below the header belongs to the body.
func (d *tessDialog) header(height int, name, state, done string, doneKind int, urgent bool) {
	head := d.body
	head.Max.Y = head.Min.Y + height
	d.body.Min.Y = head.Max.Y + d.gap
	at := head
	at.Min.X = at.Max.X - min(head.Dx()/3, max(60, min(190, height*3/2)))
	head.Max.X = at.Min.X - d.gap
	fill := lerp(d.pal.card, d.pal.text, .17)
	d.button(at, doneKind, 0, "", fill)
	d.label(at.Inset(2), done, min(32, height/2), 1, true, true, d.pal.text)
	title, status := tessBand(head, 0, 53), tessBand(head, 53, 100)
	sub, statePx := d.pal.sub, 32
	if urgent {
		title, status = tessBand(head, 0, 40), tessBand(head, 40, 100)
		sub, statePx = d.pal.text, 52
	}
	d.label(title, name, min(40, title.Dy()), 1, !urgent, false, d.pal.text)
	d.label(status, state, min(statePx, status.Dy()), 1, urgent, false, sub)
}
