//go:build !dot && !spot

package display

import (
	"image"
	"time"
)

func (c *tessInfo) runCard(now time.Time) {
	t := c.p.Tile
	keys := t.Keys["run-card"]
	if len(keys) == 0 {
		c.header(t.Name)
		return
	}
	key := keys[0]
	last := t.LastRun(now, screenLang())
	status := last
	label := tr("tessera_run")
	var header []infoKey
	switch key.ID {
	case "run:stop":
		label, status = tr("cancel"), tr("ui_running")
	case "run:activate":
		label = tr("tessera_activate")
	case "run:press":
		label = tr("tessera_press")
	case "run:trigger":
		if len(keys) > 1 {
			k := keys[1]
			header = append(header, infoKey{id: k.ID, icon: k.Icon, active: k.Lit})
			status = tr("ui_off")
			if k.Lit {
				status = tr("ui_on")
			}
		}
	}
	room := c.statusHeader(t.Name, status, header...)
	w, h := min(440, room.Dx()), min(300, room.Dy())
	x, y := (room.Min.X+room.Max.X-w)/2, (room.Min.Y+room.Max.Y-h)/2
	box := image.Rect(x, y, x+w, y+h)
	c.roundFill(box, float64(min(h, w))/9, c.pal.card, c.pal.card)
	inner := box.Inset(min(18, max(4, h/18)))
	word := min(48, inner.Dy()/4)
	if len(header) > 0 && inner.Dy() > 100 {
		line := inner
		line.Min.Y = line.Max.Y - word*3/4
		c.tessLine(line, last, min(22, word/2), false, c.pal.sub)
		inner.Max.Y = line.Min.Y
	}
	d := min(inner.Dx(), inner.Dy()-word)
	x, y = (inner.Min.X+inner.Max.X-d)/2, inner.Min.Y
	disc := image.Rect(x, y, x+d, y+d)
	ink, face := c.pal.accent, lerp(c.pal.card, c.pal.accent, .18)
	if key.Lit {
		ink, face = c.pal.bg, c.pal.accent
	}
	face = c.pressTinted(c.press.on && c.press.at.In(disc), face, ink)
	c.roundFill(disc, float64(d)/2, face, face)
	icon := key.Icon
	if icon == "" {
		icon = t.Icon
	}
	c.tessKeyIcon(icon, disc, d/2, ink)
	c.hit(disc, key.ID)
	inner.Min.Y = disc.Max.Y
	c.tessLine(inner, label, min(32, word*2/3), true, c.pal.text)
}
