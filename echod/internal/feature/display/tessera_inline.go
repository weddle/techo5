//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// A layout can be a narrow eight-cell column or a single short strip on a
// large panel. Plan from the painted rectangle, not the cell count. The
// smallest dense grids keep a 24px key or a disclosure to the full controls.
const tessMinKey = 24
const tessMinModeKey = 54
const tessMore = "control-details"

type inlineRow struct {
	kind  string
	keys  []tessera.ControlKey
	count int
	lines int
}

func newInlineRow(t tessera.Placed, kind string) inlineRow {
	g := inlineRow{kind: kind, keys: t.Keys[kind], lines: 1}
	switch kind {
	case "mode":
		g.count = len(t.Modes)
	case "presets":
		g.count = len(t.Presets)
	case "playback":
		play := "play"
		if t.State == "playing" {
			play = "pause"
		}
		g.keys = []tessera.ControlKey{{ID: "prev", Icon: "skip-previous"}, {ID: "play", Icon: play, Lit: play == "pause"}, {ID: "next", Icon: "skip-next"}}
		if t.Media != nil {
			for j := range g.keys {
				g.keys[j].Disabled = !t.Media.Allows(g.keys[j].ID)
			}
		}
		g.count = len(g.keys)
	default:
		g.count = len(g.keys)
	}
	return g
}

