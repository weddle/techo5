//go:build !dot && !spot

package display

import (
	"image"
	"math"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// This card is local to the Tessera page. Use the reporting tile and its
// revision throughout, even if another tile also represents the same fan.
func (r *paint) tessFanCard(p *tessera.Panel, rev string, adj dashAdjusting, pal dashPal) {
	c := tessInfo{paint: r, p: p, rev: rev, pal: pal, gap: max(5, min(20, min(r.w, r.h)/52))}
	t := p.Tile
	f := t.Fan
	c.pal.accent = tessLevelColor(t, "percentage", pal, pal.card)
	var top []infoKey
	if f.Power != "" {
		top = append(top, infoKey{id: f.Power, icon: "power", active: t.On})
	}
	b := c.header(t.Name, top...)
	keys := fanOptions(f)
	if len(keys) > 0 {
		extra := b
		if b.Dy() > b.Dx()*3/2 && b.Dy() >= 400 {
			extra.Min.Y = b.Max.Y - min(620, b.Dy()/2)
			b.Max.Y = extra.Min.Y - c.gap
		} else {
			extra.Min.X = b.Max.X - min(560, b.Dx()*3/5)
			b.Max.X = extra.Min.X - c.gap
		}
		c.fanKeys(extra, keys)
	}
	width := min(b.Dx(), max(220, b.Dy()*7/6))
	b.Min.X = (b.Min.X + b.Max.X - width) / 2
	b.Max.X = b.Min.X + width
	label := b
	label.Min.Y = label.Max.Y - max(30, min(72, b.Dy()/9))
	b.Max.Y = label.Min.Y
	c.card(b, min(float64(c.gap*2), pal.rad), pal.card)
	speed := f.Percentage
	adjusting := t.Level != nil && adj.entity == t.Entity && adj.kind == "percentage"
	if t.Level != nil {
		if adjusting {
			speed = int(math.Round(max(0, min(100, adj.value))))
		}
		c.fanSlider(b.Inset(c.gap), speed)
	} else {
		icon, ink := "fan-off", pal.sub
		if t.On {
			icon, ink = "fan", c.pal.accent
		}
		c.tessKeyIcon(icon, b, min(104, min(b.Dx(), b.Dy())/2), ink)
	}
	status := tessFanStatus(t, speed, adjusting)
	c.tessLine(label, status, min(52, label.Dy()*2/3), true, pal.text)
	r.setDash(c.zones, r.h)
}

// A stopped fan can retain its previous percentage. The reported
// power state takes precedence until the user previews a new speed.
func tessFanStatus(t tessera.Placed, speed int, adjusting bool) string {
	if speed >= 0 && (t.On || adjusting) {
		return t.Numbers.Percent(speed)
	}
	return fanWord(t.State)
}

func (c *tessInfo) fanSlider(b image.Rectangle, speed int) {
	t := c.p.Tile
	l := t.Level
	mid := (b.Min.X + b.Max.X) / 2
	half := min(108, max(22, b.Dy()/7), b.Dx()/2)
	b.Min.X, b.Max.X = mid-half, mid+half
	rail := lerp(c.pal.card, c.pal.sub, .19)
	rad := float64(max(6, half/4))
	c.roundFill(b, rad, rail, rail)
	// The handle centre, not the top of the fill, follows the finger.
	track := b
	pad := max(6, half/5)
	track.Min.Y += pad
	track.Max.Y -= pad
	y := track.Max.Y - 1 - (track.Dy()-1)*speed/100
	grip := max(2, half/20)
	ink := c.pal.text
	if speed > 0 {
		filled := b
		filled.Min.Y = y - pad
		accent := c.pal.accent
		c.roundFill(filled, min(rad, float64(filled.Dy())/2), accent, accent)
		if colorContrast(ink, accent) < colorContrast(c.pal.bg, accent) {
			ink = c.pal.bg
		}
	}
	c.roundFill(image.Rect(mid-half*2/5, y-grip, mid+half*2/5, y+grip), float64(grip), ink, ink)
	icon := b
	icon.Min.Y = icon.Max.Y - half
	if y+2*grip < icon.Min.Y {
		c.tessKeyIcon("fan", icon, half*3/5, ink)
	} else {
		icon.Max.Y = y - 2*grip
		icon.Min.Y = icon.Max.Y - half
		c.tessKeyIcon("fan", icon, half*3/5, c.pal.text)
	}
	c.hit(b, "slider")
	z := &c.zones[len(c.zones)-1]
	z.tessVertical, z.tessTrack = true, track
	z.adjust = &dashboard.Adjust{Entity: t.Entity, Kind: l.Kind, Value: l.Value, Min: l.Min, Max: l.Max, Step: l.Step}
}

func fanOptions(f *tessera.FanCard) []infoKey {
	var keys []infoKey
	if f.Direction != "" {
		for _, d := range []string{"forward", "reverse"} {
			icon := "rotate-right"
			if d == "reverse" {
				icon = "rotate-left"
			}
			keys = append(keys, infoKey{id: "fan:direction:" + d, icon: icon, text: fanWord(d), active: f.Direction == d})
		}
	}
	if f.Oscillating != nil {
		// The icon describes the function. Like the power key, the lit
		// state reflects the last report, not a predicted device change.
		next, current := "on", "off"
		if *f.Oscillating {
			next, current = "off", "on"
		}
		keys = append(keys, infoKey{id: "fan:oscillate:" + next, icon: "arrow-oscillating", text: fanWord(current), active: *f.Oscillating})
	}
	for _, choice := range f.Presets {
		keys = append(keys, infoKey{id: "fan:preset:" + choice.Value, text: choice.Label, active: f.Preset == choice.Value})
	}
	return keys
}

func (c *tessInfo) fanKeys(b image.Rectangle, keys []infoKey) {
	c.card(b, c.pal.rad, c.pal.card)
	b = b.Inset(c.gap)
	cols := 1
	if b.Dx() >= 320 && len(keys) > 3 {
		cols = 2
	}
	h := max(32, min(74, b.Dx()/(2*cols)-c.gap, c.h/10))
	rows := max(1, (b.Dy()+c.gap)/(h+c.gap))
	if len(keys) > cols*rows {
		rows = max(1, (b.Dy()-max(28, min(64, c.h/14)))/(h+c.gap))
	}
	b, lo, hi := c.pager(b, len(keys), rows*cols)
	rows = (hi - lo + cols - 1) / cols
	h = min(h, (b.Dy()+c.gap)/rows-c.gap)
	y := b.Min.Y + (b.Dy()-rows*(h+c.gap)+c.gap)/2
	w := (b.Dx() + c.gap) / cols
	for i, key := range keys[lo:hi] {
		pt := image.Pt(b.Min.X+i%cols*w, y+i/cols*(h+c.gap))
		c.button(image.Rectangle{Min: pt, Max: pt.Add(image.Pt(w-c.gap, h))}, key)
	}
}
