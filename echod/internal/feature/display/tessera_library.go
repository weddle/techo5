//go:build !dot && !spot

package display

import (
	"image"
	"image/color"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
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
	g.gap = min(36, max(9, min(g.inner/45, g.view.Dy()/22)))
	// Leave enough height for two lines even at the end of a row.
	labels := min(96, max(52, min(r.w, r.h)/10))
	g.albumRow = max(44, g.albumRow)
	g.trackRow = max(54, g.trackRow)
	step := max(1, g.view.Dy()-labels-r.s(10))
	// Size covers for this panel, independent of how many entries
	// have arrived so far. Keep at least one full row above the fold.
	pitch := min(350, max(155, min(r.w, r.h)/3))
	cols := max(2, (g.inner+pitch/2)/pitch)
	if g.inner < 300 && g.view.Dy() > g.inner*3 {
		cols = 1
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
				word = dashboard.CleanName(name)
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
	case b.Dy() > b.Dx()*4:
		cols = 1
	case b.Dy() > b.Dx()*2:
		cols = 2
	case b.Dx() < b.Dy()*3/2:
		cols = 3
	}
	rows := (libTabs + cols - 1) / cols
	w := min(420, (b.Dx()+gap)/cols-gap)
	h := min(222, (b.Dy()+gap)/rows-gap)
	var zones []mediaZone
	for i := range libTabs {
		box := libraryCell(b, libTabs, cols, gap, w, h, i)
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
		r.tessLine(label, libWord(i), min(32, label.Dy()*2/3, max(14, label.Dx()/5)), label.Dx() >= 90, p.text)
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

// Keep the message in the space left by the header and any search
// field or player note. The Search action, when offered, stays with it.
func (r *paint) tessLibraryStatus(b image.Rectangle, icon, msg, hint, button string, pal dashPal) image.Rectangle {
	if icon == "" {
		icon = "timer-sand"
	}
	unit := min(84, b.Dy()/5)
	total := unit * 2
	if hint != "" {
		total += unit * 3 / 2
	}
	if button != "" {
		total += unit * 3 / 2
	}
	y := b.Min.Y + (b.Dy()-total)/2
	next := func(h int) image.Rectangle {
		line := image.Rect(b.Min.X, y, b.Max.X, y+h)
		y += h
		return line
	}
	r.tessKeyIcon(icon, next(unit), unit*4/5, pal.sub)
	r.libraryName(next(unit), msg, min(36, unit*2/3), true, pal.text, true)
	if hint != "" {
		r.libraryName(next(unit*3/2), hint, min(24, unit/2), false, pal.sub, true)
	}
	if button != "" {
		y += unit / 3
		search := next(unit)
		margin := max(0, (b.Dx()-min(360, unit*5))/2)
		search.Min.X += margin
		search.Max.X -= margin
		return search
	}
	return image.Rectangle{}
}

// A strip display uses the small overall sheet scale but has room for
// a full label. Keep a clear symbol alone on the narrowest album page.
func (r *paint) tessLibraryPill(b image.Rectangle, icon, word string, ink color.RGBA) {
	side := min(40, b.Dy()*2/3)
	px := min(28, b.Dy()/2)
	space := side / 3
	width := b.Dx() - side - 3*space
	for _, size := range [...]int{28, 24, 22, 20, 18, 16, 14} {
		if size > px {
			continue
		}
		f := r.textFacePx(true, size)
		if f == nil || r.width(f, word) > width {
			continue
		}
		w := r.width(f, word)
		x := b.Min.X + (b.Dx()-side-space-w)/2
		r.tessKeyIcon(icon, image.Rect(x, b.Min.Y, x+side, b.Max.Y), side, ink)
		x += side + space
		r.tessLine(image.Rect(x, b.Min.Y, x+w, b.Max.Y), word, size, true, ink)
		return
	}
	r.tessKeyIcon(icon, b, side, ink)
}
