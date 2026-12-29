//go:build !dot && !spot

package display

import (
	"image"
	"time"
)

// The timer face already knows whether the sender reported a deadline,
// paused remainder or idle preset. A missing face can also mean the user
// chose a custom subtitle or the timer is waiting for a state update.
func (c *tessInfo) timerCard(now time.Time) {
	t := c.p.Tile
	var reading string
	if f := t.Face; f != nil && f.Kind == "timer" {
		_, reading = tessCountdown(f, now)
	} else if t.AutoCaption {
		reading = "—"
	}
	b := c.statusHeader(t.Name, reading)
	keys := t.Keys["buttons"]
	if t.Passive || t.Gone || len(keys) == 0 {
		return
	}
	height := max(44, min(108, c.h/9, c.w/5))
	width := min(b.Dx(), max(360, c.w*3/5), len(keys)*height*5)
	x, y := (c.w-width)/2, b.Min.Y+(b.Dy()-height*3/2-c.gap)/2
	at := image.Rect(x, y, x+width, y+height/2)
	c.tessLabel(at, t.Value, max(16, height/3), false, c.pal.text, false)
	y = at.Max.Y + c.gap
	for i, key := range keys {
		var label string
		switch key.ID {
		case "start":
			label = tr("ui_start")
		case "pause":
			label = tr("web_log_pause")
		case "cancel":
			label = tr("cancel")
		default:
			continue
		}
		if key.Disabled {
			continue
		}
		x := at.Min.X + i*(width+c.gap)/len(keys)
		right := at.Min.X + (i+1)*(width+c.gap)/len(keys) - c.gap
		c.button(image.Rect(x, y, right, y+height), infoKey{id: key.ID, text: label, active: key.ID != "cancel"})
	}
}
