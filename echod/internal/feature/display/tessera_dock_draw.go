//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"image/color"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The footer owns its whole strip, including the quiet space around an
// arrow. A detail page reserves the same height and offers a way back.
func (r *paint) tessFooter(v tessera.View, page int, pal dashPal, zones []dashTile) (int, []dashTile) {
	if len(v.Pages) < 2 || v.Navigation.HideButtons {
		return r.s(tessSide), zones
	}
	foot := max(24, r.s(tessDotsH))
	band := image.Rect(0, r.h-foot, r.w, r.h)
	r.footControls(band.Min.Y)
	cy := band.Min.Y + foot/2
	if v.Pages[page].Excluded {
		r.tessLine(band, "‹  "+tr("back"), r.s(19), true, pal.text)
		return foot, append(zones, dashTile{r: band, page: v.Home + 1, ctl: "page-back"})
	}

	shown := tessPageChoices(v, false)
	dot, gap := max(4, r.s(tessDot)), max(4, r.s(9))
	space := min(r.w/2, max(48, r.s(52), min(8, len(shown))*(dot+gap)))
	center := image.Rect((r.w-space)/2, band.Min.Y, (r.w+space)/2, r.h)
	index := 0
	for i, n := range shown {
		if n == page {
			index = i
		}
	}
	canPick := len(tessPageChoices(v, true)) != 0
	if canPick {
		zones = append(zones, dashTile{r: center, page: page + 1, ctl: "page-dock"})
		// One shared button opens the chooser. Individual page targets
		// below keep their separate dots on a bare background.
		plate := center
		plate.Min.Y += foot / 7
		plate.Max.Y -= foot / 7
		fill := lerp(pal.bg, pal.sub, .17)
		if r.press.on && r.press.at.In(center) {
			fill = lerp(fill, pal.accent, .24)
		}
		r.roundFill(plate, float64(plate.Dy())/2, fill, fill)
	}
	if len(shown) > 8 || len(shown)*(dot+gap) > center.Dx() {
		r.tessLine(center, fmt.Sprintf("%d / %d", index+1, len(shown)), r.s(18), true, pal.text)
		if !canPick {
			zones = append(zones, dashTile{r: center, page: page + 1, ctl: "page-current"})
		}
	} else {
		for i, n := range shown {
			x := (r.w + (2*i+1-len(shown))*(dot+gap)) / 2
			c := lerp(pal.bg, pal.sub, 0.55)
			if n == page {
				c = pal.accent
			}
			b := image.Rect(x-dot/2, cy-dot/2, x-dot/2+dot, cy-dot/2+dot)
			r.roundFill(b, float64(dot)/2, c, c)
			if !canPick {
				// Layouts opting out retain the existing individual dot targets.
				lo := center.Min.X + center.Dx()*i/len(shown)
				hi := center.Min.X + center.Dx()*(i+1)/len(shown)
				zones = append(zones, dashTile{r: image.Rect(lo, band.Min.Y, hi, r.h), page: n + 1})
			}
		}
	}
	arrow := func(hit image.Rectangle, ctl, icon string, step int) {
		target, ok := turnPage(v, page, step)
		ink := pal.text
		if !ok {
			ink = lerp(pal.bg, pal.sub, 0.56)
			target = page
		}
		// The whole half accepts a tap. Keep its visible chevron at the
		// outside edge and shade only the key when pressed.
		width := min(hit.Dx(), max(38, min(64, foot)))
		x := hit.Min.X
		if step > 0 {
			x = hit.Max.X - width
		}
		pill := image.Rect(x, band.Min.Y, x+width, band.Max.Y)
		if ok && r.press.on && r.press.at.In(hit) {
			fill := r.pressTinted(true, pal.card, pal.text)
			r.roundFill(pill.Inset(2), float64(min(width, foot))/2, fill, fill)
		}
		r.tessKeyIcon(icon, pill, min(36, max(24, foot*2/3)), ink)
		zones = append(zones, dashTile{r: hit, page: target + 1, ctl: ctl})
	}
	arrow(image.Rect(0, band.Min.Y, center.Min.X, r.h), "page-prev", "chevron-left", -1)
	arrow(image.Rect(center.Max.X, band.Min.Y, r.w, r.h), "page-next", "chevron-right", 1)
	return foot, zones
}

