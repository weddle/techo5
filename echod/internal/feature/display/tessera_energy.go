//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

var energyLabels = map[string][7]string{
	"empty":    {"No readings", "Keine Messwerte", "Sin lecturas", "Aucune mesure", "Nessuna lettura", "Sem leituras", "Нет показаний"},
	"usage":    {"Usage", "Verbrauch", "Consumo", "Usage", "Consumo", "Consumo", "Расход"},
	"devices":  {"Devices", "Geräte", "Dispositivos", "Appareils", "Dispositivi", "Dispositivos", "Устройства"},
	"device":   {"Device", "Gerät", "Dispositivo", "Appareil", "Dispositivo", "Dispositivo", "Устройство"},
	"solar":    {"Solar", "Solar", "Solar", "Solaire", "Solare", "Solar", "Солнце"},
	"storage":  {"Storage", "Speicher", "Batería", "Stockage", "Accumulo", "Bateria", "Хранилище"},
	"year":     {"Year", "Jahr", "Año", "Année", "Anno", "Ano", "Год"},
	"grid":     {"Grid", "Netz", "Red", "Réseau", "Rete", "Rede", "Сеть"},
	"battery":  {"Battery", "Akku", "Batería", "Batterie", "Batteria", "Bateria", "Батарея"},
	"charge":   {"In", "Ein", "Entrada", "Entrée", "Entrata", "Entrada", "Заряд"},
	"out":      {"Out", "Aus", "Salida", "Sortie", "Uscita", "Saída", "Расход"},
	"home":     {"Home", "Haus", "Casa", "Maison", "Casa", "Casa", "Дом"},
	"return":   {"Export", "Einspeisung", "Vertido", "Injection", "Immissione", "Exportação", "Отдача"},
	"forecast": {"Forecast", "Prognose", "Previsión", "Prévision", "Previsione", "Previsão", "Прогноз"},
	"peak":     {"Peak", "Maximum", "Máximo", "Maximum", "Picco", "Pico", "Пик"},
	"average":  {"Average", "Mittel", "Media", "Moyenne", "Media", "Média", "Среднее"},
	"other":    {"Untracked", "Sonstiges", "Sin medir", "Non suivi", "Altro", "Outros", "Прочее"},
	"cycles":   {"Cycles", "Zyklen", "Ciclos", "Cycles", "Cicli", "Ciclos", "Циклы"},
}

func energyWord(key string) string {
	switch key {
	case "day":
		return tr("day")
	case "week":
		return tr("week")
	case "month":
		return tr("month")
	}
	n := map[string]int{"de": 1, "es": 2, "fr": 3, "it": 4, "pt": 5, "ru": 6}[screenLang()]
	return energyLabels[key][n]
}

func energyPercent(value float64) string { return fmt.Sprintf("%.0f%%", value) }

func energyDate(e *tessera.EnergyView, index int, h24 bool) string {
	d := e.Report
	if d == nil {
		return ""
	}
	day := time.Unix(d.Start+d.Offset, 0).UTC()
	lang := screenLang()
	switch e.Span {
	case "day":
		if index >= 0 {
			return tessTime(day.Add(time.Duration(index)*time.Hour), h24)
		}
		if e.Back == 0 {
			return locale.Today(lang)
		}
		if e.Back == 1 {
			return locale.Yesterday(lang)
		}
		return locale.ShortDate(day, lang)
	case "week":
		if index >= 0 {
			return locale.ShortWeekday(day.AddDate(0, 0, index), lang)
		}
		return locale.ShortMonthDay(day, lang) + " – " + locale.ShortMonthDay(day.AddDate(0, 0, 6), lang)
	case "month":
		if index >= 0 {
			return locale.ShortMonthDay(day.AddDate(0, 0, index), lang)
		}
		return locale.MonthYear(day, lang)
	default:
		if index >= 0 {
			return locale.ShortMonthYear(day.AddDate(0, index, 0), lang)
		}
		return strconv.Itoa(day.Year())
	}
}

