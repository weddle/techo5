//go:build !dot && !spot

package display

import (
	"image"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraDomainSliders(t *testing.T) {
	for _, tc := range []struct{ entity, state, attrs, row, kind string }{
		{"input_number.volume", "45", `{"min":0,"max":100,"unit_of_measurement":"dB","step":0.25}`, "slider", "value"},
		{"humidifier.bedroom", "on", `{"humidity":45,"min_humidity":0,"max_humidity":100}`, "slider", "humidity"},
		{"fan.ceiling", "on", `{"percentage":45,"supported_features":1}`, "speed", "percentage"},
	} {
		l := tessOneControl(tc.entity, tc.state, tc.attrs, `{"controls":"`+tc.row+`"}`, "")
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		box := image.Rect(0, 0, 480, 80)
		r := newRenderer(image.NewRGBA(box))
		pal := r.tessPalette()
		for _, override := range []string{"", "purple"} {
			tile.Background = override
			keys := r.tessControl(tc.row, box, tile, pal, pal.card, dashAdjusting{}, 1)
			if len(keys) != 1 || keys[0].r != box || keys[0].ctl != "slider" || keys[0].adjust == nil || keys[0].adjust.Kind != tc.kind || keys[0].adjust.Value != 45 {
				t.Fatalf("%s: wrong adjustment %v", tc.entity, keys)
			}
			left, right := r.dst.RGBAAt(150, 12), r.dst.RGBAAt(300, 12)
			if left == right || colorContrast(left, pal.text) < 4.5 || colorContrast(right, pal.text) < 4.5 {
				t.Errorf("%s %s: illegible rail %v %v", tc.entity, override, left, right)
			}
			if override != "" && tessLevelColor(tile, tc.kind, pal, pal.card) != tessLegible(swatches[override], pal.card, pal) {
				t.Errorf("%s: ignored tint", tc.entity)
			}
		}
	}
}

func TestTesseraFanSpeedStatus(t *testing.T) {
	for _, tc := range []struct {
		state   string
		speed   int
		preview bool
		want    string
	}{
		{"on", 40, false, "40%"}, {"on", -1, false, "On"}, {"off", 0, false, "Off"}, {"off", 40, false, "Off"}, {"off", 55, true, "55%"},
	} {
		tile := tessera.Placed{State: tc.state, On: tc.state == "on"}
		if got := tessFanStatus(tile, tc.speed, tc.preview); got != tc.want {
			t.Errorf("%s %d preview %t: %q", tc.state, tc.speed, tc.preview, got)
		}
	}
}
