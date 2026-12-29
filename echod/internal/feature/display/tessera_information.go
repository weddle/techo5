//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// A full-screen Tessera panel owns the complete touch map, including on a
// narrow Panel canvas. Every zone carries the originating tile and revision.
type tessInfo struct {
	*paint
	p     *tessera.Panel
	rev   string
	pal   dashPal
	gap   int
	zones []dashTile
}

type infoKey struct {
	id, icon, text string
	active         bool
}

func (r *paint) tessInformation(p *tessera.Panel, rev string, pal dashPal, now time.Time) bool {
	c := tessInfo{paint: r, p: p, rev: rev, pal: pal, gap: max(5, min(20, min(r.w, r.h)/52))}
	switch {
	case p.Reading != nil:
		c.barReading(now)
	case p.Tile.LockInfo():
		c.lockCard()
	case p.Tile.Entity == "screen.clock":
		c.clockCard(now)
	case tesseraDomain(p.Tile.Entity) == "sun":
		c.sunCard()
	case tesseraDomain(p.Tile.Entity) == "timer":
		c.timerCard(now)
	case p.Tile.Run != nil:
		c.runCard(now)
	case p.Tile.Face != nil && p.Tile.Face.Agenda != nil:
		c.calendarCard(now)
	case p.Tile.Weather != nil:
		c.weatherCard()
	case tesseraDomain(p.Tile.Entity) == "todo" && p.Editor == nil && p.Tile.Face != nil && p.Tile.Face.Document != nil:
		c.tasksCard(now)
	default:
		return false
	}
	r.setDash(c.zones, r.h)
	return true
}

func (c *tessInfo) hit(b image.Rectangle, id string) {
	t := c.p.Tile
	z := dashTile{r: b, entity: t.Entity, tess: t.I + 1, ctl: id, tessPanel: true, tessRev: c.rev}
	if g := c.p.Covers; g != nil && (id == "panel-covers" || g.Rows != nil || g.Parent != "") {
		z.tessGrant = g.Scope
	}
	c.zones = append(c.zones, z)
}

func (c *tessInfo) button(b image.Rectangle, k infoKey) {
	bg, fg := lerp(c.pal.card, c.pal.sub, .16), c.pal.text
	if k.active {
		bg, fg = c.pal.accent, c.pal.bg
	}
	bg = c.pressTinted(c.press.on && c.press.at.In(b), bg, fg)
	c.roundFill(b, float64(min(b.Dx(), b.Dy()))/2, bg, bg)
	c.hit(b, k.id)
	if k.icon != "" {
		at := b
		if k.text != "" && b.Dx() >= b.Dy()*2 {
			at.Max.X = at.Min.X + at.Dy()
			b.Min.X = at.Max.X - 2
		} else {
			k.text = ""
		}
		c.tessKeyIcon(k.icon, at, min(40, at.Dy()*3/5), fg)
	}
	if k.text != "" {
		b.Max.X -= min(12, b.Dx()/10)
		if k.icon == "" {
			b.Min.X += min(12, b.Dx()/10)
		}
		c.tessLine(b, k.text, min(28, b.Dy()/2), k.active, fg)
	}
}

func (c *tessInfo) header(title string, keys ...infoKey) image.Rectangle {
	return c.statusHeader(title, "", keys...)
}

func (c *tessInfo) statusHeader(title, status string, keys ...infoKey) image.Rectangle {
	minHeight := 32
	if status != "" {
		minHeight = 44
	}
	return c.headerAtLeast(title, status, minHeight, keys...)
}

func (c *tessInfo) headerAtLeast(title, status string, minHeight int, keys ...infoKey) image.Rectangle {
	h := max(minHeight, min(90, c.h/9, c.w/6))
	b := image.Rect(c.gap, c.gap, c.w-c.gap, c.gap+h)
	c.roundFill(b, float64(h)/2, c.pal.card, c.pal.card)
	inner := b.Inset(max(2, c.gap/3))
	back := inner
	back.Max.X = back.Min.X + back.Dy()
	close := "panel-close"
	if c.p.Calendar.Menu || c.p.Calendar.Event != "" {
		close = "panel-cal-back"
	}
	c.button(back, infoKey{id: close, icon: "arrow-left"})
	name := inner
	name.Min.X = back.Max.X + c.gap
	size := inner.Dy()
	if len(keys) > 0 {
		size = max(28, min(size, (name.Dx()-78)/len(keys)-c.gap))
	}
	w := size
	if (len(keys) != 1 || keys[0].text != "") && name.Dx() >= len(keys)*(2*size+c.gap)+max(180, c.w/4) {
		w = 2 * size
	}
	for j := len(keys) - 1; j >= 0; j-- {
		x := name.Max.X
		y := (inner.Min.Y + inner.Max.Y - size) / 2
		slot := image.Rect(x-w, y, x, y+size)
		if k := keys[j]; k.id == "" {
			// A readout reserves header space without becoming a button.
			ink := c.pal.sub
			if k.active {
				ink = tessLegible(swatches["red"], c.pal.card, c.pal)
			}
			icon, label := slot, slot
			if w > size {
				icon.Max.X = icon.Min.X + size*2/3
				label.Min.X = icon.Max.X
			} else {
				icon, label = tessBand(slot, 0, 53), tessBand(slot, 53, 100)
			}
			c.tessKeyIcon(k.icon, icon, min(40, size/2), ink)
			c.tessLine(label, k.text, min(28, size/2), true, ink)
		} else {
			c.button(slot, k)
		}
		name.Max.X = x - w - c.gap
	}
	if margin := max(name.Min.X, c.w-name.Max.X); c.w-2*margin >= max(96, c.w/5) {
		name.Min.X, name.Max.X = margin, c.w-margin
	}
	if status != "" {
		c.tessLine(tessBand(name, 55, 100), status, min(24, max(12, h/4)), false, c.pal.sub)
		name = tessBand(name, 0, 55)
	}
	c.tessLine(name, title, min(48, max(12, h*2/5), name.Dy()), true, c.pal.text)
	return image.Rect(b.Min.X, b.Max.Y+c.gap, b.Max.X, c.h-c.gap)
}

// Keep the last page populated instead of stretching one last hour or
// event across a whole screen. Clamp a stale page after a state update.
func (c *tessInfo) pager(b image.Rectangle, count, per int) (image.Rectangle, int, int) {
	if count <= per {
		return b, 0, count
	}
	n := (count + per - 1) / per
	per = (count + n - 1) / n
	at := min(max(0, c.p.Page), n-1)
	line := b
	line.Min.Y = line.Max.Y - max(28, min(64, c.h/14))
	b.Max.Y = line.Min.Y - c.gap
	side := min(line.Dy()*2, line.Dx()/4)
	if at > 0 {
		c.button(image.Rect(line.Min.X, line.Min.Y, line.Min.X+side, line.Max.Y), infoKey{id: "panel-prev", icon: "chevron-left"})
	}
	if at+1 < n {
		c.button(image.Rect(line.Max.X-side, line.Min.Y, line.Max.X, line.Max.Y), infoKey{id: "panel-next", icon: "chevron-right"})
	}
	line.Min.X += side
	line.Max.X -= side
	c.tessLine(line, fmt.Sprintf("%d / %d", at+1, n), min(27, line.Dy()/2), false, c.pal.sub)
	return b, at * per, min(count, (at+1)*per)
}
