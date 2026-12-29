//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func energyAmount(v float64) string {
	precision := 2
	if v > 0 && v < .001 {
		return "<0.001 kWh"
	}
	if v > 0 && v < .01 {
		precision = 3
	} else if v >= 100 {
		precision = 0
	} else if v >= 10 {
		precision = 1
	}
	return strconv.FormatFloat(v, 'f', precision, 64) + " kWh"
}

func energyInk(key string, p dashPal, bg color.RGBA) color.RGBA {
	hue := ""
	switch key {
	case "solar":
		hue = "yellow"
	case "grid":
		hue = "blue"
	case "return":
		hue = "orange"
	case "battery":
		hue = "mint"
	case "charge":
		hue = "purple"
	case "home":
		hue = "pink"
	default:
		if len(key) == 2 && key[0] == 'c' && key[1] >= '0' && key[1] <= '8' {
			hue = [...]string{"blue", "mint", "purple", "orange", "green", "red", "pink", "yellow", "gray"}[key[1]-'0']
		}
	}
	if c, ok := swatches[hue]; ok {
		return tessLegible(c, bg, p)
	}
	return p.accent
}

func energyPart(b image.Rectangle, i, n, gap int) image.Rectangle {
	x := b.Min.X
	b.Min.X = x + (b.Dx()+gap)*i/n
	b.Max.X = x + (b.Max.X-x+gap)*(i+1)/n - gap
	return b
}

type powerSource struct {
	icon, view, key string
	watts           float64
	route           int // Index of the measured source-to-house flow.
	reverse         bool
}

func powerSources(q *tessera.Power) []powerSource {
	var parts []powerSource
	if q.Sources&1 != 0 {
		parts = append(parts, powerSource{"solar-power", "solar", "solar", q.Watts[0], 0, false})
	}
	if q.Sources&2 != 0 {
		if q.Watts[1] > 0 || q.Watts[2] == 0 {
			parts = append(parts, powerSource{"transmission-tower", "", "grid", q.Watts[1], 3, false})
		}
		if q.Watts[2] > 0 {
			parts = append(parts, powerSource{"transmission-tower", "", "return", q.Watts[2], 3, true})
		}
	}
	if q.Sources&4 != 0 {
		if q.Watts[3] > 0 || q.Watts[4] == 0 {
			parts = append(parts, powerSource{"battery", "storage", "battery", q.Watts[3], 5, false})
		}
		if q.Watts[4] > 0 {
			parts = append(parts, powerSource{"battery-charging", "storage", "charge", q.Watts[4], 5, true})
		}
	}
	return parts
}

// The grid's import and export directions matter even when the meter
// and house show the same number. A lone local supply can share a label.
func (src powerSource) sharesHome(watts float64) bool {
	return src.key != "grid" && !src.reverse && src.watts == watts
}

func (src powerSource) arrow() string {
	switch src.key {
	case "grid":
		return "→"
	case "return":
		return "←"
	case "charge":
		return "↓"
	case "battery":
		return "↑"
	}
	return ""
}

func (src powerSource) label(d *powerDiagram) string {
	if dir := src.arrow(); dir != "" {
		return dir + " " + d.watts(src.watts)
	}
	return d.watts(src.watts)
}

// Keep source icons large enough to be useful at one cell. Additional
// room gets a strip of individual loads from the power diagram.
func (r *paint) tessEnergy(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, now time.Time) []dashTile {
	q := t.Face.Power
	if t.Name == t.Entity {
		t.Name = energyWord("home")
	}
	if q == nil || len(q.Watts) != 6 {
		r.tessLine(tessBand(b, 0, 30), t.Name, r.s(25), false, p.sub)
		r.tessLine(tessBand(b, 30, 85), tr("tessera_unavailable"), r.s(24), false, p.sub)
		return nil
	}
	var zones []dashTile
	hit := func(a image.Rectangle, key string) {
		if grant := t.EnergyLink(); grant != 0 && a.Dx() >= 32 && a.Dy() >= 30 {
			zones = append(zones, dashTile{r: a, tess: t.I + 1, entity: t.Entity, tessGrant: grant, ctl: "energy:" + key})
		}
	}
	if r.tessPowerDiagram(b, t, p, card, now, hit) {
		return zones
	}
	d := powerDiagram{paint: r, pal: p, base: card, numbers: t.Numbers, hit: hit}
	if b.Dx() >= 225 && b.Dy() >= 156 && len(q.Equipment) > 0 {
		line := tessBand(b, 73, 100)
		b = tessBand(b, 0, 70)
		n := min(len(q.Equipment), b.Dx()/100, 6)
		more := n < len(q.Equipment)
		gap := min(10, line.Dy()/9)
		for j := range n {
			box := energyPart(line, j, n, gap)
			row := q.Equipment[j]
			bg := lerp(card, p.sub, .1)
			r.roundFill(box, float64(min(18, box.Dy()/5)), bg, bg)
			if more && j == n-1 {
				r.tessKeyIcon("view-grid", tessBand(box, 8, 60), min(40, box.Dy()/2), p.sub)
				r.tessLine(tessBand(box, 57, 98), energyWord("devices"), min(26, box.Dy()/3), true, p.text)
				hit(box, "devices")
				continue
			}
			if row.Name == "" {
				continue
			}
			hit(box, "device:"+row.Entity)
			box = box.Inset(min(8, gap/2))
			if box.Dx() >= 155 && box.Dy() >= 48 {
				icon := box
				icon.Max.X = icon.Min.X + min(box.Dx()/4, box.Dy()*2/3)
				r.tessKeyIcon(row.Icon(), icon, min(42, icon.Dx()*4/5), p.accent)
				box.Min.X = icon.Max.X + 2
			}
			value := "—"
			if row.Watts != nil && *row.Watts >= 0 {
				value = d.watts(*row.Watts)
			}
			r.tessLine(tessBand(box, 0, 47), row.Name, min(24, box.Dy()/3), false, p.sub)
			r.powerReading(tessBand(box, 47, 100), value, min(36, box.Dy()*2/5), true, p.text)
		}
	}
	d.summary(b, t.Name, q)
	return zones
}

