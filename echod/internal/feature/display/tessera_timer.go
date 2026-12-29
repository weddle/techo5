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
	b := c.headerAtLeast(t.Name, "", 48)
	keys := t.Keys["buttons"]
	if t.Passive || t.Gone || len(keys) == 0 {
		return
	}
	var reading string
	var left, total int
	if f := t.Face; f != nil && f.Kind == "timer" {
		left, reading = tessCountdown(f, now)
		if t.State != "idle" && left <= f.Duration {
			total = f.Duration
		}
	} else if t.AutoCaption {
		reading = "—"
	}

	// Fit the readout to the short side of the available space. Keep the
	// controls fixed as digits change or a missing deadline arrives.
	height := max(44, min(108, c.h/9, c.w/5))
	width := min(b.Dx()-2*c.gap, max(360, c.w*3/5), height*10)
	state := max(24, height/2)
	digits := min(width/2, b.Dy()*2/5)
	rail := max(5, height/8)
	x := (c.w - width) / 2
	y := b.Min.Y + (b.Dy()-state-digits-rail-height-4*c.gap)/2
	if reading == "" {
		// An explicit subtitle replaces the automatic countdown.
		c.tessLine(image.Rect(x, y, x+width, y+state+digits), t.Value, height, true, c.pal.text)
	} else {
		c.tessLine(image.Rect(x, y, x+width, y+state), t.Value, max(16, height/3), false, c.pal.sub)
		c.tessLine(image.Rect(x, y+state, x+width, y+state+digits), reading, digits, true, c.pal.text)
	}
	y += state + digits + c.gap
	if total > 0 {
		ink := c.pal.accent
		if t.State == "paused" {
			ink = c.pal.sub
		}
		bar := image.Rect(x, y, x+width, y+rail)
		bg := lerp(c.pal.card, ink, .25)
		c.roundFill(bar, float64(rail)/2, bg, bg)
		if w := int(float64(width) * float64(left) / float64(total)); w > 0 {
			bar.Max.X = x + w
			c.roundFill(bar, float64(min(w, rail))/2, ink, ink)
		}
	}
	y += rail + 3*c.gap
	width = min(width, len(keys)*height*5)
	start := (c.w - width) / 2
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
		x := start + i*(width+c.gap)/len(keys)
		right := start + (i+1)*(width+c.gap)/len(keys) - c.gap
		c.button(image.Rect(x, y, right, y+height), infoKey{id: key.ID, text: label, active: key.ID != "cancel"})
	}
}
