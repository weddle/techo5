//go:build !dot && !spot

package display

import (
	"image/color"

	"golang.org/x/image/font"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
)

// The default Tessera surface is neutral so a swatch, lamp hue or state
// color reads the same across the page. Respect a chosen palette or skin.
// Never install this as the theme of the clock or other dashboards.
func (r *paint) tessPalette() dashPal {
	if skin() != "" || shownName() != config.DefaultTheme || walnut != themes[themeIndex(config.DefaultTheme)].colors[roleGround] {
		return r.palette(dashboard.Theme{})
	}
	return dashPal{
		bg:     color.RGBA{5, 6, 8, 255},
		card:   color.RGBA{26, 27, 29, 255},
		text:   color.RGBA{234, 235, 237, 255},
		sub:    color.RGBA{170, 177, 185, 255},
		accent: color.RGBA{40, 184, 244, 255},
		active: color.RGBA{255, 197, 42, 255},
		rad:    r.sf(16),
	}
}

func tessMidline(f font.Face) int {
	m := f.Metrics()
	return (m.Ascent.Ceil() - m.Descent.Ceil()) / 2
}

// The bar is shared with a dense page. Keep its type inside its band
// even at the largest screen text setting.
func (r *paint) tessBarFace(bold bool, size int) font.Face {
	for px := max(13, r.s(size)); px >= 8; px -= 2 {
		if f := r.textFacePx(bold, px); f != nil {
			m := f.Metrics()
			if px < 10 || m.Ascent.Ceil()+m.Descent.Ceil() <= r.tessBarHeight()-2 {
				return f
			}
		}
	}
	return r.faces().label
}
