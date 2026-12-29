//go:build !dot && !spot

package tessera

import (
	"slices"
	"testing"
)

func TestTesseraOffersLightPresets(t *testing.T) {
	if !slices.Contains(capabilities(grid{1280, 800, 4, 3}).Features, "light_presets") {
		t.Fatal("missing feature")
	}
}
