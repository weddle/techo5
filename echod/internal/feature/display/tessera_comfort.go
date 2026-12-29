//go:build !dot && !spot

package display

import (
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func comfortNumber(v float64) string {
	return strconv.FormatFloat(math.Round(v*1e6)/1e6, 'f', -1, 64)
}

func comfortStatus(t tessera.Placed) string {
	f := t.Comfort
	status := climateWord(t.State)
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
		list = append(list, climateWord("now")+" "+comfortNumber(*f.Current)+unit)
	}
	if f.Humidity != nil {
		list = append(list, comfortNumber(*f.Humidity)+"%")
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
		c.comfortTarget(image.Rect(b.Min.X, y, b.Max.X, y+height-min(c.gap, height/10)), rowH)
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

func (c *tessInfo) comfortTarget(b image.Rectangle, keyH int) {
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
	if f.Low == nil {
		c.comfortReading(center, comfortNumber(t.Level.Value)+"°", comfortTargetWord(), 112)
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
		c.comfortReading(at.Inset(min(5, c.gap/2)), comfortNumber(l.Value)+"°", climateWord(l.Kind), 88)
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
	}
	return "", ""
}

func (c *tessInfo) comfortRow(b image.Rectangle, row tessera.ComfortRow) {
	gap := c.gap
	if row.Kind != "mode" {
		symbol := map[string]string{"fan": "fan", "swing": "arrow-oscillating", "preset": "tune"}[row.Kind]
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
			key.text = climateWord(v.Label)
			if shade != "" {
				c.pal.accent = tessLegible(swatches[shade], c.pal.card, c.pal)
			}
		} else if row.Kind == "fan" || row.Kind == "swing" {
			if _, known := fanWords[""][v.Label]; known {
				key.text = fanWord(v.Label)
			}
		}
		c.button(at, key)
		c.pal = paint
	}
}