// Tall cards can wrap a strip of keys. On a wide shallow tile, two distinct
// controls may read side by side instead of being squeezed into half the height.
func (r *paint) tessCompactKeys(box image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA, adj dashAdjusting, rows []string, now time.Time) ([]dashTile, bool) {
	if len(rows) != 0 && !t.Confirm && !t.Gone && !t.Passive && t.Face != nil && t.Face.Window != nil {
		if zones, ok := r.tessWindowTile(box, t, pal, card, adj, rows, now); ok {
			return zones, true
		}
	}
	if t.Robot != nil && t.Rows > 1 {
		if zones, ok := r.tessRobot(box, t, pal, card); ok {
			return zones, true
		}
	}
	if len(rows) == 0 {
		return nil, false
	}
	short := min(box.Dx(), box.Dy())
	pad := min(24, max(3, short/18))
	gap := min(12, max(2, short/24))
	b := box.Inset(pad)
	if b.Empty() {
		return nil, true
	}
	head, body := b, b
	side := b.Dx() >= 2*b.Dy() && b.Dx() >= 166
	if side {
		head.Max.X = head.Min.X + min(b.Dx()*2/5, b.Dx()-gap-92)
		// Leave the middle of a wide single-row tile on its body. The
		// first step, motor or transport key belongs in the right half.
		if len(rows) == 1 && t.Rows == 1 && b.Dx() >= 224 {
			switch rows[0] {
			case "stepper", "buttons", "playback", "setpoint":
				head.Max.X = head.Min.X + b.Dx()*53/100
			}
		}
		body.Min.X = head.Max.X + gap
	} else {
		body.Min.Y += max(16, min(68, b.Dy()/5)) + gap
		// A narrow thermostat can stack a mode and More below the
		// setpoint if the heading gives up at most half a gap.
		if len(rows) == 2 && rows[1] == "mode" {
			if need := 3*tessMinKey + 2*gap - body.Dy(); need > 0 && need <= gap/2 {
				body.Min.Y -= need
			}
		}
	}
	across := side && len(rows) == 2 && body.Dx() >= max(252, body.Dy()*2)
	target := min(max(46, r.s(64), short/5), max(66, r.s(88)))
	if across && body.Dy() >= 2*tessMinKey+gap {
		// A footer can make a tile just short enough to switch to
		// columns. Prefer two rows if halving the width hides a key.
		column := image.Rect(0, 0, (body.Dx()-gap)/2, min(target, body.Dy()))
		for _, kind := range rows {
			row := newInlineRow(t, kind)
			if row.count > row.fit(column) {
				across = false
				break
			}
		}
	}
	width := body.Dx()
	if across {
		width = (width - gap) / 2
	}
	maxLines := (body.Dy() + gap) / (tessMinKey + gap)
	if across {
		maxLines *= 2
	}
	groups := make([]inlineRow, 0, len(rows))
	lines := 0
	for i, kind := range rows {
		g := newInlineRow(t, kind)
		if g.count > 1 {
			key := tessMinKey
			if kind == "mode" {
				key = tessMinModeKey
			}
			cols := max(1, (width+gap)/(key+gap))
			if !side && b.Dy() >= 3*b.Dx() && body.Dy() >= 60*(g.count+len(rows)-1) {
				cols = 1
			}
			room := max(1, maxLines-lines-(len(rows)-1-i))
			if across {
				room = 1
			}
			g.lines = min(room, (g.count+cols-1)/cols)
		}
		lines += g.lines
		groups = append(groups, g)
	}
	if across {
		lines = 1
	}
	avail := (body.Dy()+gap)/lines - gap
	h := min(avail, target)
	if lines == 1 && !side {
		h = min(h, max(tessMinKey, b.Dy()*2/5))
	}
	// In a very narrow column a target chip with two keys and a strip
	// of mode names can both collapse to the same disclosure. Keep just
	// one route to the full thermostat card in that case.
	if t.Comfort != nil && t.Comfort.Stepper != nil && len(groups) == 2 && width < 2*tessMinKey+58 && groups[1].count > groups[1].lines {
		return r.tessCompactKeys(box, t, pal, card, adj, rows[:1], now)
	}
	if h < tessMinKey || width < tessMinKey {
		// At exceptional sizes keep an honest route to the card, not a
		// row of miniature controls or the wrong service under a label.
		if b.Dx() >= 62 && b.Dy() >= tessMinKey {
			head = b
			head.Max.X = b.Max.X - tessMinKey - gap
			r.tessKeyHeader(head, t, pal, card, adj, now)
			return []dashTile{r.tessDisclosure(image.Rect(b.Max.X-tessMinKey, b.Min.Y, b.Max.X, b.Max.Y), t, pal, card)}, true
		}
		r.tessKeyHeader(b, t, pal, card, adj, now)
		return nil, true
	}
	used := lines*(h+gap) - gap
	if side {
		body.Min.Y += (body.Dy() - used) / 2
	} else {
		head.Max.Y = b.Max.Y - used - gap
		// Keep the heading and controls together in long vertical strips.
		if space := head.Dy() - max(160, min(390, b.Dx()*3/2)); space > 0 {
			head.Min.Y += space / 2
			head.Max.Y -= space / 2
		}
		body.Min.Y = head.Max.Y + gap
	}
	// Numeric helpers and option steppers already show the exact value on
	// the control. Leave room for the title instead of printing it twice.
	title := t
	status, reading := tessControlReading(t, rows)
	title.Value = status
	if t.Comfort == nil && len(rows) == 1 && (rows[0] == "stepper" || rows[0] == "slider") && !t.Confirm {
		var label string
		if l := t.Level; l != nil {
			label = tessLevelLabel(t, dashboard.Adjust{Kind: l.Kind}, l.Value)
		} else if len(t.Choices) > 0 {
			_, _, label = tessChoiceStep(t)
		}
		if label == t.Value {
			title.Value = ""
		}
	}
	// A second line or a wrapped reading can miss by just a few pixels.
	// Spend at most half of each inset without moving any control.
	if !side && t.AutoCaption && !t.Confirm && !t.Gone && reading == "" &&
		(t.Lamp != nil || t.Face != nil && t.Face.Window != nil || tesseraDomain(t.Entity) == "vacuum") {
		want := 31 // two lines at the smallest label size
		if head.Dy() >= want && head.Dx() < 145 {
			want = 56 // a 16px title and two 14px status lines beside the badge
		}
		if need := want - head.Dy(); need > 0 && need <= pad/2+gap/2 {
			up := max(need-gap/2, (need+1)/2)
			head.Min.Y -= up
			head.Max.Y += need - up
		}
	}
	if !side && !t.Confirm && !t.Gone && t.Lamp != nil && head.Dx() >= 112 && head.Dy() >= 96 {
		r.tessLampHeading(head, title, pal, card, adj)
	} else if !side && len(rows) == 1 && tessRoomySummary(head, t) {
		r.tessFullSummary(head, title, pal, card)
	} else if !side && !t.Confirm && !t.Gone && t.Comfort == nil && (rows[0] == "stepper" || rows[0] == "slider") && head.Dx() >= 132 && head.Dy() >= 122 {
		r.tessFullSummary(head, title, pal, card)
	} else if reading != "" {
		r.tessMeasuredHeader(head, title, reading, pal, card)
	} else if !side && head.Dx() >= 128 && head.Dy() >= 112 && !t.Confirm && !t.Gone && t.Face != nil && t.Face.Kind == "timer" {
		// The area above the buttons can fit a separate header,
		// countdown and rail. Paint just the timer in that space.
		title.Controls = nil
		r.tessFace(head, title, pal, card, now)
	} else if t.Rows == 1 && !t.Confirm && t.Face != nil && t.Face.Window != nil {
		r.tessEntityRow(head, windowTitle(title, slices.Contains(rows, "position")), pal, card)
	} else {
		r.tessKeyHeader(head, title, pal, card, adj, now)
	}
	var zones []dashTile
	for _, g := range groups {
		lo := 0
		for j := 0; j < g.lines; j++ {
			at := image.Rect(body.Min.X, body.Min.Y, body.Min.X+width, body.Min.Y+h)
			remaining := g.lines - j
			n := (g.count - lo + remaining - 1) / remaining
			if remaining > 1 {
				n = min(n, g.fit(at))
			}
			zones = append(zones, r.tessKeyRow(at, t, pal, card, adj, g, lo, lo+n)...)
			lo += n
			if across {
				body.Min.X += width + gap
			} else {
				body.Min.Y += h + gap
			}
		}
	}
	return zones, true
}

