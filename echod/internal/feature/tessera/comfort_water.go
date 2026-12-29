package tessera

import "slices"

const (
	heaterAway  = 4
	heaterPower = 8
)

// A room reading and a requested humidity are independent measurements.
// A humidifier without its own modes can still set a target humidity.
func (p *Placed) humidityData(a map[string]any) {
	bits, ok := comfortFeatures(a)
	if !ok || p.State != "on" && p.State != "off" {
		p.Level, p.Controls, p.Modes = nil, nil, nil
		p.Passive = true
		return
	}
	f := &ComfortCard{Humidity: comfortNumber(a, "current_humidity", 0, 100)}
	p.Comfort = f
	p.Unit = "%"
	p.Selected = str(a, "mode")
	if !p.On {
		f.Power = "comfort:on"
		p.Level = nil
		return
	}
	f.Power = "comfort:off"
	f.Action = str(a, "action")
	if bits&humidifierModes != 0 {
		p.Choices = exactChoices(a["available_modes"], nil, 64)
		f.add("mode", p.Selected, p.Choices)
	}
	if !validHumidity(a, p.Level) {
		p.Level = nil
	}
}

func validHumidity(a map[string]any, l *Level) bool {
	if l == nil || l.Min < 0 || l.Max > 100 || l.Max <= l.Min || l.Value < l.Min || l.Value > l.Max || l.Step < 1 || l.Step > l.Max-l.Min {
		return false
	}
	for _, k := range []string{"humidity", "min_humidity", "max_humidity", "target_humidity_step"} {
		if _, present := a[k]; present {
			if v, ok := num(a, k); !ok || v != float64(int(v)) || k == "target_humidity_step" && v <= 0 {
				return false
			}
		}
	}
	return true
}

func (p *Placed) heaterData(a map[string]any) {
	bits, ok := comfortFeatures(a)
	if !ok || p.State == "" || p.State == "unknown" {
		p.Level, p.Controls, p.Modes = nil, nil, nil
		p.Passive = true
		return
	}
	p.On = p.State != "off"
	f := &ComfortCard{Current: comfortNumber(a, "current_temperature", -273.15, 1000), Unit: str(a, "temperature_unit")}
	p.Comfort = f
	p.Unit = "°"
	if bits&heaterMode != 0 {
		p.Choices = exactChoices(a["operation_list"], nil, 8)
		list := slices.DeleteFunc(slices.Clone(p.Choices), func(c Choice) bool { return c.Value == "off" })
		f.add("mode", p.State, list)
	}
	if bits&heaterPower != 0 {
		f.Power = "comfort:on"
		if p.On {
			f.Power = "comfort:off"
		}
	} else if p.On && p.hasChoice("off") {
		f.Power = "comfort:mode-off"
	}
	if bits&heaterTemperature == 0 || !validTarget(a, p.Level) {
		p.Level = nil
	}
	if away := str(a, "away_mode"); p.On && bits&heaterAway != 0 && (away == "on" || away == "off") {
		f.add("away", away, []Choice{{"off", "off"}, {"on", "on"}})
	}
}
