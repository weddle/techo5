package tessera

import (
	"encoding/json"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

func TestTesseraForecastSelection(t *testing.T) {
	tile := Tile{
		Entity: "weather.demo", State: "rainy", A: json.RawMessage(`{"temperature":-1,"temperature_unit":"°C"}`),
		X: json.RawMessage(`{"days":[{"d":"Mi","h":2,"l":0},{"d":"Do","h":-2,"l":-4}],"hours":[{"t":"00:00","c":"rainy","h":0,"p":0},{"t":"01:00","h":-2,"p":101},{}]}`),
	}
	view := func(display string) Placed { return describe(tile, options{Display: display}, "de") }
	hour := view("hourly")
	if !hour.Hourly || len(hour.Days) != 2 || hour.Days[0].Name != "00:00" || !hour.Days[0].HasHigh || hour.Days[0].HasLow || !hour.Days[0].HasChance || hour.Days[1].HasChance || hour.Value != "-1°C · "+locale.Sky("rainy", "de") {
		t.Fatalf("hourly = %q %+v", hour.Value, hour.Days)
	}
	for _, d := range []string{"", "forecast"} {
		if p := view(d); p.Hourly || len(p.Days) != 2 || p.Days[0].Name != "Mi" || !p.Days[0].HasLow || p.Days[1].Low != -4 {
			t.Errorf("daily %q = %+v", d, p.Days)
		}
	}
	for _, d := range []string{"watch", "standard", "sky"} {
		if p := view(d); len(p.Days) != 0 {
			t.Errorf("unwanted forecast on %s", d)
		}
	}
	tile.X = json.RawMessage(`{"hours":[{"t":"12:00","h":2}],"days":[{"d":"Fr","h":1,"p":100}]}`)
	if p := view("hourly"); p.Hourly || len(p.Days) != 1 || p.Days[0].Name != "Fr" || !p.Days[0].HasChance {
		t.Errorf("daily fallback = %+v", p.Days)
	}
	tile.State = "unavailable"
	if p := view("hourly"); len(p.Days) > 0 {
		t.Error("showed a stale forecast")
	}
}

func TestMalformedForecastLeavesOtherRangeIntact(t *testing.T) {
	for _, c := range []struct{ extra, day, hour string }{
		{`{"days":[{"h":"bad"}],"hours":[{"t":"12:00","h":1}]}`, "", "12:00"},
		{`{"days":[{"d":"Mo","h":2}],"hours":false}`, "Mo", ""},
	} {
		p := describe(Tile{Entity: "weather.demo", State: "sunny", X: json.RawMessage(c.extra)}, options{}, "en")
		first := func(days []Day) string {
			if len(days) == 0 {
				return ""
			}
			return days[0].Name
		}
		if w := p.Weather; w == nil || first(w.Daily) != c.day || first(w.Hours) != c.hour {
			t.Errorf("%s gave %+v", c.extra, w)
		}
	}
}