func (r *paint) tessKeyHeader(b image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA, adj dashAdjusting, now time.Time) {
	if b.Empty() {
		return
	}
	if !t.Confirm && (t.Face == nil || t.Face.Window == nil) {
		if !t.Gone && t.Face != nil && t.Face.Kind == "timer" {
			t.Value = tessTimerCaption(t, now)
		}
		if t.Lamp != nil && !t.Gone {
			t.Value = lampWords(t, adj, b.Dx()*2/3)
		}
		// Center a full-page heading above its keys. Keep the compact
		// row beside controls and on narrow or portrait displays.
		if t.FullPage && t.Face == nil && t.Media == nil && len(t.Choices) == 0 && tesseraDomain(t.Entity) != "timer" &&
			r.w > r.h && b.Dx() >= max(320, r.w*2/3) && b.Dy() >= 180 {
			r.tessFullSummary(b, t, pal, card)
			return
		}
		r.tessEntityRow(b, t, pal, card)
		return
	}
	name, value := t.Name, t.Value
	if t.Confirm {
		value = confirmLabel(t.Entity)
		if t.ConfirmPress {
			value = tr("ui_confirm")
		}
		if b.Dy() < 34 {
			name, value = value, ""
		}
	}
	ink := pal.sub
	if t.On {
		ink = pal.active
	}
	window := !t.Confirm && !t.Gone && t.Face != nil && t.Face.Kind == "window" && t.Face.Window != nil
	icon := window || t.Icon != "" && (t.Face == nil || t.Face.Kind != "glow")
	badge := func(area image.Rectangle, px int) {
		if !window || px < 20 {
			r.tessKeyIcon(t.Icon, area, px, ink)
			return
		}
		h := min(148, px, area.Dx()-4)
		w := min(area.Dx()-4, h*5/4)
		corner := area.Min.Add(area.Max).Sub(image.Pt(w, h)).Div(2)
		r.tessWindow(image.Rectangle{Min: corner, Max: corner.Add(image.Pt(w, h))}, t, pal, card, now, adj)
	}
	if icon && b.Dy() >= 98 && b.Dy()*3 >= b.Dx() {
		area := tessBand(b, 0, 43)
		badge(area, area.Dy()*4/5)
		b.Min.Y = area.Max.Y
	} else if icon && b.Dx() >= 126 && b.Dy() >= 28 {
		w := min(85, b.Dx()/4, b.Dy())
		area := image.Rect(b.Min.X, b.Min.Y, b.Min.X+w, b.Max.Y)
		badge(area, w*3/4)
		b.Min.X += w + max(1, w/10)
	}
	namePx := min(46, max(16, b.Dx()/7))
	if value != "" && b.Dy() >= 34 {
		n := max(16, min(68, b.Dy()/2))
		mid := b.Min.Y + b.Dy()/2
		r.tessLine(image.Rect(b.Min.X, mid, b.Max.X, mid+n), value, min(38, max(14, namePx*4/5)), false, pal.text)
		b.Min.Y = mid - n
		b.Max.Y = mid
	}
	r.tessLine(b, name, namePx, true, pal.text)
}

