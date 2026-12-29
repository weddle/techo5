//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"image/color"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

const historyCursor = "panel-history-graph"

// Graph touches are read-only. A drag can never become a number adjustment.
func (d *Display) tessHistoryTouch(t *dashTile, x int) bool {
	if t == nil || !t.tessPanel || t.ctl != historyCursor {
		return false
	}
	d.dashAdjust = dashAdjusting{entity: t.entity, kind: historyCursor, value: clamp01(float64(x-t.r.Min.X) / float64(max(1, t.r.Dx()-1)))}
	d.wake()
	return true
}

func historyTime(h *tessera.History, at int64, h24 bool) string {
	local := time.Unix(at+h.Off, 0).UTC()
	clock := tessTime(local, h24)
	if h.Hours == 168 {
		return locale.ShortWeekday(local, screenLang()) + " " + clock
	}
	return clock
}

func historyDuration(sec int) string {
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	if sec < 3600 {
		return fmt.Sprintf("%dm", sec/60)
	}
	if sec%3600 < 60 {
		return fmt.Sprintf("%dh", sec/3600)
	}
	return fmt.Sprintf("%dh %dm", sec/3600, sec%3600/60)
}

func historyValue(numbers tessera.NumberFormat, h *tessera.History, v float64) string {
	unit := h.Unit
	switch unit {
	case "", "%", "°", "°C", "°F":
	default:
		unit = " " + unit
	}
	return numbers.Label(strconv.FormatFloat(v, 'f', h.Dec, 64), unit)
}

func historyReading(t tessera.Placed, h *tessera.History, adj dashAdjusting) string {
	if adj.kind != historyCursor || adj.entity != t.Entity || h.Loading || h.TimedOut {
		for _, pair := range h.Words {
			if pair[0] == t.State {
				return pair[1]
			}
		}
		return t.Value
	}
	x := clamp01(adj.value)
	at := h.Start + int64(x*float64(h.End-h.Start))
	stamp := historyTime(h, at, t.Clock24h)
	if len(h.Values) > 0 {
		i := min(len(h.Values)-1, int(x*float64(len(h.Values))))
		if v := h.Values[i]; v != nil {
			from := h.Start + int64(i)*(h.End-h.Start)/int64(len(h.Values))
			return "Ø " + historyValue(t.Numbers, h, *v) + " · " + historyTime(h, from, t.Clock24h)
		}
	}
	for i := len(h.Seg) - 1; i >= 0; i-- {
		run := h.Seg[i]
		if run[0] > int(x*96) {
			continue
		}
		if run[1] < 0 {
			break
		}
		return h.States[run[1]].Name + " · " + historyTime(h, h.Start+int64(run[2]), t.Clock24h) + " – " + historyTime(h, h.Start+int64(run[3]), t.Clock24h) + " · " + historyDuration(run[4])
	}
	return "— · " + stamp
}

// The number slider includes its live reading. Only omit an identical
// automatic subtitle when that slider is actually present. The cursor,
// translated words and any different precision still belong in the header.
func historySubtitle(t tessera.Placed, h *tessera.History, adj dashAdjusting, zones []dashTile) string {
	text := historyReading(t, h, adj)
	if t.AutoCaption && text == t.Value && adj.entity != t.Entity {
		for _, z := range zones {
			if a := z.adjust; z.ctl == "slider" && a != nil && a.Kind == "value" && text == tessLevelLabel(t, *a, a.Value) {
				return ""
			}
		}
	}
	return text
}

