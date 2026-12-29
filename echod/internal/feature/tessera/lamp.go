package tessera

import "math"

// Lamp describes the controls a light reports, independently of which mode
// is active. A lamp can offer both white and color while using just one.
type Lamp struct {
	Dim, White, Color bool
	MinK, MaxK, NowK  int
	Brightness        int  // percentage, -1 when the sender didn't report a level
	Auto              bool // the editor didn't supply a subtitle
}

func lampOf(a map[string]any) Lamp {
	l := Lamp{MinK: 2000, MaxK: 6500, Brightness: -1}
	if b, ok := num(a, "brightness"); ok && b >= 0 && b <= 255 {
		l.Brightness = int(math.Round(b * 100 / 255))
	}
	modes, _ := a["supported_color_modes"].([]any)
	for _, m := range modes {
		switch m {
		case "color_temp":
			l.White, l.Dim = true, true
		case "hs", "rgb", "rgbw", "rgbww", "xy":
			l.Color, l.Dim = true, true
		case "brightness", "white":
			l.Dim = true
		}
	}
	// Old layouts may carry a level without a list of supported modes.
	if len(modes) == 0 {
		l.Dim = l.Brightness >= 0
	}
	if lo, ok := presetInt(a, "min_color_temp_kelvin", 1000, 15000); ok {
		l.MinK = lo
	}
	if hi, ok := presetInt(a, "max_color_temp_kelvin", 1000, 15000); ok {
		l.MaxK = hi
	}
	if l.MinK >= l.MaxK {
		l.White = false
	}
	return l
}

// The manager normally strips color_mode, and sends color_temp_kelvin
// only while a white is selected. The accompanying HS can be HA's estimate
// of that same white. Do not let it select a color preset or hue thumb.
func activeWhite(a map[string]any) int {
	if mode := str(a, "color_mode"); mode != "" && mode != "color_temp" {
		return 0
	}
	k, ok := presetInt(a, "color_temp_kelvin", 1000, 15000)
	if !ok {
		return 0
	}
	return k
}
