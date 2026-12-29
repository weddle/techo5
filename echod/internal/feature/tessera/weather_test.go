package tessera

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTesseraSkyAir(t *testing.T) {
	item := placedTile(0, 0, "", "weather.demo", "sunny", `{"temperature":86,"temperature_unit":"°F"}`)
	item.O = json.RawMessage(`{"display":"sky"}`)
	read := func(x string) Placed {
		item.X = json.RawMessage(x)
		l := &Layout{Begin: Begin{Pages: 1, Tiles: 1}, Pages: []Page{{}}, Tiles: []Tile{item}}
		return Place(l, 4, 3).Pages[0].Tiles[0]
	}
	p := read(`{"air":{"r":0.2,"c":0,"u":6,"t":30,"w":3}}`)
	if p.Face == nil || p.Face.Kind != "sky" || p.Face.Air == nil {
		t.Fatal("missing sky measurements")
	}
	a := p.Face.Air
	if a.Celsius == nil || *a.Celsius != 30 || a.UV == nil || *a.UV != 6 ||
		a.Rain == nil || *a.Rain != .2 || a.Cloud == nil || *a.Cloud != 0 ||
		a.Wind == nil || *a.Wind != 3 || !strings.HasPrefix(p.Value, "86°F") {
		t.Fatalf("sky and display units mixed: %+v %q", a, p.Value)
	}
	for _, x := range []string{`{}`, `{"air":{"c":"missing"}}`, `{"air":{"t":1e600}}`} {
		q := read(x)
		if q.Face == nil || q.Face.Air != nil || q.Value != p.Value {
			t.Fatalf("bad fallback for %s", x)
		}
	}
}

func TestWeatherFocusUsesTileData(t *testing.T) {
	item := Tile{Entity: "weather.demo", State: "rainy", A: json.RawMessage(`{"temperature":50,"temperature_unit":"°F","humidity":0,"wind_speed":6,"wind_speed_unit":"mph","apparent_temperature":48,"visibility":5}`), X: json.RawMessage(`{"days":[{"d":"Mo","h":59,"l":45,"p":20}],"hours":[{"t":"11:00","h":47},{"t":"12:00","h":51}]}`)}
	for _, display := range []string{"standard", "sky", "watch", "forecast", "hourly"} {
		p := describe(item, options{Display: display}, "en")
		w := p.Weather
		if w == nil || len(w.Daily) != 1 || len(w.Hours) != 2 || !p.Detail || !p.Taps {
			t.Fatalf("%s: no focused data", display)
		}
		if len(w.Readings) != 3 || w.Readings[0].Value != "48°F" || w.Readings[1].Value != "0%" || w.Readings[2].Value != "6mph" {
			t.Errorf("%s: unit mismatch or unlabelled metric %+v", display, w.Readings)
		}
		if (len(p.Days) > 0) != (display == "forecast" || display == "hourly") || p.Hourly != (display == "hourly") {
			t.Errorf("tile display changed: %s", display)
		}
	}
	for _, action := range []string{"none", "action", "plugin", "toggle"} {
		if p := describe(item, options{Tap: action}, "en"); p.Taps || len(panelRows(p)) != 0 {
			t.Errorf("%s opened a weather card", action)
		}
	}
	item.X = nil
	p := describe(item, options{Tap: "detail"}, "en")
	if !p.Detail || p.Weather == nil || len(p.Weather.Hours)+len(p.Weather.Daily) != 0 {
		t.Error("absent forecasts were retained")
	}
	item.State = "unavailable"
	if p = describe(item, options{}, "en"); p.Taps || p.Weather != nil {
		t.Error("an unavailable weather tile remained active")
	}
}
