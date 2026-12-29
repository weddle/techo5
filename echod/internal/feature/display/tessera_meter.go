//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Place the two numbers under their ticks. Inset the scale symmetrically
// so its midpoint stays in the middle, even for limits of different widths.
// Omit both numbers if they cannot fit without truncation.
func (r *paint) tessTapeScale(b, plain image.Rectangle, t tessera.Placed, ink color.RGBA) image.Rectangle {
	m := t.Face.Meter
	low := t.Numbers.Label(strconv.FormatFloat(m.Min, 'f', -1, 64), "")
	high := t.Numbers.Label(strconv.FormatFloat(m.Max, 'f', -1, 64), "")
	if b.Dy() < 45 || b.Dy() < 60 && b.Dx() < 152 {
		return plain
	}
	labels := tessBand(b, 84, 100)
	labels.Min.Y = min(labels.Min.Y, labels.Max.Y-16)
	limit := min(labels.Dy(), max(12, b.Dy()/11))
	for _, px := range [...]int{40, 36, 32, 28, 24, 22, 20, 18, 16, 14, 12} {
		if px > limit {
			continue
		}
		face := r.textFacePx(false, px)
		if face == nil {
			continue
		}
		fm := face.Metrics()
		height := fm.Ascent.Ceil() + fm.Descent.Ceil()
		left, right := r.width(face, low), r.width(face, high)
		if height > labels.Dy() || max(left, right) > labels.Dx()/3 {
			continue
		}
		track := tessBand(b, 68, 83)
		track.Max.Y = min(track.Max.Y, labels.Min.Y-2)
		track.Min.Y = min(track.Min.Y, track.Max.Y-10)
		margin := (max(left, right) + 1) / 2
		track.Min.X += margin
		track.Max.X -= margin
		y := labels.Min.Y + (labels.Dy()-height)/2 + fm.Ascent.Ceil()
		r.text(face, low, track.Min.X-left/2, y, ink)
		r.text(face, high, track.Max.X-right/2, y, ink)
		return track
	}
	return plain
}

func (r *paint) tessMeter(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	m := t.Face.Meter
	frac := tessFrac(m.Value, m.Min, m.Max)
	// The manager omits the usual green, orange and red segments.
	// A single segment follows the sensor. The ruler defaults to orange.
	base := tessSignal(t, p, card)
	if swatch, ok := swatches[t.Background]; ok {
		base = swatch
	}
	if t.Face.Style == "tape" {
		base = rgb(0xff9800)
	}
	ink := func(value float64) color.RGBA {
		index := 0
		for _, limit := range m.Limits {
			if value >= limit {
				index++
			}
		}
		c := base
		if index < len(m.Colors) {
			c = m.Colors[index]
		} else if len(m.Limits) > 0 {
			switch index {
			case 0:
				c = rgb(0x4caf50)
			case len(m.Limits):
				c = rgb(0xf44336)
			default:
				c = rgb(0xff9800)
			}
		}
		return tessLegible(c, card, p)
	}
	switch t.Face.Style {
	case "bar":
		r.tessMeterBar(b, t, p, card, ink, frac)
	case "tape":
		r.tessMeterTape(b, t, p, ink(m.Value), frac)
	default:
		r.tessMeterRing(b, t, p, card, ink(m.Value), frac)
	}
}

// Each cell takes the color at its own position, even when unlit.
// Leave a full gap between cells as the bar grows to fill a page.
func (r *paint) tessMeterBar(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, ink func(float64) color.RGBA, frac float64) {
	m := t.Face.Meter
	words := b
	vertical := b.Dy() > b.Dx()*5/4
	gap := max(2, min(12, min(b.Dx(), b.Dy())/26))
	if vertical {
		b.Min.X += b.Dx() * 7 / 10
		words.Max.X = b.Min.X - gap
	}
	words.Max.Y = words.Min.Y + min(140, max(32, min(words.Dx()/2, b.Dy()*11/20)))
	r.tessMeterWords(words, t, p, false)
	length := b.Dy()
	if !vertical {
		b.Min.Y = words.Max.Y + gap
		length = b.Dx()
	}
	if b.Empty() {
		return
	}
	n := min(60, max(6, length/9))
	space := max(1, length/n/4)
	for i := 0; i < n; i++ {
		f := (float64(i) + .5) / float64(n)
		c := ink(m.Min + (m.Max-m.Min)*f)
		if f > frac {
			c = lerp(card, c, .23)
		}
		lo, hi := (length+space)*i/n, (length+space)*(i+1)/n-space
		cell := b
		if vertical {
			cell.Min.Y, cell.Max.Y = b.Max.Y-hi, b.Max.Y-lo
		} else {
			cell.Min.X, cell.Max.X = b.Min.X+lo, b.Min.X+hi
		}
		r.fillRect(cell, c)
	}
}

