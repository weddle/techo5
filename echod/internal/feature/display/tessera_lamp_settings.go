//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func lightSettingName(row tessera.LampSetting) string {
	if row.Kind != "effect" {
		return row.Name
	}
	switch screenLang() {
	case "de":
		return "Effekt"
	case "es":
		return "Efecto"
	case "fr":
		return "Effet"
	case "it":
		return "Effetto"
	case "pt":
		return "Efeito"
	case "nl":
		return "Effect"
	case "ja":
		return "エフェクト"
	case "tr":
		return "Efekt"
	case "ru":
		return "Эффект"
	case "pl":
		return "Efekt"
	case "ro":
		return "Efect"
	case "ca":
		return "Efecte"
	}
	return "Effect"
}

func (r *renderer) tessLampSettings(v *lampView) {
	p := r.tessPalette()
	washOver(r.dst, r.dst.Rect, color.RGBA{0, 0, 0, 200})
	short := min(r.w, r.h)
	pad := max(6, min(28, short/40))
	gap := max(4, pad/2)
	head := min(82, max(36, short/10))
	picker := v.picker != nil
	title := v.tile.Name
	n := 0
	if m := v.menu; m != nil {
		n = len(m.Rows)
		if picker {
			n = len(v.choices.Names)
			if v.row >= 0 && v.row < len(m.Rows) {
				title = lightSettingName(m.Rows[v.row])
			}
		}
	}
	w := min(1080, r.w-2*pad)
	h := min(r.h-2*pad, max(290, min(948, (n+1)*132+head)))
	card := image.Rect(0, 0, w, h).Add(image.Pt((r.w-w)/2, (r.h-h)/2))
	r.card(card, min(float64(pad)*1.25, p.rad), p.card)
	b := card.Inset(pad)
	top := image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+head)
	b.Min.Y = top.Max.Y + gap
	var zones []colorZone
	key := lampMenuKey(v.menu, v.choices.ID)
	add := func(at image.Rectangle, kind, index int) {
		zones = append(zones, colorZone{r: at, kind: kind, key: key, value: float64(index), lamp: v.owner})
	}
	button := func(at image.Rectangle, icon string, kind, index int) {
		ink, fill := p.text, lerp(p.card, p.text, .10)
		if kind == lampPartConfirm {
			ink, fill = p.bg, p.accent
		}
		r.roundFill(at, float64(at.Dy())/2, fill, fill)
		r.tessKeyIcon(icon, at, at.Dy()*3/5, ink)
		add(at, kind, index)
	}
	back := top
	back.Max.X = back.Min.X + head
	button(back, "arrow-left", colorPartDone, 0)
	top.Min.X = back.Max.X + gap
	var confirm image.Rectangle
	if picker && v.chosen > 0 && v.chosen <= n {
		confirm = top
		confirm.Min.X = confirm.Max.X - min(head*3, max(head, top.Dx()/3))
		top.Max.X = confirm.Min.X - gap
	}
	if picker && top.Dy() >= 48 {
		r.tessLine(tessBand(top, 0, 40), v.tile.Name, min(23, head/3), false, p.sub)
		top = tessBand(top, 40, 100)
	}
	r.tessLine(top, title, min(42, head*3/5), true, p.text)
	if n == 0 {
		word := tr("tessera_unavailable")
		if v.choices.Loading {
			word = mediaWord(3)
		}
		r.tessLine(b, word, 32, true, p.sub)
		r.setColor(zones, card)
		return
	}
	columns := 1
	if b.Dx() >= 640 && n >= 5 {
		columns = 2
	}
	if picker && b.Dx() >= 900 && n > 8 {
		columns = 3
	}
	rowMin := 64
	if picker {
		rowMin = 54
	}
	rows := func() int { return max(1, min(8, (b.Dy()+gap)/(rowMin+gap), (n+columns-1)/columns)) }
	per := rows() * columns
	if n > per {
		foot := b
		foot.Min.Y = foot.Max.Y - min(60, max(32, b.Dy()/8))
		b.Max.Y = foot.Min.Y - gap
		per = rows() * columns
		pages := (n + per - 1) / per
		page := min(v.page, pages-1)
		side := min(foot.Dy(), (foot.Dx()-72)/4)
		for i, target := range []int{0, page - 1, page + 1, pages - 1} {
			if target < 0 || target >= pages || target == page || (i == 0 || i == 3) && abs(target-page) < 2 {
				continue
			}
			x := foot.Min.X + i*side
			if i > 1 {
				x = foot.Max.X - (4-i)*side
			}
			at := image.Rect(x, foot.Min.Y, x+side, foot.Min.Y+side)
			button(at, []string{"page-first", "chevron-left", "chevron-right", "page-last"}[i], lampPartSettingPage, target)
		}
		foot.Min.X += 2 * side
		foot.Max.X -= 2 * side
		r.tessLine(foot, strconv.Itoa(page+1)+" / "+strconv.Itoa(pages), min(28, foot.Dy()/2), true, p.sub)
	}
	start := min(v.page, (n-1)/per) * per
	dx := (b.Dx() + gap) / columns
	dy := min(145, (b.Dy()+gap)/rows())
	b.Min.Y += (b.Dy() - (dy*rows() - gap)) / 2
	for i := start; i < min(start+per, n); i++ {
		pos := i - start
		origin := b.Min.Add(image.Pt((pos%columns)*dx, (pos/columns)*dy))
		box := image.Rectangle{Min: origin, Max: origin.Add(image.Pt(dx-gap, dy-gap))}
		if picker {
			name := v.choices.Names[i]
			current := v.row >= 0 && v.row < len(v.menu.Rows) && name == v.menu.Rows[v.row].Current
			if r.lampOption(box, name, v.chosen == i+1, current, p) {
				add(box, lampPartOption, i)
				// A resize can move a selection off the visible page or
				// clip its name. Confirm only a fully displayed choice.
				if v.chosen == i+1 {
					if confirm.Dx() >= head*2 {
						r.roundFill(confirm, float64(head)/2, p.accent, p.accent)
						r.tessLine(confirm.Inset(gap), tr("ui_confirm"), min(32, head/2), true, p.bg)
						add(confirm, lampPartConfirm, i)
					} else {
						button(confirm, "check", lampPartConfirm, i)
					}
				}
			}
			continue
		}
		row := v.menu.Rows[i]
		if v.preview == i+1 {
			row.Value = v.number
		}
		at := r.lampSetting(box, row, v.tile.Numbers, p)
		if at.Empty() {
			continue
		}
		if row.Kind == "number" {
			add(at, lampPartNumber, i)
		} else {
			add(at, lampPartSetting, i)
		}
	}
	r.setColor(zones, card)
}

