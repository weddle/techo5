//go:build !dot && !spot

package display

import (
	"image"
	"image/color"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The manager identifies the media class with its icon. A thumbnail
// flag alone cannot supply album art. Keep this path entirely local,
// including for items that happen to be named like a URL.
func browseMark(e tessera.BrowseItem, p dashPal) (string, color.RGBA) {
	icon := e.Icon
	if icon == "" {
		switch {
		case e.Expand && e.Play:
			icon = libIcon("playlist")
		case e.Expand:
			icon = libIcon("browse")
		case e.Play:
			icon = libIcon("track")
		default:
			icon = "music-note-off"
		}
	}
	if e.Playing {
		return icon, p.accent
	}
	if !e.Expand && !e.Play {
		return icon, p.sub
	}
	switch icon {
	case "playlist-music", "playlist-play":
		return icon, swatches["mint"]
	case "album":
		return icon, swatches["purple"]
	case "music", "music-note":
		return icon, swatches["orange"]
	case "account-music":
		return icon, swatches["pink"]
	}
	return icon, p.accent
}

// An expandable item that also plays gets two distinct keys. On a
// folder with no play action the whole row opens its contents.
func (r *paint) tessBrowseRow(box image.Rectangle, e tessera.BrowseItem, p dashPal, sleeve bool) (primary, open image.Rectangle) {
	icon, hue := browseMark(e, p)
	fill, ink := p.card, p.text
	if e.Playing {
		fill = lerp(fill, p.accent, .09)
		ink = tessLegible(p.accent, fill, p)
	} else if !e.Expand && !e.Play {
		ink = p.sub
	}
	rad := float64(min(24, box.Dy()/4))
	r.card(box, rad, fill)
	if e.Playing {
		r.roundStroke(box, rad, float64(min(5, max(2, box.Dy()/36))), p.accent)
	}
	if e.Expand || e.Play {
		primary = box
	}
	pad := max(4, min(14, box.Dy()/9, box.Dx()/20))
	b := box.Inset(pad)
	if e.Expand {
		w := min(64, b.Dy(), max(32, box.Dx()/6))
		if !e.Play {
			w = min(w, box.Dx()/8)
		}
		trail := image.Rect(b.Max.X-w, b.Min.Y+(b.Dy()-w)/2, b.Max.X, b.Min.Y+(b.Dy()+w)/2)
		if e.Play {
			open = trail
			primary.Max.X = open.Min.X - pad/2
			ground := lerp(fill, p.text, .14)
			r.roundFill(trail, float64(w)/2, ground, ground)
		}
		r.tessKeyIcon("chevron-right", trail, w*4/5, ink)
		b.Max.X = trail.Min.X - pad/2
	}
	if sleeve {
		// Place both the symbol and its caption on the primary side.
		// The separate disclosure key never intrudes into either one.
		label := tessBand(b, 62, 100)
		top := tessBand(b, 0, 62)
		d := min(top.Dy(), top.Dx(), 140)
		folder := e.Expand && !e.Play
		if folder {
			// The chevron is a hint on one full-width target.
			label.Max.X = box.Max.X - pad
			top.Max.X = label.Max.X
			d = min(d, 112, top.Dx()*2/3)
		}
		center := top.Min.Add(top.Max).Div(2)
		mark := image.Rect(center.X-d/2, center.Y-d/2, center.X+(d+1)/2, center.Y+(d+1)/2)
		rad := float64(d) / 8
		if folder || icon == "account-music" {
			rad = float64(d) / 2
		}
		ground := lerp(fill, hue, .32)
		r.roundFill(mark, rad, ground, lerp(fill, hue, .13))
		r.tessKeyIcon(icon, mark, d*3/5, tessLegible(hue, ground, p))
		if e.Play {
			badge := max(23, d/3)
			r.libraryPlayBadge(image.Rectangle{Min: mark.Max.Sub(image.Pt(badge, badge)), Max: mark.Max}, hue, p)
		}
		r.libraryName(label, e.Title, min(36, max(18, box.Dx()/8)), folder || e.Playing, ink, true)
		return
	}
	// Reserve the lower corner for the Play badge. It belongs to
	// the whole primary action and must not obscure the class icon.
	size := min(90, b.Dy(), box.Dx()/4)
	extra := 0
	if e.Play {
		extra = max(6, size/6)
	}
	d := size - extra
	mark := image.Rect(b.Min.X, b.Min.Y+(b.Dy()-size)/2, b.Min.X+d, b.Min.Y+(b.Dy()-size)/2+d)
	ground := lerp(fill, hue, .19)
	r.roundFill(mark, float64(d)/2, ground, ground)
	r.tessKeyIcon(icon, mark, d*2/3, tessLegible(hue, ground, p))
	if e.Play {
		badge := min(size, max(18, size/2))
		end := mark.Max.Add(image.Pt(extra, extra))
		r.libraryPlayBadge(image.Rectangle{Min: end.Sub(image.Pt(badge, badge)), Max: end}, hue, p)
	}
	b.Min.X += size + pad
	r.libraryName(b, e.Title, min(36, max(18, box.Dx()/9)), e.Playing, ink, false)
	return
}

func (r *paint) libraryPlayBadge(box image.Rectangle, hue color.RGBA, p dashPal) {
	r.roundFill(box, float64(box.Dy())/2, hue, hue)
	r.tessKeyIcon("play", box, box.Dy(), tessLegible(p.bg, hue, p))
}

// Try breaking at a word before shrinking a name to one tiny line.
// Both lines use the same face. Keep explicit ellipses on long titles.
func (r *paint) libraryName(b image.Rectangle, name string, maxPx int, bold bool, ink color.RGBA, center bool) {
	for _, px := range [...]int{36, 32, 28, 24, 22, 20, 18, 16, 14} {
		if px > maxPx || px > b.Dy() {
			continue
		}
		f := r.textFacePx(bold, px)
		if f == nil {
			continue
		}
		m := f.Metrics()
		h := m.Ascent.Ceil() + m.Descent.Ceil()
		if h <= 0 || h > b.Dy() {
			continue
		}
		lines, cut := r.wrapClipCut(f, name, b.Dx(), min(2, b.Dy()/h))
		if cut && px > 14 {
			continue
		}
		y := b.Min.Y + (b.Dy()-h*len(lines))/2
		for _, line := range lines {
			r.tessLabel(image.Rect(b.Min.X, y, b.Max.X, y+h), line, px, bold, ink, center)
			y += h
		}
		return
	}
	r.tessLabel(b, name, maxPx, bold, ink, center)
}