func (r *paint) tessEnergyCard(p *tessera.Panel, rev string, adj dashAdjusting, pal dashPal) {
	c := tessInfo{paint: r, p: p, rev: rev, pal: pal, gap: max(5, min(18, min(r.w, r.h)/58))}
	a := p.Energy
	title := energyWord(a.What)
	if a.Report != nil && a.Report.Name != "" {
		title = a.Report.Name
	} else if a.What == "device" && !a.House {
		title = p.Tile.Name
	}
	stamp := energyDate(a, -1, p.Tile.Clock24h)
	if a.Report != nil && a.Loading {
		stamp += " · " + tr("ui_loading")
	}
	var retry []infoKey
	if a.TimedOut {
		stamp = tr("tessera_unavailable")
		retry = []infoKey{{id: a.Key("retry"), icon: "refresh", active: true}}
	}
	b := c.statusHeader(title, stamp, retry...)
	c.zones[0].ctl = a.Key("back")
	b = c.energyNavigation(b, a)
	switch {
	case a.Report == nil:
		msg := tr("ui_loading")
		if a.TimedOut {
			msg = tr("tessera_unavailable")
		}
		r.tessLine(b, msg, min(44, b.Dy()/3), false, pal.sub)
	case a.What == "devices":
		c.energyDevices(b, a)
	default:
		pick := -1
		if adj.entity == p.Tile.Entity && adj.kind == historyCursor {
			pick = min(a.Report.Count-1, int(clamp01(adj.value)*float64(a.Report.Count)))
		}
		c.energyGraph(b, a, pick)
	}
	r.setDash(c.zones, r.h)
}

func (c *tessInfo) energyNavigation(b image.Rectangle, a *tessera.EnergyView) image.Rectangle {
	h := max(31, min(c.w/7, c.h/11, 76))
	var tabs []infoKey
	for _, k := range []infoKey{{id: "usage", icon: "home"}, {id: "solar", icon: "solar-power"}, {id: "storage", icon: "battery"}, {id: "devices", icon: "view-grid"}} {
		if a.Tab(k.id) {
			k.text = energyWord(k.id)
			k.active = k.id == a.What || k.id == "devices" && a.What == "device"
			k.id = a.Key(k.id)
			tabs = append(tabs, k)
		}
	}
	if len(tabs) > 1 {
		bar := b
		bar.Max.Y = bar.Min.Y + h
		for i, k := range tabs {
			cell := energyPart(bar, i, len(tabs), c.gap)
			if cell.Dx() < 112 {
				k.text = ""
			}
			c.button(cell, k)
		}
		b.Min.Y = bar.Max.Y + c.gap
	}
	bar := b
	bar.Min.Y = bar.Max.Y - h
	for j, key := range []string{"earlier", "day", "week", "month", "year", "later"} {
		cell := energyPart(bar, j, 6, c.gap)
		if j == 0 || j == 5 {
			icon, enabled := "chevron-left", a.Earlier()
			if j == 5 {
				icon, enabled = "chevron-right", a.Back > 0
			}
			if enabled {
				c.button(cell, infoKey{id: a.Key(key), icon: icon})
			} else {
				c.tessKeyIcon(icon, cell, min(40, h*3/5), lerp(c.pal.bg, c.pal.sub, .45))
			}
			continue
		}
		label := energyWord(key)
		if cell.Dx() < 60 || cell.Dx() < 75 && len([]rune(label)) > 6 {
			if letters := []rune(label); len(letters) > 0 {
				label = string(letters[0])
			}
		}
		c.button(cell, infoKey{id: a.Key(key), text: label, active: key == a.Span})
	}
	b.Max.Y = bar.Min.Y - c.gap
	return b
}

