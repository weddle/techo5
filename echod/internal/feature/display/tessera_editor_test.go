//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraTextKeyboardGeometry(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("text.note", "Note", `{"mode":"text","max":255}`, `{}`, "")
	v := tessera.Place(l, 4, 2)
	v.Panel = &tessera.Panel{Tile: v.Pages[0].Tiles[0], CanEdit: true}
	for _, size := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {768, 1280}, {800, 1280}} {
		bounds := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(bounds))
		for _, mode := range []string{"closed", "normal", "shift", "digits", "signs"} {
			v.Panel.Editor = nil
			want := []string{"panel-close", "edit:start"}
			if mode != "closed" {
				text := strings.Repeat("台", 240) + "\nHere"
				symbols := mode == "digits" || mode == "signs"
				v.Panel.Editor = &tessera.Editor{Value: text, Cursor: len(text), Shifted: mode == "shift", Symbols: symbols, Signs: mode == "signs", Valid: true}
				want = []string{"edit:cancel", "edit:del", "edit:save", "edit:left", "edit:right", "edit:sym", "edit:key: "}
				if symbols {
					want = append(want, "edit:signs")
				} else {
					want = append(want, "edit:shift")
				}
				for _, ch := range map[string]string{"normal": "a", "shift": "A", "digits": `5:;'"!?`, "signs": "=\\|[]{}<>€£¥·°…"}[mode] {
					want = append(want, "edit:key:"+string(ch))
				}
			}
			r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
			zones, _ := r.dash()
			seen := map[string]bool{}
			for i, z := range zones {
				if !z.tessPanel || z.tessRev != v.Rev || z.entity != "text.note" || !z.r.In(bounds) || min(z.r.Dx(), z.r.Dy()) < 24 {
					t.Errorf("%v %s: invalid key %s %v", size, mode, z.ctl, z.r)
				}
				for _, other := range zones[:i] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%v %s: overlapping keys", size, mode)
					}
				}
				// Check the rendered cap height and backspace, including
				// portrait layouts where width alone gives tiny legends.
				if mode == "shift" && (z.ctl == "edit:key:W" || z.ctl == "edit:del") {
					var ink image.Rectangle
					text := r.tessPalette().text
					for y := z.r.Min.Y; y < z.r.Max.Y; y++ {
						for x := z.r.Min.X; x < z.r.Max.X; x++ {
							if r.dst.RGBAAt(x, y) == text {
								ink = ink.Union(image.Rect(x, y, x+1, y+1))
							}
						}
					}
					if ink.Dy() < min(z.r.Dx(), z.r.Dy())*3/10 {
						t.Errorf("%v %s legend %v is small for %v", size, z.ctl, ink, z.r)
					}
				}
				seen[z.ctl] = true
			}
			for _, key := range want {
				if !seen[key] {
					t.Errorf("%v %s missing %s", size, mode, key)
				}
			}
			if mode != "closed" && seen["panel-close"] {
				t.Error("editor did not own its taps")
			}
		}
	}
}
