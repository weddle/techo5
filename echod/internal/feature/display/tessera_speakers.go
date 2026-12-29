//go:build !dot && !spot

package display

import (
	"image"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Keep the manager's output selector separate from Music Assistant's
// speaker list and from this player's own input selector.
func (r *paint) outputChip(slot image.Rectangle, menu *tessera.SpeakerMenu, p dashPal) image.Rectangle {
	h := min(slot.Dy(), slot.Dx(), 72)
	title := menu.Title
	if title == "" {
		title = mediaWord(1)
	}
	width := h
	px := min(32, h/2)
	if face := r.textFacePx(true, px); face != nil && slot.Dx() >= h+64 {
		width = min(slot.Dx(), r.width(face, title)+h*8/5)
	}
	box := slot
	box.Min.X += (box.Dx() - width) / 2
	box.Min.Y += (box.Dy() - h) / 2
	box.Max = box.Min.Add(image.Pt(width, h))
	fill := lerp(p.card, p.accent, .19)
	chip := box.Inset(max(2, h/15))
	r.roundFill(chip, float64(chip.Dy())/2, fill, fill)
	icon := chip
	if width > h {
		icon.Max.X = icon.Min.X + chip.Dy()*3/4
		arrow := chip
		arrow.Min.X = arrow.Max.X - chip.Dy()*2/3
		label := chip
		label.Min.X, label.Max.X = icon.Max.X, arrow.Min.X
		// On compact panels keep the group count ahead of the arrow.
		if font := r.textFacePx(true, 16); font != nil && r.width(font, title) > label.Dx() {
			label.Max.X = chip.Max.X - h/5
			px = 14
		} else {
			r.tessKeyIcon("chevron-down", arrow, h/2, p.text)
		}
		r.tessLine(label, title, px, true, p.text)
	}
	r.tessKeyIcon("speaker", icon, h/2, p.text)
	return box
}

func (m mediaSheet) outputID() string {
	return "outputs:" + strconv.Itoa(m.outputPage)
}

func (r *renderer) tessSpeakers(v *mediaView, t tessera.Placed) {
	m, menu := v.sheet, t.Media.Outputs
	p := r.tessPalette()
	fillCanvas(r.dst, p.bg)
	gap, h := browseHeader(r.w, r.h)
	b := r.dst.Rect.Inset(gap)
	header := b
	header.Max.Y = header.Min.Y + h
	b.Min.Y = header.Max.Y + gap
	r.roundFill(header, float64(h)/2, p.card, p.card)
	var zones []mediaZone
	add := func(box image.Rectangle, kind, index int) {
		zones = append(zones, mediaZone{r: box, kind: kind, index: index, player: m.opened, scope: m.outputScope, id: m.outputID()})
	}
	key := func(icon string, box image.Rectangle, kind, index int) {
		a := box.Inset(max(2, h/18))
		fill := lerp(p.card, p.text, .11)
		r.roundFill(a, float64(a.Dy())/2, fill, fill)
		r.tessKeyIcon(icon, a, h/2, p.text)
		add(box, kind, index)
	}
	back := header
	back.Max.X = back.Min.X + h
	key("arrow-left", back, mediaPartDone, 0)
	header.Min.X = back.Max.X + gap
	header.Max.X -= gap
	if menu == nil || m.outputScope != menu.Scope || len(menu.Rows) == 0 {
		r.tessLine(header, mediaWord(1), min(34, h/2), true, p.text)
		r.tessLine(b, tr("tessera_unavailable"), 32, true, p.sub)
		r.setMedia(zones, r.dst.Rect)
		return
	}
	// Wide rows keep name, level and group key side by side. A narrow
	// screen needs a second line so the volume rail remains easy to reach.
	pitch := 60
	if b.Dx() < 460 {
		pitch = 90
	}
	count := len(menu.Rows)
	per := max(1, min(count, (b.Dy()+gap)/pitch))
	pages := (count + per - 1) / per
	position := ""
	if pages > 1 {
		position = strconv.Itoa(m.outputPage+1) + " / " + strconv.Itoa(pages)
		for _, step := range []int{1, -1} {
			target := m.outputPage + step
			if target < 0 || target >= pages {
				continue
			}
			side := header
			side.Min.X = side.Max.X - h
			icon := "chevron-right"
			if step < 0 {
				icon = "chevron-left"
			}
			key(icon, side, mediaPartOutputPage, target)
			header.Max.X = side.Min.X
		}
	}
	r.tessLibraryTitle(header, mediaWord(1), playerHAFolders, position, p)
	inset := max(0, (b.Dx()-1080)/2)
	b.Min.X += inset
	b.Max.X -= inset
	height := min(136, (b.Dy()+gap)/per)
	b.Min.Y += (b.Dy() - per*height + gap) / 2
	first := m.outputPage * per
	for i := first; i < min(first+per, count); i++ {
		row := b
		row.Min.Y += (i - first) * height
		row.Max.Y = row.Min.Y + height - gap
		entry := menu.Rows[i]
		if z := v.outputDrag; z != nil && z.scope == menu.Scope && z.index == i && entry.Level >= 0 {
			entry.Level = v.outputLevel
		}
		button, kind, rail := r.speakerRow(row, entry, t.Numbers, p)
		if kind != 0 {
			add(button, kind, i)
		}
		if !rail.Empty() {
			add(rail, mediaPartOutputVolume, i)
		}
	}
	if z, ok := r.pressPart(zones, r.dst.Rect); ok && mediaPartActs(z, m) {
		r.pressOnPart(z.r, p)
	}
	r.setMedia(zones, r.dst.Rect)
}

func (r *paint) speakerRow(row image.Rectangle, speaker tessera.Speaker, numbers tessera.NumberFormat, p dashPal) (image.Rectangle, int, image.Rectangle) {
	gap := max(4, min(13, row.Dy()/12))
	fill, mark := p.card, "speaker"
	if speaker.Active {
		fill, mark = lerp(fill, p.accent, .12), "check-circle"
	}
	radius := float64(min(26, row.Dy()/3))
	r.roundFill(row, radius, fill, fill)
	label := row.Inset(gap)
	var rail image.Rectangle
	narrow := row.Dx() < 460
	if narrow && speaker.Level >= 0 {
		rail = label
		rail.Min.Y += label.Dy() / 2
		label.Max.Y = rail.Min.Y
	}
	icon := label
	side := min(66, label.Dy(), row.Dx()/6)
	icon.Max.X = icon.Min.X + side
	label.Min.X = icon.Max.X + gap
	r.tessKeyIcon(mark, icon, side*3/5, p.text)
	var button image.Rectangle
	var kind int
	glyph := ""
	switch speaker.Change {
	case tessera.SpeakerPick:
		kind, glyph = mediaPartOutputPick, "play"
	case tessera.SpeakerJoin:
		kind, glyph = mediaPartOutputJoin, "plus"
	case tessera.SpeakerLeave:
		kind, glyph = mediaPartOutputLeave, "minus"
	}
	if kind != 0 {
		button = label
		button.Min.X = button.Max.X - side
		button.Min.Y += (button.Dy() - side) / 2
		button.Max.Y = button.Min.Y + side
		label.Max.X = button.Min.X - gap
	}
	if !narrow && speaker.Level >= 0 {
		rail = label
		rail.Min.X += label.Dx() * 2 / 5
		rail.Min.Y += max(0, (rail.Dy()-68)/2)
		rail.Max.Y = min(rail.Max.Y, rail.Min.Y+68)
		label.Max.X = rail.Min.X - gap
	}
	// Only a fully visible name can identify a speaker for a command.
	face := r.textFacePx(false, 16)
	if face == nil {
		return image.Rectangle{}, 0, image.Rectangle{}
	}
	lines, cut := r.wrapClipCut(face, speaker.Name, label.Dx(), max(1, label.Dy()/21))
	for i, line := range lines {
		box := label
		box.Min.Y += i * label.Dy() / len(lines)
		box.Max.Y = label.Min.Y + (i+1)*label.Dy()/len(lines)
		r.tessLabel(box, line, min(34, box.Dy()*2/3), false, p.text, false)
	}
	if cut {
		return image.Rectangle{}, 0, image.Rectangle{}
	}
	if kind != 0 {
		key := lerp(fill, p.text, .16)
		r.roundFill(button, float64(side)/2, key, key)
		r.tessKeyIcon(glyph, button, side*3/5, p.text)
	}
	if !rail.Empty() {
		rail = r.tessVolumeRail(rail, tessera.Placed{Numbers: numbers}, p, fill, float64(speaker.Level), true)
	}
	return button, kind, rail
}
