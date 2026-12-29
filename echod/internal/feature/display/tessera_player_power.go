//go:build !dot && !spot

package display

import (
	"image"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func playerOff(t tessera.Placed) bool { return t.State == "off" || t.State == "standby" }

func playerTransport(m *tessera.Playback) bool {
	return m != nil && (m.Previous || m.Play || m.Next)
}

func playerPowerKeys(c *tessera.PlayerControls) []int {
	var keys []int
	if c != nil {
		if c.TurnOn {
			keys = append(keys, mediaPartTurnOn)
		}
		if c.TurnOff {
			keys = append(keys, mediaPartTurnOff)
		}
	}
	return keys
}

// With assumed feedback both directions may be valid. Give each an
// explicit name so a user never has to guess what a toggle would do.
func (r *paint) playerPowerKey(box image.Rectangle, kind int, dual bool, p dashPal, primary bool) {
	fill, ink := lerp(p.card, p.text, .12), p.text
	if primary && kind == mediaPartTurnOn {
		fill, ink = p.accent, p.bg
	} else if primary {
		fill = lerp(p.card, p.accent, .16)
		ink = tessLegible(p.accent, fill, p)
	}
	r.roundFill(box, float64(box.Dy())/2, fill, fill)
	if dual {
		var label string
		if kind == mediaPartTurnOff {
			label = tr("tessera_off")
		} else {
			label = tr("tessera_on")
		}
		r.tessLine(box.Inset(2), label, min(24, box.Dy()*2/5), true, ink)
		return
	}
	r.tessKeyIcon("power", box, box.Dy()*3/5, ink)
}

func (r *paint) playerPowerRow(box image.Rectangle, c *tessera.PlayerControls, p dashPal) []mediaZone {
	keys := playerPowerKeys(c)
	if len(keys) == 0 {
		return nil
	}
	gap := max(4, box.Dy()/5)
	d := min(box.Dy(), (box.Dx()+gap)/len(keys)-gap)
	if d < tessMinKey {
		return nil
	}
	pt := box.Min.Add(image.Pt((box.Dx()+gap-len(keys)*(d+gap))/2, (box.Dy()-d)/2))
	var zones []mediaZone
	for _, kind := range keys {
		at := image.Rectangle{Min: pt, Max: pt.Add(image.Pt(d, d))}
		r.playerPowerKey(at, kind, c.Assumed || len(keys) > 1, p, true)
		zones = append(zones, mediaZone{r: at, kind: kind, scope: c.Scope})
		pt.X += d + gap
	}
	return zones
}
