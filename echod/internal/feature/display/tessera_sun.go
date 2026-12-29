//go:build !dot && !spot

package display

import "image"

func (c *tessInfo) sunCard() {
	t := c.p.Tile
	status := tr("tessera_below_horizon")
	if t.State == "above_horizon" {
		status = tr("tessera_above_horizon")
	}
	room := c.statusHeader(t.Name, status)
	rise, set := t.Face.SunTimes(t.Clock24h)
	w, h := min(660, room.Dx()), min(160, (room.Dy()-c.gap)/2)
	x, y := (room.Min.X+room.Max.X-w)/2, (room.Min.Y+room.Max.Y-2*h-c.gap)/2
	for _, event := range []struct{ icon, name, value string }{
		{"weather-sunset-up", tr("tessera_sunrise"), rise},
		{"weather-sunset-down", tr("tessera_sunset"), set},
	} {
		b := image.Rect(x, y, x+w, y+h)
		c.roundFill(b, float64(min(w, h))/6, c.pal.card, c.pal.card)
		icon := b
		icon.Max.X = icon.Min.X + min(h, w/3)
		c.tessKeyIcon(event.icon, icon, icon.Dx()*2/3, c.pal.accent)
		b.Min.X, b.Max.X = icon.Max.X, b.Max.X-c.gap
		c.tessLine(tessBand(b, 5, 44), event.name, min(32, h/4), false, c.pal.sub)
		if event.value == "" {
			event.value = "—"
		}
		c.tessLine(tessBand(b, 41, 94), event.value, min(60, h*2/5), true, c.pal.text)
		y += h + c.gap
	}
}