func (c *tessInfo) energyDevices(b image.Rectangle, a *tessera.EnergyView) {
	d, p := a.Report, c.pal
	heading := b
	heading.Max.Y = heading.Min.Y + min(68, max(20, b.Dy()/6))
	text := energyWord("devices") + "  " + energyAmount(d.Tracked) + "   ·   " + energyWord("other") + "  " + energyAmount(d.Untracked)
	if b.Dx() < 335 {
		text = energyAmount(d.Tracked) + "   ·   " + energyWord("other") + " " + energyAmount(d.Untracked)
	}
	if b.Dx() < 335 && heading.Dy() >= 40 {
		c.tessLine(tessBand(heading, 0, 50), energyWord("devices")+"  "+energyAmount(d.Tracked), min(24, heading.Dy()*2/5), true, p.text)
		c.tessLine(tessBand(heading, 50, 100), energyWord("other")+"  "+energyAmount(d.Untracked), min(24, heading.Dy()*2/5), true, p.sub)
	} else {
		c.tessLine(heading, text, min(36, heading.Dy()*3/4), true, p.text)
	}
	b.Min.Y = heading.Max.Y
	if d.Pages > 1 {
		bar := b
		bar.Min.Y = bar.Max.Y - min(max(24, b.Dy()/7), 56)
		if d.Page > 0 {
			c.button(energyPart(bar, 0, 3, c.gap), infoKey{id: a.Key("prev"), icon: "chevron-left"})
		}
		if d.Page+1 < d.Pages {
			c.button(energyPart(bar, 2, 3, c.gap), infoKey{id: a.Key("next"), icon: "chevron-right"})
		}
		c.tessLine(energyPart(bar, 1, 3, c.gap), fmt.Sprintf("%d / %d", d.Page+1, d.Pages), min(26, bar.Dy()*2/3), false, p.sub)
		b.Max.Y = bar.Min.Y - c.gap
	}
	c.energyRows(b, a, d, "row:")
}

// The adjacent page is household consumption even on Solar, and it
// stays on the whole period while inspecting an individual bucket.
func (c *tessInfo) energyEquipment(b image.Rectangle, a *tessera.EnergyView) {
	d := a.Equipment
	heading := b
	heading.Max.Y = heading.Min.Y + min(106, b.Dy()/5)
	title := energyWord("devices") + "  ·  " + energyAmount(d.Tracked)
	context := energyWord("home") + "  ·  " + energyDate(a, -1, c.p.Tile.Clock24h)
	if d.Pages > 1 {
		context += fmt.Sprintf("   ·   1 / %d", d.Pages)
	}
	c.tessLine(tessBand(heading, 0, 55), title, min(36, heading.Dy()*2/5), true, c.pal.text)
	c.tessLine(tessBand(heading, 55, 100), context, min(24, heading.Dy()/3), false, c.pal.sub)
	b.Min.Y = heading.Max.Y + c.gap
	c.energyRows(b, a, d, "equipment:")
}

func (c *tessInfo) energyRows(b image.Rectangle, a *tessera.EnergyView, d *tessera.EnergyReport, prefix string) {
	p := c.pal
	n := len(d.Rows)
	if n == 0 {
		c.tessLine(b, "—", min(52, b.Dy()/3), false, p.sub)
		return
	}
	step := min(156, (b.Dy()+c.gap)/n)
	gap := min(c.gap, max(1, step/10))
	top := b.Min.Y + (b.Dy()-n*step+gap)/2
	for j, item := range d.Rows {
		box := image.Rect(b.Min.X, top+j*step, b.Max.X, top+(j+1)*step-gap)
		c.hit(box, a.Key(prefix+strconv.Itoa(j)))
		mark := energyInk(energyColor(item.Color), p, p.card)
		card := c.pressTinted(c.press.on && c.press.at.In(box), p.card, p.text)
		c.card(box, min(float64(box.Dy())/4, p.rad), card)
		line := box.Inset(min(c.gap, box.Dy()/12))
		if d.Max > 0 && item.Value > 0 && box.Dy() >= 30 {
			fill := line
			fill.Max.X = fill.Min.X + max(2, int(float64(line.Dx())*clamp01(item.Value/d.Max)))
			fill.Min.Y = fill.Max.Y - max(3, min(14, line.Dy()/9))
			c.roundFill(fill, float64(fill.Dy())/2, mark, mark)
			line.Max.Y = fill.Min.Y
		}
		icon := line
		icon.Max.X = icon.Min.X + min(line.Dx()/9, line.Dy())
		name := item.Icon
		if name == "" {
			name = "flash"
		}
		c.tessKeyIcon(name, icon, min(56, icon.Dy()*3/4), mark)
		line.Min.X = icon.Max.X + gap
		arrow := line
		arrow.Min.X = arrow.Max.X - min(42, max(14, line.Dy()/2))
		c.tessKeyIcon("chevron-right", arrow, arrow.Dx(), p.sub)
		line.Max.X = arrow.Min.X
		label := item.Name
		if item.Inside > 0 {
			label += fmt.Sprintf(" (%d)", item.Inside)
		}
		if line.Dx() < 220 && line.Dy() >= 46 {
			c.tessLine(tessBand(line, 0, 50), label, min(28, line.Dy()*2/5), true, p.text)
			c.tessLine(tessBand(line, 50, 100), energyAmount(item.Value), min(32, line.Dy()*2/5), true, mark)
			continue
		}
		value := line
		value.Min.X = value.Max.X - min(280, max(70, line.Dx()/3))
		c.tessLine(value, energyAmount(item.Value), min(44, line.Dy()*2/3), true, mark)
		line.Max.X = value.Min.X - gap
		c.tessLabel(line, label, min(40, line.Dy()*2/3), true, p.text, false)
	}
}