func (r *paint) tessMeterTape(b image.Rectangle, t tessera.Placed, p dashPal, c color.RGBA, frac float64) {
	title := b
	title.Max.Y = title.Min.Y + min(50, max(16, b.Dy()/6))
	titlePx := min(32, max(12, min(b.Dx(), b.Dy())/10))
	// Keep the reading and ruler together on a standing card.
	pad := max(0, (b.Dy()-max(180, b.Dx()))/2)
	b.Min.Y += pad
	b.Max.Y -= pad
	track := tessBand(b, 68, 83)
	width := float64(min(6, max(3, b.Dy()/85)))
	inset := int(width/2) + 1
	track.Min.X += inset
	track.Max.X -= inset
	if !strings.HasSuffix(t.Value, "%") {
		track = r.tessTapeScale(b, track, t, p.sub)
	}
	value := b
	value.Min.Y = max(title.Max.Y, b.Min.Y)
	value.Max.Y = track.Min.Y
	// A shallow strip still fits both endpoints. Share one row
	// above them instead of sacrificing the reading or its name.
	if value.Dy() < 16 && b.Dx() >= 152 {
		title.Max.X = b.Min.X + b.Dx()/2
		title.Max.Y = value.Max.Y
		value.Min.X = title.Max.X + 2
		value.Min.Y = b.Min.Y
	}
	value.Min.Y = max(value.Min.Y, value.Max.Y-210)
	r.tessLabel(title, strings.ToUpper(t.Name), titlePx, false, p.sub, false)
	r.tessMeterValue(value, t, p, true)
	n := 5 * max(2, min(10, track.Dx()/65))
	for i := 0; i <= n; i++ {
		x := float64(track.Min.X + track.Dx()*i/n)
		h := min(24, track.Dy()*2/5)
		if i%5 == 0 {
			h = min(45, track.Dy()*3/4)
		}
		r.aaLine(x, float64(track.Max.Y-h), x, float64(track.Max.Y), 1.5, p.sub)
	}
	x := float64(track.Min.X) + frac*float64(track.Dx())
	r.aaLine(x, float64(max(track.Min.Y, track.Max.Y-75)), x, float64(track.Max.Y), width, c)
}

// Keep the sender's sign, precision, decimal grouping and unit spacing.
// A smaller unit shares the number's baseline, so the reading can grow
// without giving the suffix equal weight on a narrow card.
func (r *paint) tessMeterValue(b image.Rectangle, t tessera.Placed, p dashPal, center bool) {
	value := t.Numbers.Label(t.State, "")
	unit, ok := strings.CutPrefix(t.Value, value)
	if !ok || value == "" {
		value, unit = t.Value, ""
	}
	for _, px := range [...]int{128, 104, 88, 72, 60, 52, 46, 40, 36, 32, 28, 24, 22, 20, 18, 16, 14, 12} {
		if px > b.Dy() {
			continue
		}
		digits := r.textFacePx(true, px)
		if digits == nil {
			continue
		}
		m := digits.Metrics()
		h := m.Ascent.Ceil() + m.Descent.Ceil()
		if h > b.Dy() {
			continue
		}
		suffix := r.textFacePx(false, max(12, px/2))
		if suffix == nil {
			continue
		}
		n := r.width(digits, value)
		w := n + r.width(suffix, unit)
		if w > b.Dx() {
			continue
		}
		x := b.Min.X
		if center {
			x += (b.Dx() - w) / 2
		}
		y := b.Min.Y + (b.Dy()-h)/2 + m.Ascent.Ceil()
		r.text(digits, value, x, y, p.text)
		if unit != "" {
			r.text(suffix, unit, x+n, y, p.sub)
		}
		return
	}
	r.tessLabel(b, t.Value, 12, true, p.text, center)
}

