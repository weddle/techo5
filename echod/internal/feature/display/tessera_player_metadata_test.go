//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraPlayerMetadata(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	box := image.Rect(0, 0, 510, 150)
	r := newRenderer(image.NewRGBA(box))
	for _, center := range []bool{false, true} {
		draw := func(title, artist, album string) []byte {
			clear(r.dst.Pix)
			tile := tessera.Placed{Media: &tessera.Playback{Title: title, Artist: artist, Album: album, State: "Playing"}}
			r.tessTrackWords(box, tile, r.tessPalette(), center)
			return bytes.Clone(r.dst.Pix)
		}
		album := draw("Evening walk", "Ensemble", "Downtown")
		song := draw("Evening walk", "Ensemble", "")
		if bytes.Equal(album, song) || !bytes.Equal(song, draw("Evening walk", "Ensemble", "Ensemble")) {
			t.Errorf("missing or duplicated album (center %t)", center)
		}
		if bytes.Equal(draw("", "Ensemble", ""), draw("", "", "")) {
			t.Errorf("artist without a title was dropped (center %t)", center)
		}
	}
}