func (c *tessInfo) energyGraph(b image.Rectangle, a *tessera.EnergyView, pick int) {
	d, p := a.Report, c.pal
	storage := a.What == "storage"
	gap := c.gap
	area := b
	if a.Equipment != nil && a.Tab("devices") && (a.What == "usage" || a.What == "solar") && !a.Loading && !a.TimedOut && tessera.EnergyOverviewFits(c.w, c.h) {
		area.Max.X = b.Max.X - max(284, b.Dx()*35/100) - gap
		c.energyEquipment(image.Rect(area.Max.X+gap, b.Min.Y, b.Max.X, b.Max.Y), a)
	} else if storage && b.Dx() >= 760 && b.Dy() >= 280 {
		area.Max.X = b.Min.X + b.Dx()*2/3
		c.energyBattery(image.Rect(area.Max.X+gap, b.Min.Y, b.Max.X, b.Max.Y), d)
	}
	c.card(area, min(p.rad, float64(area.Dy()/10)), p.card)
	area = area.Inset(min(gap, area.Dy()/18))
	head := tessBand(area, 0, 23)
	label := tr("tessera_unavailable")
	for i := range d.Count {
		if _, _, known := energyBucket(&d.EnergyDay, i, storage); known {
			label = energyAmount(*d.Total)
			break
		}
	}
	if storage && a.Span == "day" && a.Back == 0 && d.Percent != nil {
		label = energyPercent(*d.Percent)
		if d.Power != nil {
			label += "  ·  " + tessWatts(*d.Power)
		}
	}
	if pick >= 0 {
		out, in, known := energyBucket(&d.EnergyDay, pick, storage)
		label = "—"
		if known {
			label = energyAmount(out)
		}
		if storage && known {
			label += "  /  " + energyAmount(in)
		}
		if !known && pick < len(d.Forecast) && d.Forecast[pick] > 0 {
			label = energyWord("forecast") + " " + energyAmount(d.Forecast[pick])
		}
		if storage && pick < len(d.Charge) && d.Charge[pick] != nil {
			label += " · " + energyPercent(*d.Charge[pick])
		}
		label = energyDate(a, pick, c.p.Tile.Clock24h) + "   " + label
	}
	foot := tessBand(area, 79, 100)
	times := tessBand(area, 67, 79)
	plot := tessBand(area, 26, 66)
	if area.Dy() < 180 {
		head = tessBand(area, 0, 20)
		plot = tessBand(area, 21, 50)
		times = tessBand(area, 50, 66)
		foot = tessBand(area, 66, 100)
	}
	c.energyLegend(foot, a, pick)
	peak := c.energyBars(plot, &d.EnergyDay, p, p.card, storage, pick, d.Charge)
	c.hit(plot, historyCursor)
	if peak > 0 && area.Dx() >= 448 && plot.Dy() >= 105 && pick < 0 && a.What != "device" && len(d.Forecast) == 0 {
		left := head
		inset := max(110, head.Dx()/5)
		left.Max.X = left.Min.X + inset
		head.Min.X += inset
		head.Max.X -= inset
		c.tessLine(left, energyWord("peak")+" "+energyAmount(peak), min(24, head.Dy()/3), false, p.sub)
	}
	c.tessLine(head, label, min(72, head.Dy()*4/5), true, p.text)
	// Centre each tick on its own bar. Leave enough space on both
	// sides for the first and last labels on narrow displays.
	labels := min(d.Count, max(2, min(7, times.Dx()/90)))
	switch {
	case d.Count == 24 && labels >= 4:
		labels -= labels % 2
	case d.Count == 7 && labels >= 4:
		labels = 7
	case d.Count == 12:
		// Use whole groups of months so each full month/year caption fits.
		labels = min(4, max(2, times.Dx()/150))
	}
	for j := range labels {
		i := int(float64(d.Count) * (float64(j) + .5) / float64(labels))
		box := energyPart(times, j, labels, 0)
		mid := times.Min.X + times.Dx()*(i*2+1)/(d.Count*2)
		half := min(mid-box.Min.X, box.Max.X-mid)
		box.Min.X, box.Max.X = mid-half, mid+half
		c.tessLine(box, energyDate(a, i, c.p.Tile.Clock24h), min(22, times.Dy()*3/4), false, p.sub)
	}
}

