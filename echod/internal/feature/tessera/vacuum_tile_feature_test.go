//go:build !dot && !spot

package tessera

import (
	"slices"
	"testing"
)

func TestTesseraOffersRobotTiles(t *testing.T) {
	caps := capabilities(grid{1280, 800, 4, 3}).Features
	if !slices.Contains(caps, "vacuum_tile") || slices.Contains(caps, "vacuum_live") || slices.Contains(caps, "vacuum_floor") {
		t.Fatal("incorrect vacuum features")
	}
}