// Size the chooser independently of the tile grid. Limit its footprint
// on tall screens, and leave the backdrop within reach on short panels.
type tessDockLayout struct {
	box                                      image.Rectangle
	cols, rows, gap, width, height, controls int
}

func dockLayout(w, h, n int) tessDockLayout {
	unit := max(6, min(w/72, h/40, 24))
	gap := unit
	width := min(w-2*gap, 54*unit)
	cols := min(n, max(1, (width-gap)/max(104, 12*unit)))
	itemW := min((width-gap)/cols-gap, max(114, 15*unit))
	itemH := max(56, min(itemW*2/3+gap, h/3))
	rows := 1
	if n > cols && 2*itemH+7*gap < h*4/5 {
		rows = 2
	}
	controls := 0
	if n > rows*cols {
		controls = max(32, 3*gap)
	}
	width = (itemW+gap)*cols + gap
	height := 2*gap + (itemH+gap)*rows + controls
	left := (w - width) / 2
	return tessDockLayout{box: image.Rect(left, h-gap-height, left+width, h-gap), cols: cols, rows: rows, gap: gap, width: itemW, height: itemH, controls: controls}
}

func (l tessDockLayout) capacity() int { return l.cols * l.rows }

func (l tessDockLayout) card(k, count int) image.Rectangle {
	row := k / l.cols
	n := min(l.cols, count-row*l.cols)
	x := l.box.Min.X + (l.box.Dx()-n*(l.width+l.gap)+l.gap)/2 + (k%l.cols)*(l.width+l.gap)
	y := l.box.Min.Y + 2*l.gap + row*(l.height+l.gap)
	return image.Rect(x, y, x+l.width, y+l.height)
}

// Draw only a schematic of the already placed cells. A page preview
// must never fetch camera frames, cover art or off-page manager data.
func (r *paint) tessThumbnail(v tessera.View, page tessera.PageView, b image.Rectangle, pal dashPal, ink color.RGBA) {
	if page.Icon != "" || len(page.Tiles) == 0 {
		if page.Icon == "" {
			page.Icon = "view-dashboard-outline"
		}
		r.mdiIconIn(page.Icon, b, max(1, r.unscale(min(b.Dx(), b.Dy())*3/4)), ink)
		return
	}
	if v.Columns < 1 || v.Rows < 1 {
		return
	}
	for _, t := range page.Tiles {
		cell := image.Rect(b.Min.X+b.Dx()*t.Col/v.Columns, b.Min.Y+b.Dy()*t.Row/v.Rows,
			b.Min.X+b.Dx()*(t.Col+t.Cols)/v.Columns, b.Min.Y+b.Dy()*(t.Row+t.Rows)/v.Rows).Intersect(b)
		cell = cell.Inset(min(2, min(cell.Dx(), cell.Dy())/5))
		if cell.Empty() {
			continue
		}
		fill := lerp(pal.card, pal.sub, 0.48)
		if c, ok := swatches[t.Background]; ok {
			fill = c
		}
		if t.Gone {
			fill = lerp(pal.card, pal.sub, 0.18)
		} else if c, ok := tessLightColor(t); ok {
			fill = c
		} else if t.On {
			fill = pal.accent
		}
		r.roundFill(cell, float64(min(5, min(cell.Dx(), cell.Dy())/3)), fill, fill)
	}
}

