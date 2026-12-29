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
	z.entity, z.tess, z.tessGrant = t.Entity, t.I+1, t.PressGrant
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
		t.tess == other.tess && t.tessGrant == other.tessGrant && t.ctl == other.ctl && t.page == other.page && t.tessPanel == other.tessPanel &&
		(t.adjust == nil && other.adjust == nil || t.adjust != nil && other.adjust != nil && t.adjust.Kind == other.adjust.Kind)
}