func (r *paint) lampOption(box image.Rectangle, name string, chosen, current bool, p dashPal) bool {
	pad := min(16, max(5, box.Dy()/10))
	label := box.Inset(pad)
	icon := label
	icon.Max.X = icon.Min.X + min(52, label.Dy(), label.Dx()/5)
	label.Min.X = icon.Max.X + pad
	face := r.textFacePx(false, 16)
	if face == nil {
		return false
	}
	lines, cut := r.wrapClipCut(face, name, label.Dx(), max(1, label.Dy()/20))
	fill, ink, mark := lerp(p.card, p.text, .08), p.text, "radiobox-blank"
	switch {
	case cut:
		ink, mark = p.sub, "minus"
	case chosen:
		fill, ink, mark = p.accent, p.bg, "check-circle"
	case current:
		fill, mark = lerp(p.card, p.accent, .2), "radiobox-marked"
	}
	r.card(box, min(float64(box.Dy())/4, p.rad), fill)
	r.tessKeyIcon(mark, icon, min(38, icon.Dx()), ink)
	for i, s := range lines {
		at := label
		at.Min.Y += i * label.Dy() / len(lines)
		at.Max.Y = label.Min.Y + (i+1)*label.Dy()/len(lines)
		r.tessLabel(at, s, min(30, at.Dy()*2/3), false, ink, false)
	}
	return !cut
}

func (r *paint) lampSetting(box image.Rectangle, row tessera.LampSetting, numbers tessera.NumberFormat, p dashPal) image.Rectangle {
	fill := lerp(p.card, p.text, .07)
	r.card(box, min(float64(box.Dy())/4, p.rad), fill)
	pad := min(16, max(5, box.Dy()/12))
	b := box.Inset(pad)
	icon := row.Icon
	if icon == "" {
		icon = "tune"
	}
	mark := b
	mark.Max.X = mark.Min.X + min(54, b.Dx()/6, b.Dy())
	label := b
	face := r.textFacePx(true, 16)
	if face == nil {
		return image.Rectangle{}
	}
	if row.Kind == "number" {
		track := b
		track.Min.Y = track.Max.Y - max(28, track.Dy()*2/5)
		label.Max.Y = track.Min.Y
		mark.Max.Y = label.Max.Y
		text := numbers.Label(strconv.FormatFloat(row.Value, 'f', -1, 64), "")
		value := label
		value.Min.X = value.Max.X - min(value.Dx()/2, max(r.width(face, text), min(148, (value.Dx()-mark.Dx()-pad)/3)))
		label.Max.X = value.Min.X - pad
		if label.Max.X-mark.Max.X-pad >= r.width(face, row.Name) {
			r.tessKeyIcon(icon, mark, min(mark.Dy(), mark.Dx())*3/4, p.accent)
			label.Min.X = mark.Max.X + pad
		}
		r.tessLabel(label, row.Name, min(32, label.Dy()*2/3), true, p.text, false)
		r.tessLine(value, text, min(32, label.Dy()*2/3), true, p.text)
		if r.width(face, row.Name) > label.Dx() || r.width(face, text) > value.Dx() {
			return image.Rectangle{}
		}
		y := track.Min.Y + track.Dy()/2
		thick := max(3, track.Dy()/10)
		bar := image.Rect(track.Min.X, y-thick, track.Max.X, y+thick)
		x := bar.Min.X + int(float64(bar.Dx()-1)*(row.Value-row.Min)/(row.Max-row.Min))
		base := lerp(fill, p.accent, .25)
		r.roundFill(bar, float64(thick), base, base)
		r.roundFillClip(bar, float64(thick), x, p.accent)
		thumb := min(track.Dy()/3, 13)
		r.roundFill(image.Rect(x-thumb, y-thumb, x+thumb, y+thumb), float64(thumb), p.text, p.text)
		return track
	}
	chev := b
	chev.Min.X = chev.Max.X - min(46, b.Dx()/8)
	label.Max.X = chev.Min.X - pad
	name := lightSettingName(row)
	if label.Max.X-mark.Max.X-pad >= r.width(face, name) {
		r.tessKeyIcon(icon, mark, mark.Dx()*3/4, p.accent)
		label.Min.X = mark.Max.X + pad
	}
	if row.Current != "" {
		r.tessLabel(tessBand(label, 52, 100), row.Current, min(27, label.Dy()/3), false, p.sub, false)
		label = tessBand(label, 0, 52)
	}
	r.tessLabel(label, name, min(34, label.Dy()*2/3), true, p.text, false)
	if r.width(face, name) > label.Dx() {
		r.tessKeyIcon("minus", chev, chev.Dx()*3/4, p.sub)
		return image.Rectangle{}
	}
	r.tessKeyIcon("chevron-right", chev, chev.Dx()*3/4, p.sub)
	return box
}
