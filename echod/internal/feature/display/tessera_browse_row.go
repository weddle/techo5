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
func (r *paint) tessBrowseRow(box image.Rectangle, e tessera.BrowseItem, p dashPal) (primary, open image.Rectangle) {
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
		r.roundStroke(box, rad, float64(max(2, box.Dy()/34)), p.accent)
	}
	if e.Expand || e.Play {
		primary = box
	}
	pad := max(4, min(16, box.Dy()/9))
	b := box.Inset(pad)
	if e.Expand {
		w := min(58, b.Dy(), max(28, box.Dx()/6))
		trail := image.Rect(b.Max.X-w, b.Min.Y+(b.Dy()-w)/2, b.Max.X, b.Min.Y+(b.Dy()+w)/2)
		if e.Play {
			open = trail
			primary.Max.X = open.Min.X - pad/2
			ground := lerp(fill, p.text, .11)
			r.roundFill(trail, float64(w)/2, ground, ground)
		}
		r.tessKeyIcon("chevron-right", trail, w*2/3, ink)
		b.Max.X = trail.Min.X - pad
	}
	size := min(74, b.Dy(), max(26, box.Dx()/5))
	mark := image.Rect(b.Min.X, b.Min.Y+(b.Dy()-size)/2, b.Min.X+size, b.Min.Y+(b.Dy()+size)/2)
	ground := lerp(fill, hue, .19)
	r.roundFill(mark, float64(size)/2, ground, ground)
	r.tessKeyIcon(icon, mark, size*2/3, tessLegible(hue, ground, p))
	if e.Play && e.Expand {
		// A play mark on the main target distinguishes it from the
		// separate chevron that opens an album without starting it.
		// Keep it legible on the 33px marks used by a compact panel.
		d := min(size, max(16, size*2/5))
		badge := image.Rect(mark.Max.X-d, mark.Max.Y-d, mark.Max.X, mark.Max.Y)
		r.roundFill(badge, float64(d)/2, hue, hue)
		r.tessKeyIcon("play", badge, d, tessLegible(p.bg, hue, p))
	}
	b.Min.X = mark.Max.X + pad
	px := min(28, max(16, b.Dy()/2))
	face := r.textFacePx(e.Playing, 18)
	if face != nil && b.Dy() >= 48 && r.width(face, e.Title) > b.Dx() {
		lines, _ := r.wrapClipCut(face, e.Title, b.Dx(), 2)
		if len(lines) == 2 {
			h := min(34, b.Dy()/2)
			mid := b.Min.Y + b.Dy()/2
			for i, line := range lines {
				at := image.Rect(b.Min.X, mid+(i-1)*h, b.Max.X, mid+i*h)
				r.tessLabel(at, line, min(px, h*3/4), e.Playing, ink, false)
			}
			return
		}
	}
	r.tessLabel(b, e.Title, px, e.Playing, ink, false)
	return
}
