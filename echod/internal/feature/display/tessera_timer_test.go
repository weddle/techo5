//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraTimerTile(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	now := time.Unix(2000000000-227, 0)
	for _, size := range []image.Point{{104, 81}, {303, 233}, {618, 478}, {1248, 723}} {
		img := image.NewRGBA(image.Rect(0, 0, size.X+16, size.Y+16))
		b := img.Bounds().Inset(8)
		r := newRenderer(img)
		cell := r.tessPaint(r.tessScale(b))
		draw := func(p tessera.Placed, at time.Time, keys ...string) []byte {
			t.Helper()
			clear(img.Pix)
			var got []string
			for _, z := range cell.tessTile(b, p, r.tessPalette(), dashAdjusting{}, at) {
				got = append(got, z.ctl)
				if !z.r.In(b) {
					t.Fatalf("%v: %s outside timer", size, z.ctl)
				}
			}
			if !slices.Equal(got, keys) {
				t.Fatalf("%v: got %v, want %v", size, got, keys)
			}
			return bytes.Clone(img.Pix)
		}
		tile := func(state, o string) tessera.Placed {
			l := tessOneControl("timer.tea", state, `{}`, o, `{"dur":"0:07:00","end":2000000000,"rem":"0:02:09"}`)
			return tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		}
		p := tile("active", `{"display":"watch","icon":"F0210","controls":"buttons"}`)
		before := draw(p, now)
		if bytes.Equal(before, draw(p, now.Add(time.Minute))) {
			t.Fatalf("%v: running timer frozen", size)
		}
		p.Icon = ""
		if bytes.Equal(before, draw(p, now)) {
			t.Errorf("%v: selected icon lost", size)
		}
		if _, value := tessCountdown(p.Face, now.Add(228*time.Second)); value != "0:00" {
			t.Errorf("past deadline shows %q", value)
		}
		p = tile("paused", `{}`)
		pause := draw(p, now)
		if !bytes.Equal(pause, draw(p, now.Add(time.Hour))) {
			t.Errorf("%v: paused timer moved", size)
		}
		p.Value = "Angehalten"
		if bytes.Equal(pause, draw(p, now)) {
			t.Errorf("%v: localized pause label missing", size)
		}
		if size.X >= 303 {
			const keys = `{"controls":"buttons"}`
			draw(tile("idle", keys), now, "start")
			draw(tile("active", keys), now, "pause", "cancel")
			draw(tile("paused", keys), now, "start", "cancel")
			draw(tile("unavailable", keys), now)
		}
	}
}