func (d *powerDiagram) summary(b image.Rectangle, name string, q *tessera.Power) {
	parts := powerSources(q)
	// On a narrow tile stack the readings instead of truncating their
	// units. With little height as well, put Home in the first cell.
	n := len(parts)
	gap := max(4, min(12, b.Dx()/40))
	head, body := tessBand(b, 0, 57), tessBand(b, 58, 100)
	stack := n > 1 && b.Dx() < n*(68+gap)
	cells := stack && b.Dy() < 32+n*30
	cols := 2
	if b.Dy() < 90 && n >= 4 {
		cols = 3
	}
	rows := (n + cols) / cols
	// Divide pixels directly. Two rounded percentages can shorten
	// a 30-pixel source target by one pixel.
	row := func(box image.Rectangle, i, count int) image.Rectangle {
		h := box.Dy()
		box.Max.Y = box.Min.Y + h*(i+1)/count
		box.Min.Y += h * i / count
		return box
	}
	if cells {
		head = energyPart(row(b, 0, rows), 0, cols, 2)
	} else if stack {
		head.Max.Y = b.Min.Y + min(b.Dy()*2/5, b.Dy()-n*30)
		body.Min.Y = head.Max.Y
	}
	d.tessLine(tessBand(head, 0, 42), name, min(40, head.Dy()/3), false, d.pal.sub)
	d.powerReading(tessBand(head, 42, 100), d.watts(q.Watts[5]), min(128, head.Dy()/2), true, d.pal.text)
	for i, src := range parts {
		a := energyPart(body, i, n, gap)
		switch {
		case cells:
			a = energyPart(row(b, (i+1)/cols, rows), (i+1)%cols, cols, 2)
		case stack:
			a = row(body, i, n)
		}
		if src.view != "" {
			d.hit(a, src.view)
		}
		mark := energyInk(src.key, d.pal, d.base)
		label := src.label(d)
		if n == 1 && src.sharesHome(q.Watts[5]) {
			label = energyWord(src.key)
		}
		if stack && !cells {
			icon := a
			icon.Max.X = icon.Min.X + min(a.Dx()/4, a.Dy())
			d.tessKeyIcon(src.icon, icon, min(56, icon.Dx()*4/5), mark)
			a.Min.X = icon.Max.X
		} else if a.Dy() >= 30 && a.Dx() > 22 {
			icon := tessBand(a, 0, 50)
			a = tessBand(a, 50, 100)
			if dir := src.arrow(); cells && dir != "" {
				d.tessLine(energyPart(icon, 1, 2, 0), dir, min(20, icon.Dy()), true, mark)
				icon = energyPart(icon, 0, 2, 0)
				label = d.watts(src.watts)
			}
			d.tessKeyIcon(src.icon, icon, min(72, icon.Dx()*2/3, icon.Dy()*4/5), mark)
		}
		d.powerReading(a, label, min(40, a.Dy()*4/5), true, mark)
	}
}

func (r *paint) tessEnergyDay(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	q := t.Face.Energy
	if t.Name == t.Entity {
		key := "usage"
		if t.Entity == "screen.solar_today" {
			key = "solar"
		}
		t.Name = energyWord(key) + " · " + tr("today")
	}
	if q == nil || q.Total == nil {
		if t.Face.NoReadings {
			t.Value = energyWord("empty")
		}
		// Center the complete status under its badge on a narrow column.
		stack := b.Dx() < 224 || b.Dy() > b.Dx()*3/2
		if b.Dy() >= 126 && (t.FullPage || stack) {
			r.tessFullSummary(b, t, p, card)
		} else {
			r.tessEntityRow(b, t, p, card)
		}
		return
	}
	text, bars := tessBand(b, 0, 57), tessBand(b, 63, 98)
	if t.Cols == 2 && b.Dx() > b.Dy()*3/2 && b.Dx() >= 276 {
		text, bars = energyPart(b, 0, 2, 8), energyPart(b, 1, 2, 8)
		text, bars = tessBand(text, 13, 87), tessBand(bars, 9, 91)
	}
	r.tessLine(tessBand(text, 0, 44), t.Name, min(40, text.Dy()/3), false, p.sub)
	r.tessLine(tessBand(text, 44, 100), energyAmount(*q.Total), min(104, text.Dy()/2), true, p.text)
	r.energyBars(bars, q, p, card, false, -1, nil)
}

