//go:build !dot && !spot

package display

import (
	"image"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// Leave a separate header target on each operable row for its full
// member card, including tilt or any additional motor keys.
func (c *tessInfo) coverList(g *tessera.CoverPage, adj dashAdjusting) {
	b := c.header(c.p.Tile.Name)
	n := len(g.Rows)
	cols := max(1, min(n, 4, b.Dx()/344))
	if b.Dx() >= 580 && n > 2 {
		cols = max(cols, 2)
	}
	if b.Dx() >= 900 && b.Dx() < 1400 && b.Dy() >= b.Dx()/2 {
		cols = min(cols, 2)
	}
	height := min(145, max(92, min(c.h, c.w)/5))
	per := min(8, max(1, b.Dy()/height))
	if n > cols*per {
		per = min(per, max(1, (b.Dy()-max(28, min(64, c.h/14))-c.gap)/height))
	}
	b, start, end := c.pager(b, n, cols*per)
	count := end - start
	if count <= 0 {
		return
	}
	rows := (count + cols - 1) / cols
	dx := min(660, (b.Dx()+c.gap)/cols)
	dy := min(176, (b.Dy()+c.gap)/rows)
	x0 := b.Min.X + (b.Dx()-cols*dx+c.gap)/2
	labels := map[string]int{}
	for _, row := range g.Rows {
		labels[row.Name]++
	}
	for j := range count {
		i := start + j
		row := g.Rows[i]
		if labels[row.Name] > 1 {
			row.Name = strconv.Itoa(i+1) + " · " + row.Name
		}
		pt := image.Pt(x0+(j%cols)*dx, b.Min.Y+(j/cols)*dy)
		box := image.Rectangle{Min: pt, Max: pt.Add(image.Pt(dx-c.gap, dy-c.gap))}
		c.coverRow(box, row, i, adj)
	}
}

func (c *tessInfo) coverRow(box image.Rectangle, row tessera.CoverRow, i int, adj dashAdjusting) {
	p := c.pal
	ink, bg := p.text, p.card
	mark, right := tessLegible(swatches["purple"], bg, p), "chevron-right"
	if row.Gone {
		ink, mark, right = p.sub, p.sub, "alert-circle-outline"
	} else if !row.Enabled {
		ink, mark, right = p.sub, p.sub, "eye-outline"
	} else {
		bg = c.pressTinted(c.press.on && c.press.at.In(box), bg, ink)
	}
	c.card(box, min(p.rad, float64(box.Dy())/5), bg)
	controls := box.Inset(min(c.gap, box.Dy()/12))
	controls.Min.Y = controls.Max.Y - min(58, controls.Dy()*2/5)
	headerHeight := controls.Min.Y - 2 - box.Min.Y
	position := row.PositionKey != "" && row.Position >= 0
	if row.Enabled && !row.Gone {
		if position || len(row.Motors) != 0 {
			box.Max.Y = box.Min.Y + headerHeight
			if position {
				v := float64(row.Position)
				if adj.entity == c.p.Tile.Entity && adj.kind == row.PositionKey {
					v = adj.value
				}
				track := c.tessWindowRail(controls, c.p.Tile, "position", v, p, bg)
				level := tessera.Level{Kind: row.PositionKey, Max: 100, Step: 1, Value: float64(row.Position)}
				c.windowTrack(controls, track, &level, false, false)
			} else {
				c.windowKeys(controls, row.Motors)
			}
		}
		c.hit(box, "cover-row:"+strconv.Itoa(i))
	}
	// Keep one badge and type scale across the list. Center a lone
	// header without shrinking the member's navigation target.
	box.Min.Y += (box.Dy() - headerHeight) / 2
	box.Max.Y = box.Min.Y + headerHeight
	b := box.Inset(min(c.gap, max(4, box.Dy()/10)))
	size := min(100, b.Dy(), b.Dx()/4)
	badge := image.Rect(b.Min.X, b.Min.Y+(b.Dy()-size)/2, b.Min.X+size, b.Min.Y+(b.Dy()-size)/2+size)
	c.roundFill(badge, float64(size)/3, lerp(bg, mark, .15), lerp(bg, mark, .15))
	c.tessKeyIcon(row.Icon, badge, size*3/5, mark)
	b.Min.X = badge.Max.X + c.gap
	arrow := image.Rect(b.Max.X-min(44, size*3/4), b.Min.Y, b.Max.X, b.Max.Y)
	c.tessKeyIcon(right, arrow, min(36, size/2), p.sub)
	b.Max.X = arrow.Min.X - c.gap/2
	state, ok := locale.State(screenLang(), "cover", row.State)
	if !ok {
		state = row.State
	}
	if row.Gone {
		state = tr("tessera_unavailable")
	} else {
		if row.Position >= 0 && !position {
			state += " · " + c.p.Tile.Numbers.Percent(row.Position)
		}
		if row.Tilt >= 0 && (position || row.Position < 0 || b.Dx() >= 220) {
			_, tilt := windowNames()
			state += " · " + tilt + " " + c.p.Tile.Numbers.Percent(row.Tilt)
		}
	}
	c.tessLabel(tessBand(b, 0, 54), row.Name, min(40, box.Dy()/3), true, ink, false)
	c.tessLabel(tessBand(b, 55, 100), state, min(28, box.Dy()/4), false, p.sub, false)
}
