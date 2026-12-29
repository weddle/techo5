//go:build !dot && !spot

package display

import (
	"image"
	"image/color"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Bind the key to the displayed frame. The receiver checks both the row
// selection and the exact capability again before accepting this action.
func playerTileKey(t tessera.Placed, box image.Rectangle, action string) dashTile {
	return dashTile{r: box, entity: t.Entity, tess: t.I + 1, tessGrant: t.Media.Controls.Scope, ctl: "tile:" + action}
}

func (r *paint) playerTilePower(b image.Rectangle, t tessera.Placed, p dashPal) []dashTile {
	var out []dashTile
	for _, part := range r.playerPowerRow(b, t.Media.Controls, p) {
		action := "turn_off"
		if part.kind == mediaPartTurnOn {
			action = "turn_on"
		}
		out = append(out, playerTileKey(t, part.r, action))
	}
	return out
}

// A normal speaker badge can become the power key. Keep a custom icon
// on the name, and never trade away the name to fit the extra control.
func (r *paint) playerTileHeader(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) []dashTile {
	var out []dashTile
	c := t.Media.Controls
	if c != nil && c.TilePower && !playerOff(t) && t.Icon != "" {
		n := len(playerPowerKeys(c))
		d := min(b.Dy(), 72, b.Dx()/4)
		width := n*d + (n-1)*max(4, d/5)
		if n != 0 && d >= tessMinKey && b.Dx()-width >= 68 {
			key := b
			key.Min.Y += (b.Dy() - d) / 2
			key.Max = key.Min.Add(image.Pt(width, d))
			out = r.playerTilePower(key, t, p)
			b.Min.X = key.Max.X + max(4, d/6)
			if t.Icon == "speaker" {
				t.Icon = ""
			}
		}
	}
	r.tessEntityRow(b, t, p, card)
	return out
}

func playerVolume(t tessera.Placed) bool {
	c := t.Media.Controls
	return t.Volume >= 0 || c != nil && c.TileVolume && (c.HasMute || c.Step)
}

// A mute button is independent of a zero level. Keep volume steps on
// the full player, or wherever steps are the only way to set the level.
func (r *paint) playerTileVolume(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, adj dashAdjusting, vertical bool) []dashTile {
	var out []dashTile
	c := t.Media.Controls
	keys := c != nil && c.TileVolume
	mute := keys && c.HasMute
	step := keys && c.Step && (t.Volume < 0 || t.Media.Full)
	size := min(b.Dy(), max(tessMinKey, b.Dx()/6))
	if vertical {
		size = min(b.Dx(), b.Dy()/2)
	}
	gap := max(3, size/8)
	button := func(box image.Rectangle, action, icon string, on bool) {
		fill, ink := lerp(card, p.sub, .17), p.text
		if on {
			fill, ink = p.accent, p.bg
		}
		r.roundFill(box, float64(size)/3, fill, fill)
		r.tessKeyIcon(icon, box, size*3/5, ink)
		out = append(out, playerTileKey(t, box, action))
	}
	if step && b.Dx() >= 3*size+2*gap && (t.Volume < 0 || b.Dx() >= 3*(size+gap)+70) {
		y := b.Min.Y + (b.Dy()-size)/2
		lo := image.Rect(b.Min.X, y, b.Min.X+size, y+size)
		hi := lo.Add(image.Pt(b.Dx()-size, 0))
		button(lo, "volume_down", "volume-minus", false)
		button(hi, "volume_up", "volume-plus", false)
		b.Min.X, b.Max.X = lo.Max.X+gap, hi.Min.X-gap
	}
	if mute {
		key := b
		if vertical {
			key.Min.X += (key.Dx() - size) / 2
			key.Max = key.Min.Add(image.Pt(size, size))
			b.Min.Y = key.Max.Y + gap
		} else {
			key.Min.X = key.Max.X - size
			if t.Volume < 0 {
				key = key.Sub(image.Pt((b.Dx()-size)/2, 0))
			}
			key.Min.Y += (b.Dy() - size) / 2
			key.Min.X += (key.Dx() - size) / 2
			key.Max = key.Min.Add(image.Pt(size, size))
			b.Max.X = key.Min.X - gap
		}
		if t.Media.Muted {
			button(key, "unmute", "volume-off", true)
		} else {
			button(key, "mute", "volume-high", false)
		}
	}
	if t.Volume >= 0 && min(b.Dx(), b.Dy()) >= tessMinKey {
		out = append(out, r.tessVolume(b, t, p, card, adj, vertical))
	}
	return out
}

// In standby, keep the exact player identity and a named state. Never
// present a previous track or its cached volume as an active control.
func (r *paint) playerDormant(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) []dashTile {
	c := t.Media.Controls
	if c == nil || !c.TilePower || (!c.TurnOn && !c.TurnOff) {
		r.tessEntityRow(b, t, p, card)
		return nil
	}
	inset := max(0, (b.Dx()-660)/2)
	b.Min.X += inset
	b.Max.X -= inset
	key := b
	gap := max(4, min(b.Dx(), b.Dy())/22)
	if b.Dx() >= 2*b.Dy() && b.Dx() >= 180 {
		key.Min.X = b.Max.X - min(b.Dx()/2, 154, b.Dy()*2)
		b.Max.X = key.Min.X - gap
		if key.Dy() > 80 {
			key.Min.Y += (key.Dy() - 80) / 2
			key.Max.Y = key.Min.Y + 80
		}
	} else {
		if b.Dy() > 340 {
			b.Min.Y += (b.Dy() - 340) / 2
			b.Max.Y = b.Min.Y + 340
		}
		key.Max.Y = b.Max.Y
		key.Min.Y = b.Max.Y - min(94, max(tessMinKey, b.Dy()/3))
		b.Max.Y = key.Min.Y - gap
	}
	r.tessEntityRow(b, t, p, card)
	return r.playerTilePower(key, t, p)
}