func energyBucket(day *tessera.EnergyDay, i int, storage bool) (out, in float64, known bool) {
	for k, layer := range day.Series {
		if i >= len(layer) || layer[i] == nil || *layer[i] < 0 || *layer[i] > 1e12 {
			continue
		}
		known = true
		if storage && k < len(day.Sources) && day.Sources[k] == "charge" {
			in += *layer[i]
		} else {
			out += *layer[i]
		}
	}
	return
}

// The same stack is used by the small cards and the detail graph. Missing
// recorder values remain gaps. A grey marker only indicates a future slot.
func (r *paint) energyBars(b image.Rectangle, day *tessera.EnergyDay, p dashPal, bg color.RGBA, storage bool, pick int, charge []*float64) float64 {
	n := 0
	for _, layer := range day.Series {
		n = max(n, min(31, len(layer)))
	}
	if n == 0 || b.Dx() < n || b.Dy() < 5 {
		return 0
	}
	peak := 0.
	forecast := func(i int) float64 {
		if i >= day.Current && i < len(day.Forecast) && day.Forecast[i] > 0 && day.Forecast[i] < 1e12 {
			return day.Forecast[i]
		}
		return 0
	}
	for i := range n {
		out, in, _ := energyBucket(day, i, storage)
		peak = max(peak, out, in, forecast(i))
	}
	zero, h := b.Max.Y, b.Dy()
	if storage {
		h = b.Dy() / 2
		zero = b.Min.Y + h
		r.aaLine(float64(b.Min.X), float64(zero), float64(b.Max.X-1), float64(zero), 1, lerp(bg, p.sub, .65))
	}
	px := func(v float64) int {
		if v <= 0 || peak <= 0 {
			return 0
		}
		return min(h, max(1, int(math.Round(v/peak*float64(h)))))
	}
	gap := min(10, b.Dx()/n/5)
	line := p.text
	last := -1
	for i := range n {
		at := energyPart(b, i, n, gap)
		if at.Empty() {
			continue
		}
		if pick == i {
			r.roundFill(at, 2, lerp(bg, p.sub, .18), lerp(bg, p.sub, .18))
		}
		paint := func(y1, y2 int, c color.RGBA) {
			if y1 >= y2 {
				return
			}
			if pick >= 0 && pick != i {
				c = lerp(bg, c, .38)
			}
			r.roundFill(image.Rect(at.Min.X, y1, at.Max.X, y2), float64(min(6, at.Dx()/5, (y2-y1)/4)), c, c)
		}
		if v := forecast(i); v > 0 {
			paint(zero-px(v), zero, lerp(bg, energyInk("solar", p, bg), .35))
		}
		top := zero
		_, _, known := energyBucket(day, i, storage)
		for k, layer := range day.Series {
			if i >= len(layer) || layer[i] == nil || *layer[i] <= 0 || *layer[i] > 1e12 {
				continue
			}
			key := ""
			if k < len(day.Sources) {
				key = day.Sources[k]
			}
			height := px(*layer[i])
			ink := energyInk(key, p, bg)
			if storage && key == "charge" {
				paint(zero, min(b.Max.Y, zero+height), ink)
				continue
			}
			y := max(b.Min.Y, top-height)
			paint(y, top, ink)
			top = y
		}
		if top == zero && !storage {
			if known {
				paint(zero-1, zero, p.accent)
			} else if day.Current >= 0 && i > day.Current && forecast(i) == 0 {
				paint(zero-max(2, h/35), zero, lerp(bg, p.sub, .4))
			}
		}
		if i < len(charge) && charge[i] != nil {
			cx := (at.Min.X + at.Max.X) / 2
			y := b.Max.Y - 1 - int(*charge[i]/100*float64(b.Dy()-2))
			width := float64(max(1, min(4, b.Dy()/60)))
			if last >= 0 {
				r.aaLine(float64(cx-b.Dx()/n), float64(last), float64(cx), float64(y), width, line)
			}
			r.aaLine(float64(cx-1), float64(y), float64(cx+1), float64(y), width+1, line)
			last = y
		} else {
			last = -1
		}
	}
	return peak
}

func energyColor(n int) string { return fmt.Sprintf("c%d", n) }
