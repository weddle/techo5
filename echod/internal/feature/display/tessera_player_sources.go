//go:build !dot && !spot

package display

import (
	"image"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Keep input selection distinct from grouping speakers and browsing music.
// The status row is read-only except for the explicit source button.
func (r *paint) playerStatus(b *image.Rectangle, m *tessera.Playback, p dashPal, out []mediaZone) []mediaZone {
	c := m.Controls
	choose := len(c.Sources) > 0 && b.Dy() >= 54
	if !choose && (m.Title == "" || b.Dy() < 86) {
		return out
	}
	row := *b
	row.Max.Y = row.Min.Y + min(58, max(29, row.Dy()/3))
	b.Min.Y = row.Max.Y + 3
	if choose {
		w := min(row.Dx(), max(150, min(360, row.Dx()*3/5)))
		chip := row
		chip.Min.X = chip.Max.X - w
		if m.Title == "" || row.Dx()-w < 80 {
			chip = chip.Sub(image.Pt((row.Dx()-w)/2, 0))
			row = image.Rectangle{}
		} else {
			row.Max.X = chip.Min.X
		}
		r.roundFill(chip, float64(chip.Dy())/2, p.card, p.card)
		icon := chip
		icon.Min.X = icon.Max.X - chip.Dy()
		r.tessKeyIcon("chevron-down", icon, chip.Dy()*3/5, p.text)
		label := chip
		label.Min.X += chip.Dy() / 4
		label.Max.X = icon.Min.X
		source := c.Source
		if source == "" {
			source = tr("web_deck_source")
		}
		r.tessLine(label, source, min(28, chip.Dy()*3/5), true, p.text)
		out = append(out, mediaZone{kind: mediaPartInputs, r: chip, scope: c.Scope})
	}
	r.tessLine(row, m.State, min(26, row.Dy()*2/3), false, p.sub)
	return out
}

func (r *paint) playerSourceMenu(b image.Rectangle, m mediaSheet, c *tessera.PlayerControls, p dashPal) []mediaZone {
	if c == nil || c.Scope != m.sourceScope || len(c.Sources) == 0 {
		r.tessLine(b, tr("tessera_unavailable"), 32, true, p.sub)
		return nil
	}
	var zones []mediaZone
	gap := max(4, min(18, b.Dy()/50))
	inset := max(0, (b.Dx()-880)/2)
	b.Min.X += inset
	b.Max.X -= inset
	per := max(1, min(8, (b.Dy()+gap)/56))
	if len(c.Sources) > per {
		foot := b
		foot.Min.Y = foot.Max.Y - min(76, max(36, b.Dy()/8))
		b.Max.Y = foot.Min.Y - gap
		per = max(1, min(8, (b.Dy()+gap)/56))
		pages := (len(c.Sources) + per - 1) / per
		for _, dir := range []int{-1, 1} {
			target := m.sourcePage + dir
			if target < 0 || target >= pages {
				continue
			}
			key, icon := foot, "chevron-left"
			if dir < 0 {
				key.Max.X = key.Min.X + key.Dy()
			} else {
				key.Min.X = key.Max.X - key.Dy()
				icon = "chevron-right"
			}
			r.roundFill(key, float64(key.Dy())/2, p.card, p.card)
			r.tessKeyIcon(icon, key, key.Dy()*3/5, p.text)
			zones = append(zones, mediaZone{kind: mediaPartSourcePage, index: target, r: key, scope: c.Scope})
		}
		r.tessLine(foot, strconv.Itoa(m.sourcePage+1)+" / "+strconv.Itoa(pages), min(28, foot.Dy()/2), true, p.sub)
	}
	start := m.sourcePage * per
	if start < 0 || start >= len(c.Sources) {
		return nil
	}
	rows := min(per, len(c.Sources))
	h := min(112, (b.Dy()+gap)/rows)
	b.Min.Y += (b.Dy() - (rows*h - gap)) / 2
	for i := start; i < min(start+per, len(c.Sources)); i++ {
		row := b
		row.Min.Y += (i - start) * h
		row.Max.Y = row.Min.Y + h - gap
		name := c.Sources[i]
		label := row.Inset(gap / 2)
		icon := label
		icon.Max.X = icon.Min.X + min(60, icon.Dy(), icon.Dx()/5)
		label.Min.X = icon.Max.X + gap
		label.Max.X -= gap
		// A clipped row is not a reliable way to choose between two inputs.
		// Wrap the full name if possible. Otherwise leave it unavailable.
		face := r.textFacePx(false, 16)
		if face == nil {
			continue
		}
		lines, cut := r.wrapClipCut(face, name, label.Dx(), max(1, label.Dy()/20))
		ink, fill, mark := p.text, p.card, "chevron-right"
		switch {
		case name == c.Source:
			mark, fill = "check-circle", lerp(p.card, p.accent, .25)
		case cut:
			mark, ink = "minus", p.sub
		default:
			zones = append(zones, mediaZone{kind: mediaPartSource, index: i, r: row, scope: c.Scope})
		}
		radius := float64(min(26, row.Dy()/3))
		r.roundFill(row, radius, fill, fill)
		r.tessKeyIcon(mark, icon, icon.Dy()/2, ink)
		for j, text := range lines {
			box := label
			box.Min.Y += j * label.Dy() / len(lines)
			box.Max.Y = label.Min.Y + (j+1)*label.Dy()/len(lines)
			r.tessLabel(box, text, min(36, box.Dy()*2/3), false, ink, false)
		}
	}
	return zones
}

func (d *Display) playerSourceAction(m *mediaSheet, z mediaZone) {
	if z.scope == 0 || z.scope != m.sourceScope || z.id != "sources:"+strconv.Itoa(m.sourcePage) {
		return
	}
	page := 0
	switch z.kind {
	case mediaPartSource:
		if !playerControl(z.player.tile-1, m.entity, z.player.rev, z.scope, "source", z.index) {
			return
		}
	case mediaPartSourcePage:
		if z.index < 0 || z.index >= 16 || abs(z.index-m.sourcePage) != 1 {
			return
		}
		page = z.index
	default:
		return
	}
	d.editMedia(func(n *mediaSheet) {
		if n.opened == m.opened && n.sourceScope == m.sourceScope {
			n.sourcePage = page
			if z.kind == mediaPartSource {
				n.sourceScope = 0
			}
		}
	})
	d.wake()
}