func (r *paint) tessHistory(b image.Rectangle, t tessera.Placed, h *tessera.History, pal dashPal, adj dashAdjusting, key func(image.Rectangle, string, string, string, bool)) []dashTile {
	gap := max(4, min(12, r.s(9)))
	height := max(28, min(r.s(60), b.Dy()/6))
	ranges := []string{tr("ui_1_hour"), fmt.Sprintf(tr("ui_d_hours"), 24), tr("week")}
	if b.Dx() < 340 {
		ranges = []string{"1h", "24h", tr("week")}
	}
	for i, hours := range []int{1, 24, 168} {
		x := b.Min.X + i*(b.Dx()+gap)/3
		right := b.Min.X + (i+1)*(b.Dx()+gap)/3 - gap
		key(image.Rect(x, b.Max.Y-height, right, b.Max.Y), "panel-history-"+strconv.Itoa(hours), "", ranges[i], h.Hours == hours)
	}
	b.Max.Y -= height + gap
	var zones []dashTile
	if t.Level != nil && t.Level.Kind == "value" && b.Dy() > height+60 {
		a := image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+height)
		key(image.Rect(a.Min.X, a.Min.Y, a.Min.X+height, a.Max.Y), "down", "minus", "", false)
		key(image.Rect(a.Max.X-height, a.Min.Y, a.Max.X, a.Max.Y), "up", "plus", "", false)
		a.Min.X += height + gap
		a.Max.X -= height + gap
		zones = r.tessControl("slider", a, t, pal, pal.card, adj, 1)
		b.Min.Y = a.Max.Y + gap
	}
	px := max(13, min(28, r.s(22)))
	if h.Loading || h.TimedOut || len(h.Dom) == 0 && len(h.States) == 0 {
		msg := tr("ui_none")
		if h.Loading {
			msg = tr("ui_loading")
		}
		if h.TimedOut {
			msg = tr("tessera_unavailable")
		}
		r.tessLine(b, msg, px, false, pal.sub)
		return zones
	}
	plot := b
	if h.Kind == "line" {
		plot = r.tessHistoryLine(b, t, h, pal, px)
	} else {
		plot = r.tessHistoryBands(b, h, pal, px)
	}
	if !plot.Empty() {
		r.tessHistoryTimes(plot, t, h, pal, px)
		if adj.kind == historyCursor && adj.entity == t.Entity {
			x := plot.Min.X + int(clamp01(adj.value)*float64(plot.Dx()-1))
			r.fillRect(image.Rect(x, plot.Min.Y, x+1, plot.Max.Y), pal.text)
		}
		zones = append(zones, dashTile{r: plot, entity: t.Entity, tess: t.I + 1, ctl: historyCursor})
	}
	return zones
}

func (r *paint) tessHistoryTimes(plot image.Rectangle, t tessera.Placed, h *tessera.History, pal dashPal, px int) {
	width := min(plot.Dx()/3, max(52, px*4))
	line := image.Rect(plot.Max.X-width, plot.Max.Y, plot.Max.X, plot.Max.Y+max(19, px*3/2))
	r.tessLine(line, locale.Now(screenLang()), px, false, pal.sub)
	left, right := plot.Min.X, line.Min.X
	for _, at := range h.XT {
		x := plot.Min.X + int((at-h.Start)*int64(plot.Dx())/(h.End-h.Start))
		a := image.Rect(x-width/2, line.Min.Y, x+width/2, line.Max.Y)
		if a.Min.X < left || a.Max.X > right {
			continue
		}
		label := historyTime(h, at, t.Clock24h)
		if h.Hours == 168 {
			label = locale.ShortWeekday(time.Unix(at+h.Off, 0).UTC(), screenLang())
		}
		r.tessLine(a, label, px, false, pal.sub)
		left = a.Max.X + 2
	}
}

