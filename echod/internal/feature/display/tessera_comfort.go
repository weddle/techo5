//go:build !dot && !spot

package display

import (
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func comfortNumber(v float64) string {
	return strconv.FormatFloat(math.Round(v*1e6)/1e6, 'f', -1, 64)
}

// Keep device-specific names exactly as supplied. Format only standard
// mode names and leave the raw service values on the associated keys.
func comfortModeWord(value string) string {
	switch value {
	case "electric", "gas", "heat_pump", "high_demand", "boost":
		return fanWord(value)
	}
	if _, known := fanWords[""][value]; known {
		return fanWord(value)
	}
	return climateWord(value)
}

func comfortStatus(t tessera.Placed) string {
	f := t.Comfort
	status := comfortModeWord(t.State)
	if f.Action != "" && t.State != "off" {
		status = f.Action
		if f.Action[0] >= 'a' && f.Action[0] <= 'z' {
			status = fanWord(f.Action)
		}
	}
	list := []string{status}
	if f.Current != nil {
		unit := "°"
		if f.Unit == "°F" || f.Unit == "°C" {
			unit = f.Unit
		}
		list = append(list, climateWord("now")+" "+t.Numbers.Label(comfortNumber(*f.Current), unit))
	}
	if f.Humidity != nil {
		prefix := ""
		if tesseraDomain(t.Entity) == "humidifier" {
			prefix = climateWord("now") + " "
		}
		list = append(list, prefix+t.Numbers.Label(comfortNumber(*f.Humidity), "%"))
	}
	return strings.Join(list, " · ")
}

// Each additional row retains the role of the original choices, so two
// controls called "Auto" cannot be confused when a mode list wraps.
func comfortLines(rows []tessera.ComfortRow, width int) []tessera.ComfortRow {
	var lines []tessera.ComfortRow
	for _, row := range rows {
		w := width
		if row.Kind != "mode" {
			w -= min(72, width/5)
		}
		n := max(1, min(6, w/90))
		rest := row.Choices
		for len(rest) > 0 {
			at := min(n, len(rest))
			row.Choices, rest = rest[:at], rest[at:]
			lines = append(lines, row)
		}
	}
	return lines
}

func (r *paint) tessComfortCard(p *tessera.Panel, rev string, adj dashAdjusting, pal dashPal) {
	c := tessInfo{paint: r, p: p, rev: rev, pal: pal, gap: max(5, min(18, min(r.w, r.h)/58))}
	t := p.Tile
	f := t.Comfort
	var keys []infoKey
	if f.Power != "" {
		keys = append(keys, infoKey{id: f.Power, icon: "power", active: t.State != "off"})
	}
	b := c.statusHeader(t.Name, comfortStatus(t), keys...)
	width := min(b.Dx(), max(560, min(1050, min(r.w, r.h))))
	b.Min.X = (r.w - width) / 2
	b.Max.X = b.Min.X + width
	lines := comfortLines(f.Rows, width)
	rowH := max(32, min(84, min(r.w, r.h)/10))
	height := 0
	if t.Level != nil || f.Low != nil {
		height = min(228, max(72, min(b.Dy()/3, rowH*5/2)))
	}
	lo, hi := 0, len(lines)
	if len(lines) > 0 {
		// Reserve the pager before sizing the rows, including at 240px.
		per := max(1, min(len(f.Rows), (b.Dy()-height)/(rowH+c.gap)))
		if len(lines) > per {
			per = max(1, min(per, (b.Dy()-height-max(28, min(64, r.h/14))-c.gap)/(rowH+c.gap)))
		}
		b, lo, hi = c.pager(b, len(lines), per)
	}
	lineH := (hi - lo) * (rowH + c.gap)
	if height > 0 {
		height = min(height, b.Dy()-lineH)
	}
	y := b.Min.Y + (b.Dy()-height-lineH+c.gap)/2
	if height > 0 {
		c.comfortTarget(image.Rect(b.Min.X, y, b.Max.X, y+height-min(c.gap, height/10)), rowH, adj)
		y += height
	} else if hi == lo {
		c.tessLine(b, comfortStatus(t), min(52, b.Dy()/4), true, pal.text)
	}
	for _, line := range lines[lo:hi] {
		c.comfortRow(image.Rect(b.Min.X, y, b.Max.X, y+rowH), line)
		y += rowH + c.gap
	}
	r.setDash(c.zones, r.h)
}

func comfortTargetWord() string {
	if s := map[string]string{"de": "Sollwert", "es": "Objetivo", "fr": "Consigne", "it": "Obiettivo", "pt": "Meta", "ru": "Цель"}[screenLang()]; s != "" {
		return s
	}
	return "Target"
}

func (c *tessInfo) comfortTarget(b image.Rectangle, keyH int, adj dashAdjusting) {
	t := c.p.Tile
	f := t.Comfort
	w := b.Dx() / 3
	down, up := "down", "up"
	if f.Low != nil {
		w = b.Dx() * 3 / 5
		side := "low"
		if c.p.Mode == "high" {
			side = "high"
		}
		down, up = "range:"+side+":down", "range:"+side+":up"
	}
	x := (b.Min.X + b.Max.X - w) / 2
	y := (b.Min.Y + b.Max.Y - keyH) / 2
	c.button(image.Rect(b.Min.X, y, x-c.gap, y+keyH), infoKey{id: down, icon: "minus"})
	c.button(image.Rect(x+w+c.gap, y, b.Max.X, y+keyH), infoKey{id: up, icon: "plus"})
	center := image.Rect(x, b.Min.Y, x+w, b.Max.Y)
	if t.Level != nil && t.Level.Kind == "humidity" {
		c.humidityDial(center, adj)
		return
	}
	if f.Low == nil {
		c.comfortReading(center, t.Numbers.Label(comfortNumber(t.Level.Value), "°"), comfortTargetWord(), 112)
		return
	}
	for i, l := range []*tessera.Level{f.Low, f.High} {
		at := image.Rect(x+i*(w+c.gap)/2, b.Min.Y, x+(i+1)*(w+c.gap)/2-c.gap, b.Max.Y)
		active := (i == 1) == (c.p.Mode == "high")
		shade := "orange"
		if i == 1 {
			shade = "blue"
		}
		card := c.pal.card
		if active {
			card = lerp(card, swatches[shade], .28)
		}
		c.card(at, min(c.pal.rad, float64(at.Dx()/5)), card)
		c.hit(at, "panel-"+l.Kind)
		c.comfortReading(at.Inset(min(5, c.gap/2)), t.Numbers.Label(comfortNumber(l.Value), "°"), climateWord(l.Kind), 88)
	}
}

func (c *tessInfo) comfortReading(b image.Rectangle, text, label string, px int) {
	line := tessBand(b, 8, 75)
	c.tessLine(line, text, px, false, c.pal.text)
	c.tessLine(tessBand(b, 72, 99), label, 23, false, lerp(c.pal.sub, c.pal.text, .5))
}

func comfortMode(mode string) (icon, shade string) {
	switch mode {
	case "heat":
		return "fire", "orange"
	case "cool":
		return "snowflake", "blue"
	case "heat_cool":
		return "thermostat", "mint"
	case "auto":
		return "thermometer-auto", "green"
	case "dry":
		return "water", "yellow"
	case "fan_only":
		return "fan", "mint"
	case "normal":
		return "water-percent", "blue"
	case "eco":
		return "leaf", "green"
	case "sleep":
		return "weather-night", "purple"
	case "boost", "high_demand":
		return "rocket-launch", "orange"
	case "gas":
		return "fire", "orange"
	case "electric":
		return "lightning-bolt", "yellow"
	case "heat_pump":
		return "heat-pump", "mint"
	}
	return "", ""
}

func (c *tessInfo) comfortRow(b image.Rectangle, row tessera.ComfortRow) {
	gap := c.gap
	if row.Kind != "mode" {
		symbol := map[string]string{"fan": "fan", "swing": "arrow-oscillating", "preset": "tune", "away": "account-arrow-right"}[row.Kind]
		icon := b
		icon.Max.X = icon.Min.X + min(72, b.Dy(), b.Dx()/5)
		c.tessKeyIcon(symbol, icon, icon.Dx()*2/3, c.pal.sub)
		b.Min.X = icon.Max.X + gap
	}
	n := len(row.Choices)
	for i, v := range row.Choices {
		key := infoKey{id: row.Kind + ":" + v.Value, text: v.Label, active: v.Value == row.Selected}
		at := image.Rect(b.Min.X+(b.Dx()+gap)*i/n, b.Min.Y, b.Min.X+(b.Dx()+gap)*(i+1)/n-gap, b.Max.Y)
		paint := c.pal
		if row.Kind == "mode" {
			icon, shade := comfortMode(v.Value)
			key.icon = icon
			key.text = comfortModeWord(v.Label)
			if shade != "" {
				c.pal.accent = tessLegible(swatches[shade], c.pal.card, c.pal)
			}
		} else if row.Kind == "fan" || row.Kind == "swing" || row.Kind == "away" {
			if _, known := fanWords[""][v.Label]; known {
				key.text = fanWord(v.Label)
			}
		}
		c.button(at, key)
		c.pal = paint
	}
}

// A dial shows the target on the device's own range. The smaller marker
// is the room reading. The existing horizontal humidity drag remains
// available across the dial alongside the two single-step buttons.
func (c *tessInfo) humidityDial(b image.Rectangle, adj dashAdjusting) {
	t := c.p.Tile
	l := t.Level
	side := min(b.Dx(), b.Dy())
	center := b.Min.Add(b.Max).Div(2)
	b = image.Rect(center.X-side/2, center.Y-side/2, center.X+side/2, center.Y+side/2)
	v := l.Value
	if adj.entity == t.Entity && adj.kind == l.Kind {
		v = adj.value
	}
	cx, cy := float64(center.X), float64(center.Y)
	radius := float64(side) * .44
	wide := max(4, radius*.15)
	start, sweep := .75*math.Pi, 1.5*math.Pi
	at := func(n float64) float64 { return start + sweep*tessFrac(n, l.Min, l.Max) }
	rail := lerp(c.pal.card, c.pal.sub, .2)
	blue := tessLegible(swatches["blue"], rail, c.pal)
	c.aaRing(cx, cy, radius, wide, start, start+sweep, rail)
	if v > l.Min {
		c.aaRing(cx, cy, radius, wide, start, at(v), blue)
	}
	if h := t.Comfort.Humidity; h != nil && *h >= l.Min && *h <= l.Max {
		a := at(*h)
		c.aaDisc(cx+radius*math.Cos(a), cy+radius*math.Sin(a), wide*.38, c.pal.text)
	}
	c.aaDisc(cx+radius*math.Cos(at(v)), cy+radius*math.Sin(at(v)), wide*.7, c.pal.text)
	reading := tessBand(b, 20, 84)
	reading.Min.X += side / 7
	reading.Max.X -= side / 7
	c.comfortReading(reading, t.Numbers.Label(comfortNumber(v), "%"), comfortTargetWord(), 68)
	c.hit(b, "slider")
	z := &c.zones[len(c.zones)-1]
	z.tessTrack = b
	z.adjust = &dashboard.Adjust{Entity: t.Entity, Kind: l.Kind, Min: l.Min, Max: l.Max, Step: l.Step, Value: l.Value}
}