// Shares describe the measured layers in the current legend. Forecasts
// and device consumption have their own scopes and never enter the mix.
func energyMix(a *tessera.EnergyView, pick int) ([]*float64, float64) {
	d := a.Report
	measured := make([]*float64, len(d.Sources))
	complete := !a.Loading && !a.TimedOut && (a.What == "usage" || a.What == "solar") && (pick >= 0 || d.Total != nil && *d.Total > 0)
	sum := 0.
	for i, key := range d.Sources {
		if pick < 0 {
			measured[i] = d.SourceTotal(i)
		} else if i < len(d.Series) && pick < len(d.Series[i]) {
			measured[i] = d.Series[i][pick]
		}
		if pick < 0 && i > 0 && measured[i] != nil {
			// A share would silently count gaps as zero if only one
			// layer had a reading in a particular interval.
			for j, v := range d.Series[i] {
				if j >= len(d.Series[0]) || (v == nil) != (d.Series[0][j] == nil) {
					complete = false
					break
				}
			}
		}
		if measured[i] == nil || slices.Contains(d.Sources[:i], key) {
			complete = false
			continue
		}
		sum += *measured[i]
	}
	if !complete {
		sum = 0
	}
	return measured, sum
}

func energyFraction(v, total float64) string {
	if total <= 0 {
		return ""
	}
	if v > 0 && v < total/100 {
		return "<1%"
	}
	if v < total && v > total*.99 {
		return ">99%"
	}
	return energyPercent(v / total * 100)
}

