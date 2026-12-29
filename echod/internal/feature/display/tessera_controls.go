//go:build !dot && !spot

package display

import (
	"image"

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
	z.entity, z.tess = t.Entity, t.I+1
	if l := t.Level; l != nil {
		z.adjust = &dashboard.Adjust{Entity: t.Entity, Kind: l.Kind, Value: l.Value, Min: l.Min, Max: l.Max, Step: l.Step}
	}
	return z
}

func (t *dashTile) tessCurrent() bool {
	return t.tess > 0 && tessera.Touchable(t.tess-1, t.entity, t.tessRev)
}

func (t *dashTile) tessCanHold() bool {
	return t.tess > 0 && tessera.CanHold(t.tess-1, t.entity, t.tessRev)
}
