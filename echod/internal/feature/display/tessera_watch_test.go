//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraWeatherSignals(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 640, 480)))
	normal := r.tessPalette()
	for _, p := range []dashPal{normal, tessFramePalette(normal, true)} {
		got := map[color.RGBA]string{}
		for _, state := range []string{"sunny", "clear-night", "cloudy", "rainy"} {
			tile := tessera.Placed{Entity: "weather.home", State: state, Icon: "home"}
			ink := tessSignal(tile, p, p.card)
			if same, ok := got[ink]; ok || colorContrast(ink, p.card) < 3 {
				t.Errorf("weather %s on %v has weak or duplicate signal %v (%s)", state, p.card, ink, same)
			}
			got[ink] = state
			tile.Background = "green"
			if want := tessLegible(swatches["green"], p.card, p); tessSignal(tile, p, p.card) != want {
				t.Errorf("%s ignored explicit color", state)
			}
		}
	}
}

func TestTesseraWatchSignals(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 640, 480)))
	old := current()
	defer applyTheme(old)
	applyTheme(current())
	p := r.tessPalette()
	for _, tc := range []struct {
		entity, state string
		want          color.RGBA
	}{
		{"switch.office", "on", p.active},
		{"switch.office", "off", lerp(p.sub, p.card, .13)},
		{"alarm_control_panel.house", "triggered", rgb(0xff6556)},
		{"alarm_control_panel.house", "armed_home", swatches["green"]},
		{"alarm_control_panel.house", "disarmed", lerp(p.sub, p.card, .13)},
		{"sun.sun", "above_horizon", swatches["yellow"]},
	} {
		l := tessOneControl(tc.entity, tc.state, "{}", `{"display":"watch"}`, "")
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		if tile.Face == nil || tile.Face.Kind != "watch" {
			t.Fatal("expected Watch")
		}
		for _, size := range []image.Point{{104, 81}, {138, 340}, {300, 232}, {592, 84}} {
			b := image.Rectangle{Max: size}.Add(image.Pt(8, 8))
			cell := r.tessPaint(r.tessScale(b))
			draw := func(tile tessera.Placed, ink color.RGBA) bool {
				clear(r.dst.Pix)
				if keys, ok := cell.tessFace(b, tile, p, p.card, time.Time{}); !ok || len(keys) > 0 {
					t.Fatalf("%v %s unexpected controls", size, tc.entity)
				}
				for y := b.Min.Y; y < b.Max.Y; y++ {
					for x := b.Min.X; x < b.Max.X; x++ {
						if r.dst.RGBAAt(x, y) == ink {
							return true
						}
					}
				}
				return false
			}
			want := tessLegible(tc.want, lerp(p.card, tc.want, .22), p)
			if !draw(tile, want) {
				t.Errorf("%v %s %s lacks state color %v", size, tc.entity, tc.state, tc.want)
			}
			custom := tile
			custom.Background = "pink"
			if !draw(custom, swatches["pink"]) {
				t.Errorf("%v %s missing explicit color", size, tc.entity)
			}
			custom.Icon = ""
			if draw(custom, swatches["pink"]) {
				t.Errorf("%v %s retained a hidden badge", size, tc.entity)
			}
		}
	}
}

func TestTesseraChosenBadgeColor(t *testing.T) {
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 320, 240)))
	normal := r.tessPalette()
	for _, p := range []dashPal{normal, tessFramePalette(normal, true)} {
		card := lerp(p.card, swatches["pink"], .24)
		want := tessLegible(swatches["pink"], card, p)
		for _, d := range []string{"sensor", "input_text", "text", "fan", "humidifier", "climate", "water_heater", "select", "input_select", "number", "input_number"} {
			tile := tessera.Placed{Entity: d + ".test", State: "on", On: true, Background: "pink"}
			if got := tessSignal(tile, p, card); got != want {
				t.Errorf("%s changed explicit color to %v, want %v", d, got, want)
			}
			tile.Gone = true
			if tessSignal(tile, p, card) == want {
				t.Errorf("%s unavailable retained the active swatch", d)
			}
		}
	}
}
