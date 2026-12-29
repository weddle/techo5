//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Name and state open the member's detail. Power and dimming each have
// a separate target, even when a small Panel needs more pages.
func (r *renderer) tessLampList(v *lampView) {
	p := r.tessPalette()
	washOver(r.dst, r.dst.Rect, color.RGBA{0, 0, 0, 200})
	n := len(v.members)
	short := min(r.w, r.h)
	pad := min(28, max(6, short/40))
	gap := max(4, pad/2)
	head := min(88, max(36, short/9))
	columns := 1
	if r.w >= 600 && n > 3 {
		columns = 2
	}
	if r.w >= 960 && r.w >= 2*r.h && n > 4 || r.w >= 1360 && n > 8 {
		columns = 3
	}
	available := r.h - 4*pad - head - gap
	h := min(116, max(62, short/7))
	counts := map[string]int{}
	for _, m := range v.members {
		counts[m.Tile.Name]++
		if lampMemberDims(m.Tile) {
			h = max(h, 80) // two lines of text above a 32px rail
		}
	}
	rows := min(8, max(1, (available+gap)/(h+gap)), max(1, (n+columns-1)/columns))
	capacity := rows * columns
	pages := max(1, (n+capacity-1)/capacity)
	page := min(pages-1, max(0, v.page))
	width := min(r.w-2*pad, max(640, columns*500+2*pad))
	height := min(available, rows*min(148, max(84, short/5))+(rows-1)*gap) + head + gap + 2*pad
	card := image.Rect(0, 0, width, height).Add(image.Pt((r.w-width)/2, (r.h-height)/2))
	r.card(card, min(float64(pad)*1.25, p.rad), p.card)
	b := card.Inset(pad)
	top := image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+head)
	body := image.Rect(b.Min.X, top.Max.Y+gap, b.Max.X, b.Max.Y)
	var zones []colorZone
	add := func(at image.Rectangle, kind, index int, key string) {
		zones = append(zones, colorZone{r: at, kind: kind, value: float64(index), key: key, lamp: v.owner})
	}
	button := func(x int, icon string, kind, index int) {
		at := image.Rect(x, top.Min.Y, x+head, top.Max.Y)
		fill, ink := lerp(p.card, p.text, .1), p.text
		if index < 0 || index >= pages {
			fill, ink = p.card, lerp(p.card, p.sub, .45)
		} else {
			add(at, kind, index, "")
		}
		r.roundFill(at, float64(head)/2, fill, fill)
		r.tessKeyIcon(icon, at, head*3/5, ink)
	}
	button(top.Min.X, "arrow-left", colorPartDone, 0)
	top.Min.X += head + gap
	compact := ""
	if pages > 1 {
		x := top.Max.X - head
		button(x, "chevron-right", lampPartPage, page+1)
		w := max(48, head*3/2)
		counter := strconv.Itoa(page+1) + " / " + strconv.Itoa(pages)
		if top.Dx()-2*head-w < 90 {
			compact, w = counter, gap
		} else {
			r.tessLine(image.Rect(x-w, top.Min.Y, x, top.Max.Y), counter, min(32, head/2), true, p.sub)
		}
		x -= w + head
		button(x, "chevron-left", lampPartPage, page-1)
		top.Max.X = x - gap
	}
	if top.Dx() > head*4 {
		badge := image.Rect(top.Min.X, top.Min.Y, top.Min.X+head, top.Max.Y)
		r.tessKeyIcon("lightbulb-group", badge, head*3/5, p.active)
		top.Min.X = badge.Max.X
	}
	if compact != "" {
		r.tessLabel(tessBand(top, 55, 100), compact, 12, false, p.sub, false)
		top = tessBand(top, 0, 55)
	}
	r.tessLabel(top, v.tile.Name, min(46, head*3/5), true, p.text, false)

	dx, dy := (body.Dx()+gap)/columns, (body.Dy()+gap)/rows
	for slot := 0; slot < capacity && page*capacity+slot < n; slot++ {
		i := page*capacity + slot
		tile := v.members[i].Tile
		if counts[tile.Name] > 1 {
			tile.Name = strconv.Itoa(i+1) + " · " + tile.Name
		}
		pt := body.Min.Add(image.Pt((slot%columns)*dx, (slot/columns)*dy))
		cell := image.Rectangle{Min: pt, Max: pt.Add(image.Pt(dx-gap, dy-gap))}
		preview := 0
		if v.preview == i+1 {
			preview = int(v.number)
		}
		row, key, command, dimmer := r.lampListRow(cell, tile, p, preview)
		if !tile.Gone && !tile.Passive {
			add(row, lampPartMember, i, "")
			add(key, lampPartMemberPower, i, command)
			if !dimmer.r.Empty() {
				dimmer.lamp, dimmer.value = v.owner, float64(i)
				zones = append(zones, dimmer)
			}
		}
	}
	r.setColor(zones, card)
}

