package tessera

import (
	"encoding/json"
	"testing"
)

func TestWeatherWeekLocalLabels(t *testing.T) {
	tile := Tile{Entity: "weather.test", State: "rainy", X: json.RawMessage(`{"days":[{"d":"Su","w":0,"h":7},{"w":1,"h":4},{"d":"Tu","w":7,"h":0}],"hours":[{"o":-1,"h":1},{"o":0,"h":2},{"o":24,"h":3},{"o":61,"h":4},{"t":"15:30","o":1.5,"h":5},{"o":false,"h":7}]}`)}
	p := describe(tile, options{Display: "hourly"}, "de")
	if !p.Hourly || len(p.Days) != 5 || len(p.Weather.Daily) != 3 {
		t.Fatalf("unexpected forecast %+v", p.Weather)
	}
	for j, want := range []string{"23:00", "00:00", "00:00", "13:00", "15:30"} {
		if d := p.Days[j]; d.Name != want {
			t.Errorf("hour %d = %q, want %q", j, d.Name, want)
		}
	}
	for j, want := range []string{"So", "Mo", "Tu"} {
		if d := p.Weather.Daily[j]; d.Name != want {
			t.Errorf("day %d = %q, want %q", j, d.Name, want)
		}
	}
}

func TestWeatherWeekAmountsAndUnits(t *testing.T) {
	tile := Tile{Entity: "weather.test", State: "cloudy", A: json.RawMessage(`{"pressure":1001,"pressure_unit":"hPa","wind_bearing":0,"visibility":7,"visibility_unit":"mi","wind_gust_speed":13,"precipitation_unit":"in"}`), X: json.RawMessage(`{"days":[{"w":2,"h":0,"p":0,"r":0},{"w":3,"r":0.3},{"w":4,"h":5,"r":-1}],"hours":[{"o":24,"r":1.2},{"o":48,"r":0},{"o":50,"h":0,"r":"bad"}]}`)}
	w := describe(tile, options{Display: "forecast"}, "en").Weather
	if len(w.Readings) != 3 || w.Readings[0].Value != "0°" || w.Readings[1].Value != "1001hPa" || w.Readings[2].Value != "7mi" || w.RainUnit != "in" {
		t.Fatalf("unexpected readings %+v", w)
	}
	if len(w.Daily) != 3 || !w.Daily[0].HasRain || w.Daily[0].Rain != 0 || !w.Daily[0].HasChance || w.Daily[1].Rain != 0.3 || w.Daily[1].HasHigh || w.Daily[2].HasRain {
		t.Fatalf("daily %+v", w.Daily)
	}
	if len(w.Hours) != 3 || w.Hours[0].HourOffset != 24 || !w.Hours[1].HasOffset || w.Hours[1].HourOffset != 48 || w.Hours[0].Rain != 1.2 || w.Hours[0].HasChance || !w.Hours[1].HasRain || w.Hours[2].HasRain {
		t.Fatalf("hours %+v", w.Hours)
	}
	tile.A = nil
	tile.X = json.RawMessage(`{"days":[{"d":"Fr","r":1}],"hours":[{"t":"23:30","p":15,"r":0.1}]}`)
	w = describe(tile, options{}, "en").Weather
	if w.RainUnit != "" || w.Hours[0].HasOffset || w.Hours[0].Chance != 15 || w.Hours[0].Rain != .1 || w.Daily[0].Name != "Fr" || len(w.Readings) != 0 {
		t.Fatalf("legacy %+v", w)
	}
}
