//go:build !dot && !spot

package display

import (
	"image"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Keep manager folders independent from the native Music Assistant queue.
// A manager item has no URL or usable media ID on this device. Only the
// receiver can turn a visible row into a scoped selection.
func (d *Display) browseTap(m *mediaSheet, z mediaZone, hold bool) bool {
	var action tessera.BrowseAction
	switch z.kind {
	case mediaPartFolders:
		action = tessera.BrowseRoot
	case mediaPartBack:
		action = tessera.BrowseBack
	case mediaPartTurn:
		action = tessera.BrowseStep
	case mediaPartRetry:
		action = tessera.BrowseRetry
	case mediaPartExpand:
		action = tessera.BrowseInside
	case mediaPartBrowse:
		action = tessera.BrowseChoose
		if hold {
			action = tessera.BrowseInside
		}
	default:
		return false
	}
	if m == nil || z.player == nil || z.player != m.opened || m.browser == nil {
		return true
	}
	id, err := strconv.ParseUint(z.id, 10, 32)
	if err != nil && action != tessera.BrowseRoot {
		return true
	}
	m.browser.Move(uint32(id), action, z.index)
	d.wake()
	return true
}

func browseGrid(w, h int) (int, int) {
	cols := min(8, max(2, (w+75)/182))
	// Keep at least four choices on a small square, with a separate
	// expansion target. On a strip keep the row as tall as possible.
	rows := min(48/cols, max(1, (h+30)/min(216, w/cols+48)))
	if cols <= 3 && rows == 1 {
		rows = 2
	}
	return cols, rows
}

func browseCapacity(w, h int) int {
	cols, rows := browseGrid(w, h)
	return cols * rows
}

func (r *renderer) tessBrowse(f *tessera.BrowsePage, m mediaSheet) {
	p := r.tessPalette()
	fillCanvas(r.dst, p.bg)
	id := strconv.FormatUint(uint64(f.ID), 10)
	pad := max(5, min(r.w, r.h)/60)
	h := min(94, max(43, min(r.h*12/100, r.w/6)))
	b := r.dst.Rect.Inset(pad)
	bar := b
	bar.Max.Y = bar.Min.Y + h
	b.Min.Y = bar.Max.Y + pad
	r.roundFill(bar, float64(h)/2, p.card, p.card)
	var zones []mediaZone
	add := func(rect image.Rectangle, kind, index int) {
		zones = append(zones, mediaZone{r: rect, kind: kind, index: index, player: m.opened, id: id})
	}
	key := func(rect image.Rectangle, icon string, kind, index int) {
		a := rect.Inset(max(2, rect.Dy()/20))
		bg := lerp(p.card, p.text, .11)
		r.roundFill(a, float64(a.Dy())/2, bg, bg)
		r.tessKeyIcon(icon, a, a.Dy()/2, p.text)
		add(rect, kind, index)
	}
	left := bar
	left.Max.X = left.Min.X + h
	key(left, "arrow-left", mediaPartBack, 0)
	title := bar
	title.Min.X = left.Max.X + pad
	cols, rows := browseGrid(r.w, r.h)
	step := cols * rows
	heading := f.Title
	if heading == "" {
		heading = libWord(libWordLibrary)
	}
	next := f.First+step < len(f.Items) || f.Page+1 < f.Pages
	previous := f.First > 0 || f.Page > 0
	if next || previous {
		arrow := bar
		arrow.Min.X = bar.Max.X - h
		if next {
			key(arrow, "chevron-right", mediaPartTurn, step)
		}
		if previous {
			if next {
				arrow = arrow.Sub(image.Pt(h, 0))
			}
			key(arrow, "chevron-left", mediaPartTurn, -step)
		}
		title.Max.X = arrow.Min.X
		if title.Dx() > 240 {
			if f.Pages > 1 {
				heading += " · " + strconv.Itoa(f.Page+1) + "/" + strconv.Itoa(f.Pages)
			} else {
				heading += " · " + strconv.Itoa(f.First/step+1) + "/" + strconv.Itoa((len(f.Items)+step-1)/step)
			}
		}
	}
	title.Max.X -= pad
	if title.Dx() > 3*h {
		margin := max(title.Min.X, r.w-title.Max.X)
		title.Min.X, title.Max.X = margin, r.w-margin
	}
	r.tessLine(title, heading, min(36, h/2), true, p.text)
	switch {
	case f.Loading:
		r.tessLine(b, libWord(libWordLoading), min(44, h/2), false, p.sub)
	case f.Failed:
		w := min(380, b.Dx()*4/5)
		retry := image.Rect((r.w-w)/2, (b.Min.Y+b.Max.Y-h)/2, (r.w+w)/2, (b.Min.Y+b.Max.Y-h)/2+h)
		r.roundFill(retry, float64(h)/2, p.accent, p.accent)
		r.tessLine(retry.Inset(pad), tr("drawer_try_again"), min(36, h/2), true, p.bg)
		add(retry, mediaPartRetry, 0)
	case len(f.Items) == 0:
		r.tessLine(b, libWord(libWordEmpty), min(44, h/2), false, p.sub)
	default:
		colW := (b.Dx() + pad) / cols
		rowH := min(312, colW+55, (b.Dy()+pad)/rows)
		for i := f.First; i < min(f.First+step, len(f.Items)); i++ {
			e := f.Items[i]
			x := b.Min.X + (i-f.First)%cols*colW
			y := b.Min.Y + (i-f.First)/cols*rowH
			box := image.Rect(x, y, x+colW-pad, y+rowH-pad)
			ink := p.text
			if e.Playing {
				ink = p.accent
			} else if !e.Expand && !e.Play {
				ink = p.sub
			}
			label := box
			label.Min.Y = box.Max.Y - min(52, max(22, box.Dy()/5))
			r.tessLine(label, e.Title, min(28, max(14, label.Dy()*2/3)), e.Playing, ink)
			side := min(box.Dx(), label.Min.Y-box.Min.Y)
			art := image.Rect(x+(box.Dx()-side)/2, y, x+(box.Dx()-side)/2+side, y+side)
			tint := libHue(e.Title)
			bg := lerp(p.card, tint, .53)
			rad := float64(min(22, side/6))
			r.roundFill(art, rad, bg, bg)
			icon := e.Icon
			if icon == "" {
				icon = "music-note"
				if e.Expand {
					icon = "folder-music"
				}
			}
			r.tessKeyIcon(icon, art, side/2, tessLegible(p.text, bg, p))
			if e.Playing {
				r.roundStroke(art, rad, float64(max(2, side/43)), p.accent)
			}
			if !e.Play && !e.Expand {
				continue
			}
			// The corner is a second way into a playable album. A short
			// press there never falls through to Play on a small screen.
			if e.Play && e.Expand && box.Dy() >= 74 {
				s := min(56, max(32, side/3))
				corner := image.Rect(box.Max.X-s, box.Min.Y, box.Max.X, box.Min.Y+s)
				key(corner, "chevron-right", mediaPartExpand, i)
				add(image.Rect(box.Min.X, box.Min.Y, corner.Min.X, corner.Max.Y), mediaPartBrowse, i)
				box.Min.Y = corner.Max.Y
			}
			add(box, mediaPartBrowse, i)
		}
	}
	if z, ok := r.pressPart(zones, r.dst.Rect); ok {
		r.pressOnPart(z.r, p)
	}
	r.setMedia(zones, r.dst.Rect)
}
