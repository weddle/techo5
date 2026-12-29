//go:build !dot && !spot

package display

import (
	"image"

	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// The only hit zone belongs to the back key. Keep the state independent of
// the configured tile subtitle, icon and any pending confirmation text.
func (c *tessInfo) lockCard() {
	t := c.p.Tile
	b := c.statusHeader(t.Name, tr("web_tabs_status"))
	w := min(b.Dx(), max(184, b.Dy()*3/4))
	h := min(b.Dy(), w*4/3)
	at := b.Min.Add(image.Pt((b.Dx()-w)/2, (b.Dy()-h)/2))
	card := image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}
	c.roundFill(card, float64(min(24, w/10)), c.pal.card, c.pal.card)

	word, _ := locale.State(screenLang(), "lock", t.State)
	icon, ink := "lock", tessSignal(t, c.pal, c.pal.card)
	switch t.State {
	case "locked":
	case "unlocked":
		icon = "lock-open-variant"
	case "open":
		icon, ink = "door-open", tessLegible(swatches["red"], c.pal.card, c.pal)
	case "jammed":
		icon = "lock-alert"
	case "opening", "locking", "unlocking":
		icon, ink = "lock-clock", tessLegible(rgb(0xff9945), c.pal.card, c.pal)
	default:
		icon, ink, word = "lock-question", c.pal.sub, tr("ui_unknown")
	}
	side := min(w*2/5, h*3/10, 228)
	at = card.Min.Add(image.Pt((w-side)/2, h*45/100-side/2))
	badge := image.Rectangle{Min: at, Max: at.Add(image.Pt(side, side))}
	bg := lerp(c.pal.card, ink, .17)
	c.roundFill(badge, float64(side)/2, bg, bg)
	c.tessKeyIcon(icon, badge, side*2/5, ink)
	label := card.Inset(c.gap)
	label.Min.Y = badge.Max.Y + c.gap
	label.Max.Y = min(label.Max.Y, label.Min.Y+max(28, h/10))
	c.tessLine(label, word, min(40, max(16, h/22)), true, c.pal.text)
}
