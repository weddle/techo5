package tessera

import (
	"encoding/json"
	"strconv"
	"strings"
)

// A standard tile and a sky tile can still receive both forecasts.
// Keep the card independent of the subset chosen for the tile itself.
type WeatherCard struct {
	Daily, Hours []Day
	Readings     []WeatherReading
	RainUnit     string
}

type WeatherReading struct {
	Icon, Value string
}

func weatherCard(x json.RawMessage, a map[string]any, numbers NumberFormat, lang string) *WeatherCard {
	w := &WeatherCard{RainUnit: strings.TrimSpace(str(a, "precipitation_unit"))}
	if len(x) != 0 {
		var data struct{ Days, Hours []dayWire }
		if json.Unmarshal(x, &data) == nil {
			w.Daily, w.Hours = forecast(data.Days, false, lang), forecast(data.Hours, true, lang)
		} else {
			// A malformed range must not hide the other one.
			w.Daily, w.Hours = days(x, lang), hours(x)
		}
	}
	// Units follow the originating weather service, including °F and
	// imperial measurements. Do not substitute the sky animation inputs.
	read := func(field, icon, unit string) {
		if v, ok := num(a, field); ok && unit != "" {
			w.Readings = append(w.Readings, WeatherReading{icon, numbers.Label(strconv.FormatFloat(v, 'f', -1, 64), unit)})
		}
	}
	read("apparent_temperature", "thermometer", str(a, "temperature_unit"))
	read("humidity", "water-percent", "%")
	read("wind_speed", "weather-windy", str(a, "wind_speed_unit"))
	if wind, ok := num(a, "wind_bearing"); ok && wind >= 0 && wind <= 360 {
		read("wind_bearing", "compass-outline", "°")
	}
	read("pressure", "gauge", str(a, "pressure_unit"))
	read("visibility", "eye-outline", str(a, "visibility_unit"))
	return w
}