// Size glyphs in pixels like tessLine. The body may have grown many times
// larger than its grid cell and must not be tied to the base cell's scale.
func (r *paint) tessKeyIcon(name string, b image.Rectangle, px int, ink color.RGBA) {
	maxSize := min(b.Dx(), b.Dy(), max(14, px))
	for _, n := range [...]int{104, 88, 72, 64, 56, 48, 40, 36, 32, 28, 24, 22, 20, 18, 16, 14, 12, 10} {
		if n <= maxSize {
			size := n
			if r.sNum > 0 && r.sDen > 0 {
				size = max(1, n*r.sDen/r.sNum)
			}
			r.mdiIconIn(name, b, size, ink)
			return
		}
	}
}

func (r *paint) tessDisclosure(at image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA) dashTile {
	bg := lerp(card, pal.sub, 0.22)
	r.roundFill(at, float64(min(at.Dy(), at.Dx()))/2, bg, bg)
	mark := at
	if t.Selected != "" && at.Dx() >= 72 && len(t.Modes) > 1 {
		label := t.Selected
		if tesseraDomain(t.Entity) == "climate" {
			label = climateWord(label)
		}
		mark.Min.X = at.Max.X - min(38, at.Dx()/3)
		r.tessLine(image.Rect(at.Min.X+4, at.Min.Y, mark.Min.X, at.Max.Y), label, min(24, at.Dy()/2), false, pal.text)
	}
	r.tessKeyIcon("dots-horizontal", mark, min(mark.Dx(), mark.Dy())*3/4, pal.text)
	return dashTile{r: at, tess: t.I + 1, entity: t.Entity, ctl: tessMore}
}

func tessKeyGap(at image.Rectangle, n int) int {
	gap := min(12, max(2, at.Dy()/8))
	if n > 1 {
		gap = min(gap, max(2, (at.Dx()-tessMinKey*n)/(n-1)))
	}
	return gap
}

// Equal keys normally fit. On a compact thermostat a long mode name
// (Heat/Cool) can be cut off while a short one (Off) has room to spare.
// Only redistribute when a label would hit tessLabel's ellipsis threshold.
// Preserve the minimum touch width and all the gaps between the keys.
func (r *paint) tessClimateWidths(labels []string, w, gap, px int) ([]int, int) {
	if len(labels) < 2 || w < tessMinModeKey {
		return nil, px
	}
	floor := max(12, min(16, px*2/3)) &^ 1
	face := r.textFacePx(false, floor)
	room := w - 2*min(gap, w/8)
	fits := true
	for _, label := range labels {
		if r.width(face, label) > room {
			fits = false
			break
		}
	}
	if fits {
		return nil, px
	}
	widths := make([]int, len(labels))
	for _, size := range [...]int{28, 24, 22, 20, 18, 16, 14, 12} {
		if size > max(12, px) {
			continue
		}
		face := r.textFacePx(false, size)
		if face == nil {
			continue
		}
		spare := len(labels) * w
		for i, label := range labels {
			widths[i] = max(tessMinModeKey, r.width(face, label)+2*min(6, gap))
			spare -= widths[i]
		}
		if spare < 0 {
			continue
		}
		for i := range widths {
			extra := spare / (len(widths) - i)
			widths[i] += extra
			spare -= extra
		}
		return widths, size
	}
	return nil, px
}

