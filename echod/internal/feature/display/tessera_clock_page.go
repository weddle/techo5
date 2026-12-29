//go:build !dot && !spot

package display

import (
	"image"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/timezone"
)

// Clock page gestures are local. They cannot turn the dashboard behind a
// panel, navigate past the last fact, or continue after a layout change.
func (d *Display) tessClockPanel() *dashTile {
	if d.r == nil {
		return nil
	}
	z, _ := d.r.dash()
	if len(z) == 0 || !z[0].tessPanel || z[0].entity != "screen.clock" {
		return nil
	}
	return &z[0]
}

func (d *Display) tessClockTurn(start *dashTile, next bool) {
	if !start.sameTessZone(d.tessClockPanel()) {
		return
	}
	id := "panel-prev"
	if next {
		id = "panel-next"
	}
	zones, _ := d.r.dash()
	for i := range zones {
		z := &zones[i]
		if z.tessPanel && z.tessRev == start.tessRev && z.tess == start.tess && z.entity == start.entity && z.ctl == id && z.tessCurrent() {
			d.tessTapZone(z)
			return
		}
	}
}

func (c *tessInfo) clockCard(now time.Time) {
	data := clockData(now, timezone.LastHATime(), c.p.Tile.Clock24h)
	b := c.header(c.p.Tile.Name)
	// Show all nine facts together where they fit. On smaller screens keep
	// the time and periods together if possible, then page through the facts.
	wide := b.Dx() >= 600
	height := min(340, b.Dy()*39/100)
	if !wide {
		height = min(490, b.Dy()*48/100)
	}
	if wide && b.Dy() >= 390 || !wide && b.Dx() >= 450 && b.Dy() >= 680 {
		top := b
		top.Max.Y = top.Min.Y + height
		c.clockSummary(top, data, wide)
		b.Min.Y = top.Max.Y + c.gap
		c.clockFacts(b, data.facts[:], 3)
		return
	}
	h := b.Dy() - max(28, min(64, c.h/14)) - c.gap
	start := 1
	if h < 155 || !wide && h < 340 {
		start = 2
	}
	cols := max(1, min(9, (b.Dx()+c.gap)/(166+c.gap)))
	rows := max(1, min(9, (h+c.gap)/(80+c.gap)))
	per := cols * rows
	pages := start + (len(data.facts)+per-1)/per
	b, page, _ := c.pager(b, pages, 1)
	switch {
	case page >= start:
		first := (page - start) * per
		c.clockFacts(b, data.facts[first:min(first+per, len(data.facts))], cols)
	case start == 1:
		c.clockSummary(b, data, wide)
	case page == 0:
		c.clockTime(b, data)
	default:
		c.clockPeriods(b, data)
	}
}

func (c *tessInfo) clockSummary(b image.Rectangle, data clockDetails, wide bool) {
	hero, bars := b, b
	if wide {
		hero.Max.X = hero.Min.X + (hero.Dx()-c.gap)/2
		bars.Min.X = hero.Max.X + c.gap
	} else {
		hero.Max.Y = hero.Min.Y + (hero.Dy()-c.gap)*46/100
		bars.Min.Y = hero.Max.Y + c.gap
	}
	c.clockTime(hero, data)
	c.clockPeriods(bars, data)
}

func (c *tessInfo) clockTime(b image.Rectangle, data clockDetails) {
	c.roundFill(b, float64(min(b.Dx(), b.Dy()))/8, c.pal.card, c.pal.card)
	b = b.Inset(min(c.gap, min(b.Dx(), b.Dy())/20))
	c.tessLine(tessBand(b, 0, 50), data.stamp, min(126, b.Dy()/2), true, c.pal.accent)
	c.tessLine(tessBand(b, 51, 77), data.date, min(42, b.Dy()/4), true, c.pal.text)
	c.tessLine(tessBand(b, 78, 100), data.zone, min(32, b.Dy()/5), false, c.pal.sub)
}

func (c *tessInfo) clockPeriods(b image.Rectangle, data clockDetails) {
	c.roundFill(b, float64(min(b.Dx(), b.Dy()))/8, c.pal.card, c.pal.card)
	b = b.Inset(min(c.gap, min(b.Dx(), b.Dy())/20))
	for i, p := range data.periods {
		row := tessBand(b, i*25, (i+1)*25)
		name, value := tessBand(row, 0, 70), tessBand(row, 0, 70)
		name.Max.X = name.Min.X + name.Dx()/2
		value.Min.X = name.Max.X
		px := min(28, row.Dy()/2)
		c.tessLine(name, p.name, px, true, c.pal.text)
		c.tessLine(value, p.detail, px, false, c.pal.sub)
		track := tessBand(row, 74, 88)
		radius := float64(track.Dy()) / 2
		bg := lerp(c.pal.card, c.pal.sub, .24)
		c.roundFill(track, radius, bg, bg)
		track.Max.X = track.Min.X + int(float64(track.Dx())*p.done+.5)
		if !track.Empty() {
			c.roundFill(track, min(radius, float64(track.Dx())/2), c.pal.accent, c.pal.accent)
		}
	}
}

func (c *tessInfo) clockFacts(b image.Rectangle, items []clockFact, cols int) {
	cols = min(cols, len(items))
	rows := (len(items) + cols - 1) / cols
	w := (b.Dx() - (cols-1)*c.gap) / cols
	h := (b.Dy() - (rows-1)*c.gap) / rows
	for i, f := range items {
		x, y := b.Min.X+(i%cols)*(w+c.gap), b.Min.Y+(i/cols)*(h+c.gap)
		at := image.Rect(x, y, x+w, y+h)
		c.roundFill(at, float64(min(w, h))/7, c.pal.card, c.pal.card)
		at = at.Inset(min(c.gap, max(2, min(w, h)/24)))
		c.tessLine(tessBand(at, 0, 28), f.name, min(26, h/5), true, c.pal.sub)
		value := tessBand(at, 28, 72)
		if f.icon != "" {
			// Keep the moon next to its percentage even on a wide screen.
			margin := max(0, (value.Dx()-3*value.Dy())/2)
			value.Min.X += margin
			value.Max.X -= margin
			icon := value
			icon.Max.X = icon.Min.X + min(value.Dx()/3, value.Dy())
			value.Min.X = icon.Max.X
			c.tessKeyIcon(f.icon, icon, icon.Dx(), c.pal.accent)
		}
		c.tessLine(value, f.value, min(56, h*2/5), true, c.pal.text)
		c.tessLine(tessBand(at, 72, 100), f.note, min(24, h/5), false, c.pal.sub)
	}
}