func lampMemberDims(t tessera.Placed) bool {
	return !t.Gone && !t.Passive && t.Lamp != nil && t.Lamp.Dim
}

func (r *renderer) lampListRow(cell image.Rectangle, t tessera.Placed, p dashPal, preview int) (image.Rectangle, image.Rectangle, string, colorZone) {
	fill := lerp(p.card, p.text, .07)
	if t.Gone {
		fill = lerp(p.card, p.text, .035)
	} else if c, ok := tessLightColor(t); ok {
		p.active = tessLegible(c, p.card, p)
		fill = lerp(fill, c, .11)
	}
	size := min(84, cell.Dy()*2/3, cell.Dx()/5)
	gap := max(4, size/6)
	r.card(cell, min(p.rad, float64(size)/3), fill)
	y := cell.Min.Y + (cell.Dy()-size)/2
	x := cell.Max.X - gap - size
	key := image.Rect(x, y, x+size, y+size)
	row := cell
	row.Max.X = key.Min.X - gap
	name := row.Inset(gap)
	var dimmer colorZone
	if lampMemberDims(t) {
		hit := image.Rect(name.Min.X, row.Max.Y-max(32, row.Dy()/3), name.Max.X, row.Max.Y)
		level, _ := lampLevel(t, dashAdjusting{})
		if preview > 0 {
			level = preview
		}
		dimmer = r.lampMemberRail(hit, level, p, fill)
		row.Max.Y = hit.Min.Y
		name.Min.Y, name.Max.Y = row.Min.Y+gap/2, row.Max.Y
	}
	if row.Dx() >= 168 {
		side := min(size, name.Dy())
		top := name.Min.Y + (name.Dy()-side)/2
		badge := image.Rect(name.Min.X, top, name.Min.X+side, top+side)
		r.tessLampBadge(badge, t, p, fill)
		name.Min.X = badge.Max.X + gap
	}
	ink := p.text
	keyFill, keyInk, command := lerp(fill, p.text, .10), ink, "on"
	if t.Gone {
		ink = p.sub
		r.tessKeyIcon("lightbulb-alert-outline", key, size*3/5, p.sub)
	} else if !t.Passive {
		if t.On {
			keyFill, keyInk, command = p.active, p.bg, "off"
		}
		r.roundFill(key, float64(size)/2, keyFill, keyFill)
		r.tessKeyIcon("power", key, size*3/5, keyInk)
		if name.Dx() >= 248 {
			width := min(32, size/2)
			r.tessKeyIcon("chevron-right", image.Rect(name.Max.X-width, name.Min.Y, name.Max.X, name.Max.Y), width, p.sub)
			name.Max.X -= width
		}
	}
	r.tessLabel(tessBand(name, 0, 54), t.Name, min(36, cell.Dy()/3), true, ink, false)
	words := lampWords(t, dashAdjusting{}, name.Dx())
	if preview > 0 {
		words = t.Numbers.Percent(preview)
	}
	r.tessLabel(tessBand(name, 55, 100), words, min(28, cell.Dy()/4), false, p.sub, false)
	return row, key, command, dimmer
}

// The thumb travels between the inset endpoints. An off lamp or one
// with no measured level still offers dimming, without a guessed thumb.
func (r *paint) lampMemberRail(hit image.Rectangle, level int, p dashPal, fill color.RGBA) colorZone {
	thumb := hit.Dy() / 3
	track := hit
	track.Min.X += thumb + 1
	track.Max.X -= thumb + 1
	left, right := float64(track.Min.X), float64(track.Max.X-1)
	y := float64(hit.Min.Y+hit.Max.Y) / 2
	width := float64(thumb)
	r.aaLine(left, y, right, y, width, lerp(fill, p.text, .23))
	if level > 0 {
		x := left + (right-left)*tessFrac(float64(level), 1, 100)
		r.aaLine(left, y, x, y, width, p.active)
		r.aaDisc(x, y, width, p.text)
		r.aaDisc(x, y, width*.75, p.active)
	}
	return colorZone{r: track, hit: hit, kind: lampPartMemberBrightness, lo: 1, hi: 100}
}