func (c *tessInfo) energyLegend(b image.Rectangle, a *tessera.EnergyView, pick int) {
	d, p := a.Report, c.pal
	type entry struct {
		name  string
		value *float64
		ink   color.RGBA
	}
	var entries []entry
	if a.What != "usage" && a.What != "solar" {
		pick = -1
	}
	values, sum := energyMix(a, pick)
	for k, key := range d.Sources {
		label := key
		if a.What == "storage" && key == "battery" {
			label = "out"
		}
		if a.What == "solar" && key == "solar" {
			label = "home"
		}
		ink := energyInk(key, p, p.card)
		if a.What == "device" {
			best, sum, n := 0., 0., 0
			for _, v := range d.Series[k] {
				if v != nil {
					best = max(best, *v)
					sum += *v
					n++
				}
			}
			if n > 0 {
				entries = []entry{{"average", new(sum / float64(n)), ink}, {"peak", &best, p.text}}
			}
			break
		}
		entries = append(entries, entry{label, values[k], ink})
	}
	if len(d.Forecast) > 0 {
		forecast := 0.
		if pick >= 0 && pick < len(d.Forecast) {
			forecast = d.Forecast[pick]
		} else {
			for _, v := range d.Forecast {
				forecast += v
			}
		}
		entries = append(entries, entry{"forecast", &forecast, p.sub})
	}
	// Tall Panels have room to list each source on its own line.
	stacked := b.Dx() < len(entries)*104 && b.Dy() >= len(entries)*19
	shares := sum > 0 && (stacked || b.Dx() >= len(entries)*104 && b.Dy() >= 32)
	if shares && len(values) > 1 && b.Dy() >= 46 && (!stacked || b.Dy() >= len(entries)*24+8) {
		// Accumulate at full precision so rounding never inflates a tiny layer.
		strip := b
		strip.Max.Y = b.Min.Y + min(12, b.Dy()/10)
		start, total := b.Min.X, 0.
		for i, amount := range values {
			total += *amount
			end := b.Min.X + int(total/sum*float64(b.Dx()))
			if end > start {
				c.fillRect(image.Rect(start, b.Min.Y, end, strip.Max.Y), entries[i].ink)
			}
			start = end
		}
		b.Min.Y = strip.Max.Y + 2
	}
	for i, e := range entries {
		cell := energyPart(b, i, len(entries), 2)
		name := energyWord(e.name)
		text := "—"
		if e.value != nil {
			text = energyAmount(*e.value)
		}
		if shares && i < len(values) {
			percentage := energyFraction(*e.value, sum)
			if len(values) == 1 && (pick >= 0 || d.Total != nil && *d.Total == *e.value) {
				text = percentage
			} else {
				name += " · " + percentage
			}
		}
		if stacked {
			row := tessBand(b, 100*i/len(entries), 100*(i+1)/len(entries))
			left, right := row, row
			left.Max.X = row.Min.X + row.Dx()*55/100
			right.Min.X = left.Max.X + 2
			c.tessLine(left, name, min(24, row.Dy()*3/4), true, e.ink)
			c.tessLine(right, text, min(28, row.Dy()*3/4), true, p.text)
		} else if cell.Dy() < 32 {
			if cell.Dx() >= 122 {
				text = name + " " + text
			}
			c.tessLine(cell, text, min(22, cell.Dy()*4/5), true, e.ink)
		} else {
			c.tessLine(tessBand(cell, 0, 50), name, min(24, cell.Dy()*2/5, cell.Dx()/5), true, e.ink)
			c.tessLine(tessBand(cell, 50, 100), text, min(32, cell.Dy()*2/5, cell.Dx()/5), true, p.text)
		}
	}
}

func (c *tessInfo) energyBattery(b image.Rectangle, d *tessera.EnergyReport) {
	p := c.pal
	c.card(b, p.rad, p.card)
	b = b.Inset(c.gap)
	var lines []string
	if d.Capacity != nil {
		s := energyAmount(*d.Capacity)
		if d.Percent != nil {
			s = energyAmount(*d.Capacity**d.Percent/100) + " / " + s
		}
		lines = append(lines, s)
	}
	if d.Full > 0 || d.Empty > 0 {
		when, to := d.Full, "100%"
		if when == 0 {
			when, to = d.Empty, "0%"
		}
		lines = append(lines, to+" · "+tessTime(time.Unix(when+d.Offset, 0).UTC(), c.p.Tile.Clock24h))
	}
	if len(d.Flow) == 4 {
		for i, key := range []string{"solar", "grid", "home", "grid"} {
			prefix := energyWord("charge")
			if i >= 2 {
				prefix = energyWord("out")
			}
			lines = append(lines, prefix+" · "+energyWord(key)+"  "+energyAmount(d.Flow[i]))
		}
	}
	if d.Coverage != nil {
		lines = append(lines, energyWord("home")+"  "+energyPercent(*d.Coverage))
	}
	if d.Cycles != nil {
		lines = append(lines, energyWord("cycles")+fmt.Sprintf("  %.2f", *d.Cycles))
	}
	if d.Efficiency != nil {
		lines = append(lines, energyWord("out")+" / "+energyWord("charge")+"  "+energyPercent(*d.Efficiency))
	}
	for _, cell := range d.Batteries {
		word := cell.Name
		if cell.Percent != nil {
			word += "  " + energyPercent(*cell.Percent)
		}
		if cell.Capacity != nil {
			word += " · " + energyAmount(*cell.Capacity)
		}
		lines = append(lines, word)
	}
	rows := min(len(lines), max(1, b.Dy()/22))
	for i := range rows {
		at := tessBand(b, 100*i/rows, 100*(i+1)/rows)
		ink := p.text
		if i%2 == 1 {
			ink = p.sub
		}
		c.tessLine(at, lines[i], min(27, at.Dy()*2/3), false, ink)
	}
}