func (r *paint) tessHistoryLine(b image.Rectangle, t tessera.Placed, h *tessera.History, pal dashPal, px int) image.Rectangle {
	line := max(19, px*3/2)
	if b.Dy() >= 2*line+32 {
		for i, point := range [][]float64{h.Hi, h.Lo} {
			if len(point) != 2 {
				continue
			}
			mark, ink := "↑ ", pal.text
			if i == 1 {
				mark, ink = "↓ ", tessLegible(rainInk(), pal.bg, pal)
			}
			text := mark + historyValue(t.Numbers, h, point[0])
			if b.Dx() >= 370 {
				text += " · " + historyTime(h, int64(point[1]), t.Clock24h)
			}
			r.tessLine(image.Rect(b.Min.X+i*b.Dx()/2, b.Min.Y, b.Min.X+(i+1)*b.Dx()/2, b.Min.Y+line), text, px, true, ink)
		}
		b.Min.Y += line + 2
	}
	plot := b
	plot.Min.X += min(b.Dx()/4, px*5)
	plot.Max.Y -= line
	if plot.Dy() < 20 || len(h.Dom) != 2 || len(h.Values) != 24 {
		return image.Rectangle{}
	}
	r.roundFill(plot, 6, pal.card, pal.card)
	lo, hi := h.Dom[0], h.Dom[1]
	yAt := func(v float64) int { return plot.Max.Y - 5 - int(clamp01((v-lo)/(hi-lo))*float64(plot.Dy()-10)) }
	last := plot.Max.Y + line
	for _, tick := range h.Ticks {
		y := yAt(tick.Value)
		if last-y < line || y-line/2 < b.Min.Y-2 || y+line/2 > plot.Max.Y+2 {
			continue
		}
		r.tessLine(image.Rect(b.Min.X, y-line/2, plot.Min.X-3, y+line/2), tick.Label, px, false, pal.sub)
		r.fillRect(image.Rect(plot.Min.X, y, plot.Max.X, y+1), lerp(pal.card, pal.sub, .24))
		last = y
	}
	ink := tessLegible(pal.accent, pal.card, pal)
	var prev image.Point
	for i, v := range h.Values {
		if v == nil {
			continue
		}
		at := image.Pt(plot.Min.X+int((float64(i)+.5)*float64(plot.Dx())/24), yAt(*v))
		from := at
		if i > 0 && h.Values[i-1] != nil {
			from = prev
		}
		r.aaLine(float64(from.X), float64(from.Y), float64(at.X), float64(at.Y), float64(max(3, px/6)), ink)
		prev = at
	}
	return plot
}

func (r *paint) tessHistoryBands(b image.Rectangle, h *tessera.History, pal dashPal, px int) image.Rectangle {
	line := max(19, px*3/2)
	cols := 1
	if b.Dx() >= 480 || b.Dy() < len(h.States)*line+line+32 {
		cols = 2
	}
	rows := (len(h.States) + cols - 1) / cols
	plot := b
	plot.Max.Y = plot.Min.Y + max(24, min(b.Dy()/3, b.Dy()-rows*line-line))
	r.roundFill(plot, 4, pal.card, pal.card)
	ink := func(id int) color.RGBA {
		rgb := h.States[id].RGB
		return color.RGBA{byte(rgb >> 16), byte(rgb >> 8), byte(rgb), 255}
	}
	for i, run := range h.Seg {
		if run[1] < 0 {
			continue
		}
		end := 96
		if i+1 < len(h.Seg) {
			end = h.Seg[i+1][0]
		}
		r.fillRect(image.Rect(plot.Min.X+run[0]*plot.Dx()/96, plot.Min.Y, plot.Min.X+end*plot.Dx()/96, plot.Max.Y), ink(run[1]))
	}
	top := plot.Max.Y + line
	rowH := min(line*3, (b.Max.Y-top)/max(1, rows))
	top += max(0, (b.Max.Y-top-rowH*rows)/3)
	for i, state := range h.States {
		col, row := i%cols, i/cols
		cell := image.Rect(b.Min.X+col*b.Dx()/cols, top+row*rowH, b.Min.X+(col+1)*b.Dx()/cols, top+(row+1)*rowH)
		side := min(22, rowH/2)
		center := cell.Min.Y + rowH/2
		dot := image.Rect(cell.Min.X, center-side/2, cell.Min.X+side, center+side/2)
		r.roundFill(dot, float64(side)/2, ink(i), ink(i))
		cell.Min.X += side + 3
		name := state.Name
		if h.Active == i {
			name += " ×" + strconv.Itoa(h.Began)
		}
		stamp := historyDuration(state.Seconds)
		width := min(cell.Dx()/2, px*6)
		r.tessLine(image.Rect(cell.Max.X-width, cell.Min.Y, cell.Max.X, cell.Max.Y), stamp, px, true, pal.text)
		cell.Max.X -= width + 2
		r.tessLine(cell, name, px, false, pal.text)
	}
	return plot
}