func (g inlineRow) fit(at image.Rectangle) int {
	target := tessMinKey
	if g.kind == "mode" {
		target = tessMinModeKey
	}
	gap := tessKeyGap(at, g.count)
	return max(1, (at.Dx()+gap)/(target+gap))
}

func (r *paint) tessKeyRow(at image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA, adj dashAdjusting, g inlineRow, lo, hi int) []dashTile {
	gap := tessKeyGap(at, g.count)
	fit := g.fit(at)
	var more []dashTile
	if hi-lo > fit || (g.kind == "setpoint" || g.kind == "stepper") && at.Dx() < 74 {
		// A limited mode row must not silently select the first mode.
		// The final key always opens the complete local card.
		size := min(at.Dy(), (at.Dx()-gap*(fit-1))/fit)
		if fit == 1 || hi == lo {
			size = at.Dx()
		}
		button := image.Rect(at.Max.X-size, at.Min.Y, at.Max.X, at.Max.Y)
		more = []dashTile{r.tessDisclosure(button, t, pal, card)}
		at.Max.X = button.Min.X - gap
		if at.Empty() {
			return more
		}
		hi = lo + fit - 1
	}
	switch g.kind {
	case "mode":
		t.Modes = t.Modes[lo:hi]
	case "presets":
		t.Presets = t.Presets[lo:hi]
	default:
		if len(g.keys) > 0 {
			t.Keys = map[string][]tessera.ControlKey{g.kind: g.keys[lo:hi]}
		}
	}
	scale := float64(at.Dy()) / float64(max(1, r.s(52)))
	return append(r.tessControl(g.kind, at, t, pal, card, adj, scale), more...)
}

// Wrap a long option before shrinking it to a single line. Measure the
// selected weight as well as the regular one, including the check's inset.
func (r *paint) tessOptionText(b image.Rectangle, label string, maxPx int, bold bool, ink color.RGBA) {
	if b.Empty() || label == "" {
		return
	}
	if len(label) <= 16 && !strings.Contains(label, " ") {
		// tessLine normally truncates at 16px. A complete numeric value
		// or short mode name at 12–14px is preferable on a narrow key.
		if r.width(r.textFacePx(bold, 16), label) > b.Dx() {
			maxPx = min(maxPx, 14)
		}
		r.tessLine(b, label, maxPx, bold, ink)
		return
	}
	for _, px := range [...]int{52, 46, 40, 36, 32, 28, 24, 22, 20, 18, 16, 14, 12} {
		if px > maxPx || px > b.Dy() {
			continue
		}
		face := r.textFacePx(bold, px)
		if face == nil {
			continue
		}
		m := face.Metrics()
		height := m.Ascent.Ceil() + m.Descent.Ceil()
		if height > b.Dy() {
			continue
		}
		if r.width(face, label) <= b.Dx() {
			r.tessLine(b, label, px, bold, ink)
			return
		}
		if 2*height > b.Dy() {
			continue
		}
		lines := r.tessLabelLines(face, label, b.Dx(), 2, false, 0)
		if len(lines) < 2 || px > 14 && strings.HasSuffix(lines[1], "…") {
			continue
		}
		y := b.Min.Y + (b.Dy()-2*height)/2
		for _, line := range lines {
			r.tessLine(image.Rect(b.Min.X, y, b.Max.X, y+height), line, px, bold, ink)
			y += height
		}
		return
	}
	r.tessLine(b, label, maxPx, bold, ink)
}

