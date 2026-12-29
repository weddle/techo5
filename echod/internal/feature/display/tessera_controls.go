//go:build !dot && !spot

package display

import (
	"image"
	"image/color"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Every painted tile owns its rectangle. A passive tile must not be mistaken
// for the blank part of a dashboard that starts a voice turn.
func tessZone(box image.Rectangle, t tessera.Placed, rev string) dashTile {
	z := dashTile{r: box, tessRev: rev}
	if t.Passive || !t.Taps && t.Level == nil && t.Plugin == "" {
		return z
	}
	z.entity, z.tess, z.tessGrant, z.tessService = t.Entity, t.I+1, t.PressGrant, t.TapService
	if t.Detail && t.PressGrant == 0 {
		d := tesseraDomain(t.Entity)
		// A player's volume strip and transport keys can surround the
		// entire title and artwork. These still open the player.
		z.tessDetails = d == "todo" || d == "vacuum" || d == "media_player"
	}
	if l := t.Level; l != nil && !t.NoInline {
		z.adjust = &dashboard.Adjust{Entity: t.Entity, Kind: l.Kind, Value: l.Value, Min: l.Min, Max: l.Max, Step: l.Step}
	}
	return z
}

func (t *dashTile) tessCurrent() bool {
	return t.tess > 0 && t.tessPanel == tessera.PanelOpen() && tessera.Touchable(t.tess-1, t.entity, t.tessRev)
}

func (t *dashTile) tessCanHold() bool {
	return t.tess > 0 && tessera.CanHold(t.tess-1, t.entity, t.tessRev)
}

// A small drift can still be a tap, but never on the new occupant of an old
// hit box. Keep the command the user saw and verify its current identity.
func (t *dashTile) sameTessZone(other *dashTile) bool {
	return t != nil && other != nil && t.tessRev == other.tessRev && t.entity == other.entity &&
		tessera.SameBar(t.tessBar, other.tessBar) && t.tessRange.Same(other.tessRange) &&
		t.tessVertical == other.tessVertical && t.tessReverse == other.tessReverse && t.tessTrack == other.tessTrack &&
		t.tessService == other.tessService && t.tess == other.tess && t.tessGrant == other.tessGrant &&
		t.ctl == other.ctl && t.page == other.page && t.tessPanel == other.tessPanel && t.tessDetails == other.tessDetails &&
		t.sameTessLevel(other)
}

// A level can change while the finger moves. The scale it controls cannot.
func (t *dashTile) sameTessLevel(other *dashTile) bool {
	a, b := t.adjust, other.adjust
	if a == nil || b == nil {
		return a == b
	}
	return a.Entity == b.Entity && a.Kind == b.Kind && a.Min == b.Min && a.Max == b.Max && a.Step == b.Step && t.r == other.r
}

// tessSlide maps the original hit zone, never a control redrawn under a
// moving finger. A relative slider starts after the tap tolerance, while a
// track drawn with a handle follows that handle's full travel.
func (t *dashTile) tessSlide(at image.Point, x, y int) float64 {
	a := t.adjust
	track := t.tessTrack
	if !track.Empty() {
		delta, length := x-track.Min.X, track.Dx()-1
		if t.tessVertical {
			delta, length = track.Max.Y-1-y, track.Dy()-1
		}
		v := clamp01(float64(delta) / float64(max(1, length)))
		if t.tessReverse {
			v = 1 - v
		}
		return a.Snap(a.Min + v*(a.Max-a.Min))
	}
	delta, length := x-at.X, t.r.Dx()
	if t.tessVertical {
		delta, length = at.Y-y, t.r.Dy()
	}
	if t.tessReverse {
		delta = -delta
	}
	return a.Snap(a.Value + float64(delta)/float64(max(1, length))*(a.Max-a.Min))
}

// Match the badge on fan and number helpers. Humidity has a blue target
// in its detail dial. Keep a sender's explicit tint on either surface.
func tessLevelColor(t tessera.Placed, kind string, pal dashPal, card color.RGBA) color.RGBA {
	if c, ok := swatches[t.Background]; ok {
		return tessLegible(c, card, pal)
	}
	if kind == "humidity" {
		return tessLegible(swatches["blue"], card, pal)
	}
	return tessSignal(t, pal, card)
}

// The track and the fill share one foreground. Keeping both readable
// avoids a half-lit label when the fill boundary crosses the numerals.
func (r *paint) tessLevelBar(b image.Rectangle, t tessera.Placed, kind, icon, label string, frac float64, pal dashPal, card color.RGBA) {
	accent := tessLevelColor(t, kind, pal, card)
	rail, fill := lerp(card, accent, .16), lerp(card, accent, .70)
	for i := 0; i < 8 && colorContrast(fill, pal.text) < 4.5; i++ {
		fill = lerp(fill, card, .12)
	}
	radius := float64(min(b.Dy(), b.Dx())) / 3
	edge := b.Min.X + int(float64(b.Dx())*frac)
	r.roundFill(b, radius, rail, rail)
	r.roundFillClip(b, radius, edge, fill)
	pad := max(2, min(b.Dy()/6, b.Dx()/14))
	text := b
	text.Min.X += pad
	text.Max.X -= pad
	side := min(b.Dy(), b.Dx()/4)
	if icon != "" && b.Dx() >= 82 && text.Dx()-side >= r.width(r.textFacePx(true, 14), label) {
		area := image.Rect(text.Min.X, b.Min.Y, text.Min.X+side, b.Max.Y)
		r.tessKeyIcon(icon, area, side*3/5, pal.text)
		text.Min.X += side
	}
	r.tessOptionText(text, label, min(72, b.Dy()*3/5), true, pal.text)
}