// Value first, name second. Keep the two lines close even on a full page.
func (r *paint) tessMeterWords(b image.Rectangle, t tessera.Placed, p dashPal, center bool) {
	name := b
	name.Min.Y = name.Max.Y - min(50, max(16, b.Dy()/3))
	if b.Dy() < 32 || t.Name == "" {
		name.Min.Y = name.Max.Y
	}
	b.Max.Y = name.Min.Y
	r.tessMeterValue(b, t, p, center)
	r.tessLabel(name, t.Name, 40, false, p.sub, center)
}

// Isolated samples cannot form a line. Keep the original positions of
// any gaps when passing the whole series to historyLine.
func tessMeterTrace(points []float64) bool {
	lo, hi := math.Inf(1), math.Inf(-1)
	pair := false
	for i, v := range points {
		if math.IsNaN(v) {
			continue
		}
		lo, hi = min(lo, v), max(hi, v)
		pair = pair || i > 0 && !math.IsNaN(points[i-1])
	}
	// A bad report must not overflow historyLine's range calculation,
	// including the one-unit padding it adds to a flat series.
	return pair && !math.IsInf(hi-lo, 0) && (hi > lo || hi+1 > lo-1)
}

func (r *paint) tessMeterRing(b image.Rectangle, t tessera.Placed, p dashPal, card, c color.RGBA, frac float64) {
	if b.Dx() >= 360 && b.Dx() > b.Dy() && tessMeterTrace(t.Graph) {
		trace := b
		trace.Min.X += b.Dx() / 2
		b.Max.X = trace.Min.X - min(16, b.Dx()/50)
		r.historyLine(trace, t.Graph, c)
	}
	// A low card has room beside the dial. In portrait, put the reading
	// just under the open ends, centering the assembly as one unit.
	words := b
	beside := b.Dx()*4 >= b.Dy()*5 && b.Dx() >= 110
	var dim int
	if beside {
		dim = min(b.Dy()*6/5, b.Dx()*9/20)
		words.Min.X += dim + max(2, dim/24)
		pad := max(0, (words.Dy()-min(140, max(40, words.Dx()/2)))/2)
		words.Min.Y += pad
		words.Max.Y -= pad
	} else {
		if b.Dy() < 46 {
			r.tessMeterWords(b, t, p, true)
			return
		}
		h := min(140, max(36, min(b.Dy()*2/5, b.Dx()*2/5)))
		dim = min(b.Dx(), (b.Dy()-h)*5/4)
		x := (b.Dx() - dim) / 2
		b.Min.X += x
		b.Min.Y += max(0, (b.Dy()-dim*4/5-h)/2)
		words.Min.Y = b.Min.Y + dim*4/5
		words.Max.Y = min(words.Max.Y, words.Min.Y+h)
	}
	cx, cy := float64(b.Min.X+dim/2), float64(b.Min.Y+dim/2)
	if beside {
		cy = float64(b.Min.Y+b.Dy()/2) + float64(dim)*.1
	}
	radius, stroke := float64(dim)*.45, float64(dim)*.075
	const start, sweep = 5 * math.Pi / 6, 4 * math.Pi / 3
	arc := func(f float64, ink color.RGBA) {
		end := start + sweep*f
		r.aaRing(cx, cy, radius, stroke, start, end, ink)
		for _, a := range []float64{start, end} {
			r.aaDisc(cx+radius*math.Cos(a), cy+radius*math.Sin(a), stroke/2, ink)
		}
	}
	arc(1, lerp(card, p.sub, .25))
	if frac > 0 {
		arc(frac, c)
	}
	if t.Icon != "" {
		radius := dim / 5
		badge := image.Rect(int(cx)-radius, int(cy)-radius, int(cx)+radius, int(cy)+radius)
		tint := lerp(card, c, .25)
		r.aaDisc(cx, cy, float64(radius), tint)
		r.tessKeyIcon(t.Icon, badge, radius*5/4, tessLegible(c, tint, p))
	}
	r.tessMeterWords(words, t, p, !beside)
}