// Separate the report from its target only on automatic captions.
// A custom second line, Watch or confirmation owns all of its words.
func tessControlReading(t tessera.Placed, rows []string) (status, reading string) {
	if !t.AutoCaption || t.Confirm || t.Gone || t.Passive {
		return t.Value, ""
	}
	if t.Fan != nil && slices.Contains(rows, "speed") {
		if !t.On {
			return "", ""
		}
		return fanWord(t.State), ""
	}
	f := t.Comfort
	if f == nil {
		return t.Value, ""
	}
	status = comfortModeWord(t.State)
	if tesseraDomain(t.Entity) == "humidifier" {
		if f.Humidity != nil {
			reading = t.Numbers.Label(comfortNumber(*f.Humidity), "%")
		}
		return status, reading
	}
	if f.Current != nil {
		unit := "°"
		if f.Unit == "°F" || f.Unit == "°C" {
			unit = f.Unit
		}
		reading = t.Numbers.Label(comfortNumber(*f.Current), unit)
	}
	// With mode keys alone the target still belongs in the heading.
	// With a range stepper the selected endpoint has its own key.
	if t.State != "off" {
		if step := f.Stepper; step != nil && slices.Contains(rows, "setpoint") {
			mode, other := "cool", step.High.Value
			if step.Cooling {
				mode, other = "heat", step.Low.Value
			}
			status = climateWord(mode) + " " + t.Numbers.Label(comfortNumber(other), "°")
		} else if f.Low != nil && f.High != nil {
			status += " · " + t.Numbers.Label(comfortNumber(f.Low.Value), "") + "–" + t.Numbers.Label(comfortNumber(f.High.Value), "°")
		} else if !slices.Contains(rows, "setpoint") {
			if t.Level == nil {
				return t.Value, ""
			}
			status += " · " + t.Numbers.Label(comfortNumber(t.Level.Value), "°")
		}
	}
	return status, reading
}

// A two-line name can take the last line next to the badge. Give an
// overflowing target the full width below the name when there's room
// for both that caption and the current reading.
func (r *paint) tessTargetHeading(b, top image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA) int {
	if b.Dx() < 100 || b.Dx() >= 145 || t.Name == "" || t.Value == "" {
		return 0
	}
	room := b.Dx() - 4
	if t.Icon != "" && top.Dy() < 68 {
		room -= 36 // the badge and its gap
		if top.Dy() < 56 && r.width(r.textFacePx(false, 12), t.Value) <= b.Dx()-b.Dx()/4-8 {
			return 0 // already fits the compact heading
		}
	}
	title, sub := r.textFacePx(true, 16), r.textFacePx(false, 14)
	width := r.width(sub, t.Value)
	if title == nil || sub == nil || width <= room {
		return 0
	}
	m := sub.Metrics()
	height := m.Ascent.Ceil() + m.Descent.Ceil() + 1
	if width > b.Dx()-4 {
		height *= 2
	}
	// Leave two title lines and at least one line for the reading.
	m = title.Metrics()
	name := max(2*(m.Ascent.Ceil()+m.Descent.Ceil()+1), top.Dy()-height)
	if b.Dy()-name-height < 24 {
		return 0
	}
	status := t.Value
	t.Value = ""
	top.Max.Y = top.Min.Y + name
	r.tessEntityRow(top, t, pal, card)
	top.Min.Y, top.Max.Y = top.Max.Y, top.Max.Y+height
	top.Min.X += 2
	top.Max.X -= 2
	r.tessOptionText(top, status, 14, false, pal.sub)
	return name + height
}

