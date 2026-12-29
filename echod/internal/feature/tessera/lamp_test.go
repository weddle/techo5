package tessera

import (
	"encoding/json"
	"testing"
)

func TestTesseraLampModes(t *testing.T) {
	const white = `"brightness":153,"hs_color":[28,66],"color_temp_kelvin":2700,"min_color_temp_kelvin":2200,"max_color_temp_kelvin":6200`
	const presets = `{"presets":[{"b":60,"k":2700},{"b":60,"h":28,"s":66},{"b":60}]}`
	for _, tc := range []struct {
		modes             string
		dim, white, color bool
	}{
		{`["color_temp","rgb"]`, true, true, true},
		{`["color_temp"]`, true, true, false},
		{`["rgbww"]`, true, false, true},
		{`["brightness"]`, true, false, false},
		{`["onoff"]`, false, false, false},
	} {
		a := json.RawMessage(`{"supported_color_modes":` + tc.modes + "," + white + "}")
		tile := Tile{Entity: "light.desk", State: "on", A: a, O: json.RawMessage(presets)}
		p := describe(tile, options{}, "")
		l := p.Lamp
		if l == nil || l.Dim != tc.dim || l.White != tc.white || l.Color != tc.color || l.MinK != 2200 || l.MaxK != 6200 || l.NowK != 2700 || l.Brightness != 60 || p.HS != nil || (p.Level != nil) != tc.dim {
			t.Fatalf("%s: incorrect controls or white mode: %+v", tc.modes, l)
		}
		if len(p.Presets) != 3 || p.Presets[0].Enabled != tc.white || p.Presets[1].Enabled != tc.color || p.Presets[1].Selected || p.Presets[2].Enabled != tc.dim {
			t.Fatalf("%s: wrong enabled or selected preset %+v", tc.modes, p.Presets)
		}
		tile.State = "off"
		off := describe(tile, options{Sub: "none"}, "")
		if off.Lamp.NowK != 0 || off.HS != nil || off.Kelvin != 0 || off.Lamp.Auto || off.Lamp.Color != tc.color {
			t.Fatalf("%s: off lamp leaked a reading or lost capability", tc.modes)
		}
	}
}

func TestTesseraLampKeepsColorSeparateFromBrightness(t *testing.T) {
	a := json.RawMessage(`{"brightness":153,"supported_color_modes":["color_temp","hs"],"color_temp_kelvin":2700,"color_mode":"color_temp"}`)
	tile := Tile{Entity: "light.desk", State: "on", A: withPreset(a, Preset{Color: true, Hue: 210, Saturation: 65})}
	p := describe(tile, options{}, "")
	if p.Lamp.NowK != 0 || p.Lamp.Brightness != 60 || p.HS == nil || *p.HS != [2]float64{210, 65} {
		t.Fatal("changing just the color must preserve the brightness and clear white")
	}
}

func TestTesseraLampExplicitIconAndLevel(t *testing.T) {
	tile := Tile{Entity: "light.desk", State: "on", A: json.RawMessage(`{"brightness":300,"supported_color_modes":["brightness"]}`)}
	opts := options{Icon: json.RawMessage(`"none"`)}
	if p := describe(tile, opts, ""); p.Icon != "" || p.Value != "On" || p.Lamp.Brightness != -1 {
		t.Errorf("hidden icon or invalid level became visible: %q %q", p.Icon, p.Value)
	}
	tile.Icon = json.RawMessage(`""`)
	if got := describe(tile, opts, "").Icon; got != "lightbulb" {
		t.Errorf("automatic fallback is %q", got)
	}
	tile.Icon = json.RawMessage(`"desk-lamp"`)
	if got := describe(tile, opts, "").Icon; got != "desk-lamp" {
		t.Errorf("custom glyph became %q", got)
	}
}