func (r *paint) tessDockDraw(v tessera.View, page, group, offset int) {
	pages := tessPageChoices(v, true)
	if len(pages) == 0 {
		return
	}
	l := dockLayout(r.w, r.h, len(pages))
	pal := r.tessPalette()
	travel := r.h - l.box.Min.Y
	offset = min(travel, max(0, offset))
	l.box = l.box.Add(image.Pt(0, offset))
	washOver(r.dst, r.dst.Rect, color.RGBA{A: uint8(136 * (travel - offset) / travel)})
	r.roundFill(l.box, float64(l.gap*2), pal.card, pal.card)
	grab := image.Rect((r.w-4*l.gap)/2, l.box.Min.Y+l.gap, (r.w+4*l.gap)/2, l.box.Min.Y+l.gap+max(3, l.gap/4))
	r.roundFill(grab, float64(grab.Dy())/2, pal.sub, pal.sub)
	var zones []dashTile
	key := func(b image.Rectangle, ctl string, target int) {
		// No partially visible item can be selected. Consume a tap
		// until the final frame has replaced these hit targets.
		if offset == 0 || ctl == "dock-close" {
			zones = append(zones, dashTile{r: b, ctl: ctl, page: target + 1, tessRev: v.Rev})
		}
	}
	group = max(0, min(group, (len(pages)-1)/l.capacity()))
	first := group * l.capacity()
	last := min(len(pages), first+l.capacity())
	for k, n := range pages[first:last] {
		p := v.Pages[n]
		box := l.card(k, last-first)
		if box.Min.Y >= r.h {
			continue
		}
		base, ink := pal.bg, pal.text
		if n == page {
			base = lerp(base, pal.accent, 0.12)
			ink = tessLegible(pal.accent, base, pal)
		}
		base = r.pressTinted(r.press.on && r.press.at.In(box), base, ink)
		r.roundFill(box, float64(l.gap), base, base)
		if n == page {
			r.roundStroke(box, float64(l.gap), float64(max(2, l.gap/6)), pal.accent)
		}
		inside := box.Inset(max(5, l.gap/2))
		label := inside
		label.Min.Y = label.Max.Y - max(20, min(l.height/3, l.gap*2))
		inside.Max.Y = label.Min.Y - max(2, l.gap/3)
		r.tessThumbnail(v, p, inside, pal, ink)
		name := p.Title
		if name == "" {
			name = fmt.Sprint(n + 1)
		}
		r.tessLine(label, name, max(14, l.gap*3/2), n == page, ink)
		key(box, "dock-pick", n)
	}
	if l.controls > 0 {
		bar := image.Rect(l.box.Min.X, l.box.Max.Y-l.controls, l.box.Max.X, l.box.Max.Y)
		left, right := bar, bar
		left.Max.X -= bar.Dx() * 2 / 3
		right.Min.X += bar.Dx() * 2 / 3
		if first > 0 {
			r.mdiIconIn("chevron-left", left, r.unscale(bar.Dy()*2/3), pal.text)
			key(left, "dock-prev", page)
		}
		if last < len(pages) {
			r.mdiIconIn("chevron-right", right, r.unscale(bar.Dy()*2/3), pal.text)
			key(right, "dock-next", page)
		}
		r.tessDockPosition(image.Rect(left.Max.X, bar.Min.Y, right.Min.X, bar.Max.Y), group, (len(pages)+l.capacity()-1)/l.capacity(), pal)
	}
	key(l.box, "dock-pane", page)
	key(r.dst.Rect, "dock-close", page)
	r.footControls(l.box.Min.Y)
	r.setDash(zones, r.h)
}

// The active group has a different shape as well as a different color.
// For many groups on a narrow Panel, use a count instead of merging marks.
func (r *paint) tessDockPosition(b image.Rectangle, group, count int, pal dashPal) {
	dot := max(4, min(10, b.Dy()/7))
	width := dot * (2*count + 1)
	if width > b.Dx()-4 {
		r.tessLine(b, fmt.Sprintf("%d / %d", group+1, count), max(14, b.Dy()/3), false, pal.sub)
		return
	}
	x, y := b.Min.X+(b.Dx()-width)/2, b.Min.Y+(b.Dy()-dot)/2
	for i := 0; i < count; i++ {
		size, ink := dot, lerp(pal.card, pal.sub, .7)
		if i == group {
			size, ink = 3*dot, tessLegible(pal.accent, pal.card, pal)
		}
		r.roundFill(image.Rect(x, y, x+size, y+dot), float64(dot)/2, ink, ink)
		x += size + dot
	}
}
