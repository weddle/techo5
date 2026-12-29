//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
)

// Keep the native Music Assistant browser, queue, artwork and actions.
// The Tessera surface has a Back stack and one category page in place of
// squeezed tabs. Scale lists to the available height on strip displays.
func (r *renderer) tessLibrary(v *libraryView) {
	if v == nil || v.sheet.typing {
		r.libraryBody(v, dashPal{}, true)
		return
	}
	scale := min(max(480, r.w), 2*r.h)
	if scale == r.w {
		r.libraryBody(v, r.tessPalette(), true)
		return
	}
	sub := &renderer{paint: paint{dst: r.dst, w: r.w, h: r.h, font: r.font, fontGen: r.fontGen, textSize: r.textSize, press: r.press, sNum: scale, sDen: drawnFor}}
	sub.fc = r.tessPaint(scale).fc
	sub.libraryBody(v, sub.tessPalette(), true)
	r.zmu.Lock()
	r.libParts = sub.libParts
	r.zmu.Unlock()
}

// Both browsers can say "Albums", but a tap on the same title can play
// it in one and open its tracks in the other. Keep the source visible
// when there is room. A paging indicator has priority on a small screen.
func (r *paint) libraryCaption(width, height int, provider, position string) string {
	if height < 48 || width < 180 {
		return position
	}
	text := provider
	if position != "" {
		text += " · " + position
	}
	if face := r.textFacePx(false, 16); face == nil || r.width(face, text) > width {
		return position
	}
	return text
}

func (r *paint) tessLibraryTitle(title image.Rectangle, name, provider, position string, p dashPal) {
	h := title.Dy()
	if line := r.libraryCaption(title.Dx(), h, provider, position); line != "" && line != name {
		at := tessBand(title, 58, 100)
		r.tessLine(at, line, min(24, at.Dy()*3/4), false, p.sub)
		title.Max.Y = at.Min.Y
	}
	r.tessLine(title, name, min(36, h/2), true, p.text)
}

func (r *renderer) tessLibraryHeader(l *librarySheet, p dashPal) (libGeom, []mediaZone) {
	g := r.libGeometry()
	g.tessera = true
	pad := max(5, min(r.w, r.h)/60)
	g.card = r.dst.Rect.Inset(pad)
	h := min(94, max(43, min(r.h*12/100, r.w/6)))
	g.bar = g.card
	g.bar.Max.Y = g.bar.Min.Y + h
	g.view = g.card
	g.view.Min.Y = g.bar.Max.Y + pad
	g.x0, g.x1 = g.view.Min.X+pad, g.view.Max.X-pad
	g.inner = g.x1 - g.x0
	g.gap = min(36, max(9, g.inner/45))
	// Leave enough height for two lines even at the end of a row.
	labels := min(76, max(48, min(r.w, r.h)/13))
	g.albumRow = max(42, g.albumRow)
	g.trackRow = max(48, g.trackRow)
	step := max(1, g.view.Dy()-labels-r.s(10))
	cols := max(2, (g.inner+110)/208)
	if g.view.Dy() < 470 && g.inner > 560 {
		cols = max(cols, (g.inner+75)/155)
	}
	g.cols = max(cols, (g.inner+g.gap+step+g.gap-1)/(step+g.gap))
	g.tile = max(1, (g.inner+g.gap)/g.cols-g.gap)
	g.tileH = g.tile + labels
	fillCanvas(r.dst, p.bg)
	r.roundFill(g.bar, float64(h)/2, p.card, p.card)
	var zones []mediaZone
	title := g.bar
	key := func(box image.Rectangle, kind int, icon string) {
		face := box.Inset(max(2, h/20))
		bg := lerp(p.card, p.text, .1)
		r.roundFill(face, float64(face.Dy())/2, bg, bg)
		r.tessKeyIcon(icon, face, h/2, p.text)
		zones = append(zones, mediaZone{kind: kind, r: box})
	}
	left := title
	left.Max.X = left.Min.X + h
	back := libPartDone
	word := libWord(libWordLibrary)
	if l.set && !l.categories {
		back, word = libPartCategories, libWord(l.tab)
		if len(l.stack) > 0 {
			back = libPartBack
			if name := l.current().entry.Name; name != "" && l.current().what == libFolder {
				word = name
			}
		}
	}
	key(left, back, "arrow-left")
	title.Min.X += h + pad
	right := func(kind int, name string) {
		box := title
		box.Min.X = box.Max.X - h
		key(box, kind, name)
		title.Max.X -= h
	}
	if l.playing {
		right(libPartNowPlaying, "music-note")
	}
	if l.tab == libAudiobooks && len(l.stack) == 0 && !l.categories && l.set {
		right(libPartSort, "swap-vertical")
		word += " · " + libWord(libWordSortAuthor+l.audiobookSort)
	}
	title.Max.X -= pad
	if title.Dx() > 3*h {
		margin := max(title.Min.X, r.w-title.Max.X)
		title.Min.X, title.Max.X = margin, r.w-margin
	}
	r.tessLibraryTitle(title, word, playerMALibrary, "", p)
	if l.categories {
		zones = append(zones, r.tessCategories(g.view, p, pad)...)
		if z, ok := r.pressPart(zones, r.dst.Rect); ok {
			r.pressOnPart(z.r, p)
		}
	}
	return g, zones
}

func (r *renderer) tessCategories(b image.Rectangle, p dashPal, gap int) []mediaZone {
	cols := 4
	switch {
	case b.Dx() > b.Dy()*2:
		cols = 6
	case b.Dy() > b.Dx()*2:
		cols = 2
	case b.Dx() < b.Dy()*3/2:
		cols = 3
	}
	rows := (libTabs + cols - 1) / cols
	w, h := (b.Dx()+gap)/cols, (b.Dy()+gap)/rows
	var zones []mediaZone
	for i := range libTabs {
		x, y := b.Min.X+i%cols*w, b.Min.Y+i/cols*h
		box := image.Rect(x, y, x+w-gap, y+h-gap)
		rad := float64(min(30, min(box.Dx(), box.Dy())/6))
		r.roundFill(box, rad, p.card, p.card)
		label := box.Inset(max(2, gap/2))
		icon := libTabIcon(i)
		if i == libSearch {
			icon = "magnify"
		}
		if label.Dy() > 48 {
			top := label
			top.Max.Y -= label.Dy() * 2 / 5
			px := min(76, min(top.Dy(), top.Dx())*3/4)
			top.Min.Y += px / 6
			r.tessKeyIcon(icon, top, px, p.accent)
			label.Min.Y = top.Max.Y
		}
		r.tessLine(label, libWord(i), min(32, label.Dy()*2/3), true, p.text)
		zones = append(zones, mediaZone{r: box, kind: libPartTab, index: i})
	}
	return zones
}

func (r *renderer) tessLibraryLabel(box image.Rectangle, name, sub string, ink, muted color.RGBA) {
	title := box
	if sub != "" {
		title.Max.Y -= box.Dy() * 43 / 100
	}
	px := min(28, box.Dy()*45/100)
	r.tessLine(title, name, px, true, ink)
	if sub != "" {
		box.Min.Y = title.Max.Y
		r.tessLine(box, sub, px*4/5, false, muted)
	}
}
