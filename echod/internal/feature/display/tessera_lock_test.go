//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraLockCardOnlyBackIsInteractive(t *testing.T) {
	for _, options := range []string{`{}`, `{"tap":"detail"}`, `{"guard":"lock_only","tap":"detail"}`} {
		t.Run(options, func(t *testing.T) {
			l := tessOneControl("lock.front", "locked", `{"supported_features":1,"code_format":"number"}`, options, "")
			d := dockRig(t, l)
			zones, _ := d.r.dash()
			var body *dashTile
			for i, z := range zones {
				if z.entity == "lock.front" {
					body = &zones[i]
					break
				}
			}
			if body == nil {
				t.Fatal("missing lock tile")
			}
			p := body.r.Min.Add(body.r.Max).Div(2)
			d.tessTap(p.X, p.Y)
			if options == `{}` {
				if v, _ := tessera.Current(); v.Panel != nil || !v.Pages[0].Tiles[0].Confirm {
					t.Fatal("first tap should ask for confirmation")
				}
				drawDockScene(t, d)
				d.tessHold(p.X, p.Y)
				d.tileHeld()
				d.tessRelease(p.X, p.Y)
			}
			drawDockScene(t, d)
			zones, _ = d.r.dash()
			if len(zones) != 1 || !zones[0].tessPanel || zones[0].ctl != "panel-close" {
				t.Fatal("lock status must have only a back key")
			}
			d.tessTapZone(body)
			d.tessTap(d.r.w/2, d.r.h/2)
			d.tessTap(d.r.w/2, d.r.h/2)
			if v, _ := tessera.Current(); v.Panel == nil || v.Panel.Tile.Confirm {
				t.Fatal("card body acted as the lock tile")
			}
			d.tessTapZone(&zones[0])
			if tessera.PanelOpen() {
				t.Fatal("back failed to dismiss status")
			}
			if options == `{}` {
				drawDockScene(t, d)
				d.tessTap(p.X, p.Y)
				if v, _ := tessera.Current(); !v.Pages[0].Tiles[0].Confirm {
					t.Fatal("previous confirmation was still armed")
				}
			}
		})
	}
}

func TestTesseraLockCardReportsStateOnly(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	now := time.Now()
	for _, size := range []image.Point{{240, 240}, {800, 480}, {1280, 800}, {768, 1280}, {1920, 240}} {
		imageFor := func(state, options, attrs string) []byte {
			v := tessera.Place(tessOneControl("lock.front", state, attrs, options, ""), 4, 2)
			v.Panel = &tessera.Panel{Tile: v.Pages[0].Tiles[0]}
			img := image.NewRGBA(image.Rectangle{Max: size})
			r := newRenderer(img)
			r.tesseraPage(v, true, 0, dashAdjusting{}, now)
			zones, _ := r.dash()
			if len(zones) != 1 || zones[0].ctl != "panel-close" || !zones[0].r.In(img.Bounds()) || zones[0].r.Dx() < 36 {
				t.Fatalf("bad back key at %v", size)
			}
			return img.Pix
		}
		locked := imageFor("locked", `{}`, `{}`)
		custom := imageFor("locked", `{"sub":"text:Unlocked","icon":"door-open"}`, `{"changed_by":"Example","code_format":"number","supported_features":1}`)
		if !bytes.Equal(locked, custom) || bytes.Equal(locked, imageFor("unlocked", `{}`, `{}`)) {
			t.Fatalf("status not based on the lock state alone at %v", size)
		}
	}
}