func (r *paint) tessMeasuredHeader(b image.Rectangle, t tessera.Placed, reading string, pal dashPal, card color.RGBA) {
	now := climateWord("now")
	if b.Dy() < 84 && b.Dy() >= 31 && b.Dx() >= 178 {
		current := b
		current.Min.X = b.Max.X - min(134, b.Dx()*2/5)
		b.Max.X = current.Min.X - 2
		r.tessEntityRow(b, t, pal, card)
		r.tessLine(tessBand(current, 0, 46), now, min(22, b.Dy()/3), false, pal.sub)
		r.tessLine(tessBand(current, 46, 100), reading, min(32, b.Dy()*2/5), true, pal.text)
		return
	}
	top := b
	top.Max.Y = b.Min.Y + min(140, max(38, b.Dy()*38/100))
	// A short heading can fit two 14px title lines and one 12px
	// status above a full-width reading. Keep the usual larger type
	// if the value already fits beside the 30px badge, gap and insets.
	const compactHeight = 51
	compact := b.Dx() >= 100 && b.Dx() < 145 && b.Dy() >= compactHeight+25 && top.Dy() < 56
	if compact {
		if b.Dy() < 84 {
			compact = r.width(r.textFacePx(true, 14), now+" "+reading) <= b.Dx()
		} else {
			compact = t.Icon != "" && r.width(r.textFacePx(false, 14), t.Value) > b.Dx()-40
		}
	}
	if !compact && (b.Dy() < 84 || b.Dx() < 100) {
		if b.Dy() >= 32 {
			// A narrow column needs the full second line for the reading.
			// Keep the power word when the appliance is off.
			caption := now + " " + reading
			if t.State == "off" {
				caption = t.Value + " · " + reading
			}
			r.tessLine(tessBand(b, 0, 48), t.Name, min(22, b.Dy()/3), true, pal.text)
			r.tessOptionText(tessBand(b, 48, 100), caption, min(24, b.Dy()/3), true, pal.text)
		} else {
			r.tessEntityRow(b, t, pal, card)
		}
		return
	}
	target := r.tessTargetHeading(b, top, t, pal, card)
	if target != 0 {
		top.Max.Y = top.Min.Y + target
	} else if compact {
		top.Max.Y = top.Min.Y + max(compactHeight, top.Dy())
		r.tessEntityWords(r.tessHeadingBadge(top, t, pal), t, 14, false, pal.text, pal.sub)
	} else {
		r.tessHeadingRow(top, t, pal, card, true)
	}
	b.Min.Y = top.Max.Y
	if b.Dy() < 75 && (target == 0 || b.Dy() < 40) {
		caption := now + " " + reading
		px := min(36, b.Dy()*3/5)
		if r.width(r.textFacePx(true, 16), caption) > b.Dx() {
			px = min(px, 14) // keep the unit on a long decimal reading
		}
		r.tessLine(b, caption, px, true, pal.text)
		return
	}
	height := min(180, b.Dy())
	y := b.Min.Y + (b.Dy()-height)/2
	label := min(42, max(18, height/4))
	r.tessLine(image.Rect(b.Min.X, y, b.Max.X, y+label), now, label*3/4, false, pal.sub)
	r.tessLine(image.Rect(b.Min.X, y+label, b.Max.X, y+height), reading, min(104, height*3/5), true, pal.text)
}

// A colored choice can fall between a light theme's two ink colors.
// Preserve the swatch, falling back to black or white for small labels.
func tessChoiceInk(bg color.RGBA, pal dashPal) color.RGBA {
	for _, ink := range [...]color.RGBA{pal.bg, pal.text, rgb(0xffffff)} {
		if colorContrast(ink, bg) >= 4.5 {
			return ink
		}
	}
	return rgb(0)
}

// Every offered mode keeps its caption and service identity, including
// Off. Add a symbol only if there is still room for the entire label.
func (r *paint) tessModeKey(b image.Rectangle, mode, label string, pad, px int, t tessera.Placed, pal dashPal, card color.RGBA) {
	icon, shade := comfortMode(mode)
	if mode == "off" {
		icon, shade = "power", "gray"
	}
	selected := mode == t.Selected
	bg, ink := lerp(card, pal.sub, .16), pal.text
	if selected {
		bg = pal.accent
		if c, ok := swatches[shade]; ok {
			bg = tessLegible(c, card, pal)
		}
		if c, ok := swatches[t.Background]; ok {
			bg = tessLegible(c, card, pal)
		}
		ink = tessChoiceInk(bg, pal)
	}
	r.roundFill(b, float64(min(b.Dx(), b.Dy()))/2, bg, bg)
	b.Min.X += pad
	b.Max.X -= pad
	if icon != "" && b.Dy() >= 30 {
		side := min(48, b.Dy()/2)
		gap := max(4, side/4)
		width := r.width(r.textFacePx(false, max(12, px)), label)
		if pad := (b.Dx() - side - gap - width) / 2; pad >= 2 {
			b.Min.X += pad
			mark := b
			mark.Max.X = mark.Min.X + side
			r.tessKeyIcon(icon, mark, side, ink)
			b.Min.X = mark.Max.X + gap
			b.Max.X -= pad - 1
		}
	}
	r.tessOptionText(b, label, px, false, ink)
}
