package tessera

import (
	"encoding/json"
	"testing"
)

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
