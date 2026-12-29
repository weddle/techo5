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

func comfortStatus(t tessera.Placed, compact bool) string {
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
		reading := t.Numbers.Label(comfortNumber(*f.Current), unit)
		if !compact {
			reading = climateWord("now") + " " + reading
		}
		list = append(list, reading)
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

// Mode, blower speed and vane movement can all have an "Auto" choice.
// Reserve the same rail for the latter two, even when a group wraps.
func climateRail(width, height int) int {
	if width >= 440 {
		return min(144, width/4)
	}
	return min(72, max(40, height), width/5)
}

func comfortLabel(kind, label string) string {
	if kind == "mode" {
		return comfortModeWord(label)
	}
	if kind == "fan" || kind == "swing" || kind == "away" {
		if _, known := fanWords[""][label]; known {
			return fanWord(label)
		}
	}
	return label
}

func (c *tessInfo) comfortLines(rows []tessera.ComfortRow, width, height int) []tessera.ComfortRow {
	climate := tesseraDomain(c.p.Tile.Entity) == "climate"
	var lines []tessera.ComfortRow
	for _, row := range rows {
		w, minimum, gap := width, 90, 0
		if climate {
			// Budget for the bold selected value as well as the plain
			// ones. Keep short speed choices together on small screens.
			gap = c.gap
			w -= climateRail(width, height) + gap
			minimum = 58
			if row.Kind == "mode" {
				w = width
				minimum = max(90, 2*height)
			}
			face := c.textFacePx(true, max(12, min(16, height/3)))
			for _, v := range row.Choices {
				label := comfortLabel(row.Kind, v.Label)
				length := c.width(face, label)
				minimum = max(minimum, length+min(24, length/4+2))
			}
		} else if row.Kind != "mode" {
			w -= min(72, width/5)
		}
		n := max(1, min(6, (w+gap)/(minimum+gap)))
		rest := row.Choices
		for len(rest) > 0 {
			at := min(n, len(rest))
			if climate && len(rest) > n {
				// Balance wrapped choices. If all speeds cannot fit,
				// leave the short row first to keep a trailing pair.
				count := (len(rest) + n - 1) / n
				at = (len(rest) + count - 1) / count
				if row.Kind == "fan" {
					at = len(rest) / count
				}
			}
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
	climate := tesseraDomain(t.Entity) == "climate"
	b := c.statusHeader(t.Name, comfortStatus(t, climate && r.w < 320), keys...)
	width := min(b.Dx(), max(560, min(1050, min(r.w, r.h))))
	b.Min.X = (r.w - width) / 2
	b.Max.X = b.Min.X + width
	rowH := max(32, min(84, min(r.w, r.h)/10))
	lines := c.comfortLines(f.Rows, width, rowH)
	height := 0
	if t.Level != nil || f.Low != nil {
		height = min(228, max(72, min(b.Dy()/3, rowH*5/2)))
	}
	lo, hi := 0, len(lines)
	if len(lines) > 0 {
		// Reserve the pager before sizing the rows, including at 240px.
		capacity := len(f.Rows)
		if climate {
			capacity = len(lines)
		}
		per := max(1, min(capacity, (b.Dy()-height)/(rowH+c.gap)))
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
	if climate && hi-lo < len(lines) {
		// Keep +/- in place when moving to a shorter last page.
		y = b.Min.Y + c.gap/2
	}
	if height > 0 {
		c.comfortTarget(image.Rect(b.Min.X, y, b.Max.X, y+height-min(c.gap, height/10)), rowH, adj)
		y += height
	} else if hi == lo {
		c.tessLine(b, comfortStatus(t, false), min(52, b.Dy()/4), true, pal.text)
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
	// A stale pair stays readable. Only a live pair owns +/- hit zones,
	// each tied to both of the targets shown when the finger landed.
	if f.Low == nil || f.Range != nil {
		c.button(image.Rect(b.Min.X, y, x-c.gap, y+keyH), infoKey{id: down, icon: "minus"})
		c.zones[len(c.zones)-1].tessRange = f.Range
		c.button(image.Rect(x+w+c.gap, y, b.Max.X, y+keyH), infoKey{id: up, icon: "plus"})
		c.zones[len(c.zones)-1].tessRange = f.Range
	}
	center := image.Rect(x, b.Min.Y, x+w, b.Max.Y)
	if t.Level != nil && t.Level.Kind == "humidity" {
		c.humidityDial(center, adj)
		return
	}
	if f.Low == nil {
		c.comfortReading(center, t.Numbers.Label(comfortNumber(t.Level.Value), "°"), comfortTargetWord(), 112)
		return
	}
	inset := min(5, c.gap/2)
	labels := c.climateTargetLabels((w-c.gap)/2 - 2*inset)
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
		c.comfortReading(at.Inset(inset), t.Numbers.Label(comfortNumber(l.Value), "°"), labels[i], 88)
	}
}

// Shorten both ends together. In a narrow column even the native word
// for cooling can overflow, so use the localized Low/High pair there.
func (c *tessInfo) climateTargetLabels(room int) [2]string {
	face := c.textFacePx(false, 12)
	for _, pair := range [][2]string{
		{climateWord("low"), climateWord("high")},
		{climateWord("heat"), climateWord("cool")},
	} {
		if max(c.width(face, pair[0]), c.width(face, pair[1])) <= room {
			return pair
		}
	}
	return [2]string{fanWord("low"), fanWord("high")}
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

func comfortRole(kind string) (string, string) {
	switch kind {
	case "fan":
		return "speedometer", fanWord("speed")
	case "swing":
		word := map[string]string{"de": "Schwenken", "es": "Oscilación", "fr": "Balayage", "it": "Oscillazione", "pt": "Oscilação", "ru": "Качание"}[screenLang()]
		if word == "" {
			word = "Swing"
		}
		return "arrow-oscillating", word
	case "away":
		return "account-arrow-right", ""
	}
	return "tune", ""
}

func (c *tessInfo) comfortRow(b image.Rectangle, row tessera.ComfortRow) {
	climate := tesseraDomain(c.p.Tile.Entity) == "climate"
	gap := c.gap
	if row.Kind != "mode" {
		symbol, caption := comfortRole(row.Kind)
		rail := b
		rail.Max.X = rail.Min.X + min(72, b.Dy(), b.Dx()/5)
		if climate {
			rail.Max.X = rail.Min.X + climateRail(b.Dx(), b.Dy())
		}
		b.Min.X = rail.Max.X + gap
		icon := rail
		switch {
		case caption != "" && rail.Dx() > 72:
			icon.Max.X = icon.Min.X + min(42, rail.Dx()/3)
			rail.Min.X = icon.Max.X
			c.tessLine(rail, caption, min(22, b.Dy()/2), false, c.pal.text)
		case caption != "" && c.width(c.textFacePx(false, 12), caption) <= rail.Dx():
			icon.Max.Y = icon.Min.Y + icon.Dy()/2
			rail.Min.Y = icon.Max.Y
			c.tessLine(rail, caption, 12, false, c.pal.text)
		}
		c.tessKeyIcon(symbol, icon, min(icon.Dx(), icon.Dy())*2/3, c.pal.sub)
	}
	n := len(row.Choices)
	for i, v := range row.Choices {
		key := infoKey{id: row.Kind + ":" + v.Value, text: comfortLabel(row.Kind, v.Label), active: v.Value == row.Selected}
		at := image.Rect(b.Min.X+(b.Dx()+gap)*i/n, b.Min.Y, b.Min.X+(b.Dx()+gap)*(i+1)/n-gap, b.Max.Y)
		paint := c.pal
		if row.Kind == "mode" {
			icon, shade := comfortMode(v.Value)
			key.icon = icon
			if tint, ok := swatches[c.p.Tile.Background]; ok {
				c.pal.accent = tessLegible(tint, c.pal.card, c.pal)
			} else if shade != "" {
				c.pal.accent = tessLegible(swatches[shade], c.pal.card, c.pal)
			}
		}
		if climate || row.Kind == "mode" {
			c.climateButton(at, key)
		} else {
			c.button(at, key)
		}
		c.pal = paint
	}
}

// The shared button omits words below a 2:1 aspect ratio. Drop the
// decoration first, and give a long device-supplied label a second line.
func (c *tessInfo) climateButton(b image.Rectangle, key infoKey) {
	face := c.textFacePx(key.active, max(12, min(16, b.Dy()/3)))
	width := c.width(face, key.text)
	if b.Dx() < 2*b.Dy() || width > b.Dx()-b.Dy()-10 {
		key.icon = ""
	}
	room := b.Dx() - 2*min(12, b.Dx()/10)
	if width <= room {
		c.button(b, key)
		return
	}
	lines := c.tessLabelLines(face, key.text, room, 2, false, 0)
	key.text = ""
	c.button(b, key)
	ink := c.pal.text
	if key.active {
		ink = c.pal.bg
	}
	for i, line := range lines {
		c.tessLine(tessBand(b, i*100/len(lines), (i+1)*100/len(lines)), line, 16, key.active, ink)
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
	accent := tessLevelColor(t, "humidity", c.pal, rail)
	c.aaRing(cx, cy, radius, wide, start, start+sweep, rail)
	if v > l.Min {
		c.aaRing(cx, cy, radius, wide, start, at(v), accent)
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
