//go:build !dot && !spot

package display

import (
	"encoding/json"
	"image"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraControlReading(t *testing.T) {
	const heat = `{"current_temperature":21.25,"temperature":22.5,"temperature_unit":"°C","min_temp":16,"max_temp":32,"target_temp_step":0.5,"hvac_modes":["heat","cool","off"]}`
	const humidity = `{"humidity":45,"current_humidity":38.5,"min_humidity":20,"max_humidity":80,"supported_features":1}`
	for _, tt := range []struct{ domain, state, attrs, controls, sub, wantStatus, wantReading string }{
		{"climate", "heat", heat, "setpoint_mode", "", "Heat", "21,25°C"},
		{"climate", "cool", heat, "mode", "auto", "Cool · 22,5°", "21,25°C"},
		{"climate", "off", heat, "setpoint_mode", "", "Off", "21,25°C"},
		{"climate", "heat", heat, "setpoint", "text:From the hall", "From the hall", ""},
		{"climate", "heat", heat, "setpoint", "show:mode", "Heat", ""},
		{"climate", "heat", heat, "setpoint", "none", "", ""},
		{"climate", "unavailable", heat, "setpoint", "", "Unavailable", ""},
		{"climate", "heat", `{"temperature":22}`, "setpoint", "", "Heat", ""},
		{"climate", "heat_cool", tessRangeData, "setpoint_mode", "", "Cool 24,5°", "21°"},
		{"water_heater", "eco", `{"current_temperature":118,"temperature":120,"min_temp":90,"max_temp":140,"supported_features":1}`, "setpoint", "", "Eco", "118°"},
		{"humidifier", "on", humidity, "slider", "", "On", "38,5 %"},
		{"humidifier", "off", humidity, "toggle", "auto", "Off", "38,5 %"},
		{"humidifier", "on", `{"humidity":45}`, "setpoint", "", "On", ""},
		{"fan", "on", `{"percentage":40,"supported_features":1}`, "speed", "", "On", ""},
		{"fan", "on", `{"percentage":40,"supported_features":1}`, "toggle", "", "On · 40 %", ""},
	} {
		l := tessOneControl(tt.domain+".room", tt.state, tt.attrs, `{"size":"square","controls":"`+tt.controls+`","sub":"`+tt.sub+`"}`, "")
		l.Begin.Numbers = json.RawMessage(`"comma"`)
		l.Begin.PercentSpace = json.RawMessage("true")
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		status, reading := tessControlReading(tile, tessControlRows(tile))
		if status != tt.wantStatus || reading != tt.wantReading {
			t.Errorf("%s %s %s %s: status %q, reading %q, want %q and %q", tt.domain, tt.state, tt.controls, tt.sub, status, reading, tt.wantStatus, tt.wantReading)
		}
	}
}

func TestTesseraModeColorsAndKeys(t *testing.T) {
	tile := tessera.Placed{Entity: "climate.room", Modes: []string{"heat", "cool", "off"}}
	for _, choice := range []struct{ mode, swatch, override string }{
		{"heat", "orange", ""}, {"cool", "blue", ""}, {"off", "gray", ""}, {"heat", "purple", "purple"},
	} {
		tile.Selected, tile.Background = choice.mode, choice.override
		box := image.Rect(0, 0, 618, 88)
		r := newRenderer(image.NewRGBA(box))
		pal := r.tessPalette()
		keys := r.tessControl("mode", box, tile, pal, pal.card, dashAdjusting{}, 1)
		if len(keys) != len(tile.Modes) {
			t.Fatalf("%q: lost a mode", choice.mode)
		}
		for i, k := range keys {
			if k.ctl != "mode:"+tile.Modes[i] || !k.r.In(box) {
				t.Errorf("%q: unexpected %q at %v", choice.mode, k.ctl, k.r)
			}
			if tile.Modes[i] == choice.mode {
				got := r.dst.RGBAAt(k.r.Min.X+k.r.Dx()/2, k.r.Min.Y+3)
				want := tessLegible(swatches[choice.swatch], pal.card, pal)
				if got != want {
					t.Errorf("%q: selected key %v, want %v", choice.mode, got, want)
				}
			}
		}
	}
}

func TestTesseraChoiceContrast(t *testing.T) {
	defer applyTheme(current())
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	for _, theme := range themes {
		applyTheme(theme)
		pal := r.tessPalette()
		for name, c := range swatches {
			bg := tessLegible(c, pal.card, pal)
			if contrast := colorContrast(tessChoiceInk(bg, pal), bg); contrast < 4.5 {
				t.Errorf("%s %s: %.2f:1 on selected option", theme.name, name, contrast)
			}
		}
	}
}
