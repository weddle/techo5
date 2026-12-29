//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraActionSpace(t *testing.T) {
	area := image.Rect(0, 0, 220, 80)
	left, right := dashTile{r: image.Rect(0, 0, 30, 50)}, dashTile{r: image.Rect(180, 2, 216, 71)}
	keys := []dashTile{left, right}
	slot := actionSpace(area, 120, 20, keys)
	if slot.Empty() || !slot.In(area) || slot.Overlaps(left.r) || slot.Overlaps(right.r) {
		t.Fatal("notice covered a control")
	}
	if !actionSpace(area, 205, 40, keys).Empty() {
		t.Fatal("notice forced over a key")
	}
}

func TestTesseraActionFeedbackKeepsControls(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	defer tessera.Preview(nil, 0, 0)
	now := time.Date(2026, 9, 16, 14, 7, 0, 0, time.UTC)
	layout := tessOneControl("climate.room", "heat_cool", `{"min_temp":10,"max_temp":30,"supported_features":2,"target_temp_low":18,"target_temp_high":24,"current_temperature":21}`, `{"controls":"setpoint"}`, "")
	tessera.Preview(layout, 4, 3)
	v, _ := tessera.Current()
	if !tessera.OpenPanel(0, "climate.room", layout.Rev) {
		t.Fatal("no range panel")
	}
	full, _ := tessera.Current()
	for _, bounds := range []image.Rectangle{image.Rect(0, 0, 480, 480), image.Rect(0, 0, 800, 480), image.Rect(0, 0, 1280, 800), image.Rect(0, 0, 768, 1280)} {
		r := newRenderer(image.NewRGBA(bounds))
		for _, scene := range []tessera.View{v, full} {
			draw := func(f tessera.ActionFeedback) []dashTile {
				if scene.Panel != nil {
					scene.Panel.Tile.Feedback = f
				} else {
					scene.Pages[0].Tiles[0].Feedback = f
				}
				r.tesseraPage(scene, true, 0, dashAdjusting{}, now)
				z, _ := r.dash()
				return z
			}
			keys := draw(tessera.ActionNone)
			normal := bytes.Clone(r.dst.Pix)
			for _, f := range []tessera.ActionFeedback{tessera.ActionPending, tessera.ActionWaiting, tessera.ActionRejected, tessera.ActionOffline, tessera.ActionUnanswered} {
				if changed := draw(f); len(keys) == 0 || !reflect.DeepEqual(keys, changed) {
					t.Fatalf("%v action %d changed touch areas", bounds, f)
				}
				if bytes.Equal(normal, r.dst.Pix) {
					t.Fatalf("%v action %d invisible", bounds, f)
				}
			}
			draw(tessera.ActionNone)
			if !bytes.Equal(normal, r.dst.Pix) {
				t.Fatalf("%v expired notice persisted", bounds)
			}
		}
	}
}
