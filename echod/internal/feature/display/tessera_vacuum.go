//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strconv"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func (d *Display) tessRobotSheet(t *dashTile) {
	if d.tessSheet(t) {
		ids := tessera.TakeVacuumRooms(t.tess-1, t.entity, t.tessRev)
		if len(ids) > 0 {
			d.editVacuum(t.entity, func(v *vacuumSheet) { v.picks = ids })
			d.wake()
		}
	}
}

// Start and Pause share the main accent with the larger robot faces.
// A room or settings shortcut only opens a picker. Add a caption when
// it fits beside the glyph without changing the key's touch rectangle.
func (r *paint) robotButton(b image.Rectangle, k tessera.ControlKey, pal dashPal, card color.RGBA) {
	bg, ink := lerp(card, pal.sub, .16), pal.text
	if k.Lit || k.ID == "start" {
		bg, ink = pal.accent, pal.bg
	}
	side := min(b.Dx(), b.Dy())
	r.roundFill(b, float64(side)/2, bg, bg)
	label := k.ID
	switch label {
	case "vacuum-rooms":
		label = "rooms"
	case "vacuum-routines":
		label = "options"
	case "start", "pause", "stop", "dock":
	default:
		label = ""
	}
	if label != "" && b.Dx() >= 96 && b.Dy() >= 42 {
		word := vacuumWord(label)
		icon, gap := min(40, side/2), max(4, side/14)
		for _, px := range [...]int{24, 22, 20, 18, 16} {
			if px > side/3 {
				continue
			}
			width := r.width(r.textFacePx(true, px), word)
			pad := (b.Dx() - icon - gap - width) / 2
			if pad < side/6 {
				continue
			}
			mark := b
			mark.Min.X += pad
			mark.Max.X = mark.Min.X + icon
			r.tessKeyIcon(k.Icon, mark, icon, ink)
			b.Min.X = mark.Max.X + gap
			r.tessLabel(b, word, px, true, ink, false)
			return
		}
	}
	r.tessKeyIcon(k.Icon, b, side*3/5, ink)
}

const robotRoomWidth = 74

// A large tile keeps its transport keys and status in a fixed footer. The
// upper area is entirely for the map, room choices or routines.
func (r *paint) tessRobot(box image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA) ([]dashTile, bool) {
	v := t.Robot
	short := min(box.Dx(), box.Dy())
	gap := max(3, min(12, short/35))
	b := box.Inset(min(18, max(4, short/25)))
	h := min(max(38, min(92, short/6)), b.Dy()/3)
	if h < 32 || b.Dx() < 92 {
		return nil, false
	}
	foot, hero := b, b
	foot.Min.Y = b.Max.Y - h
	hero.Max.Y = foot.Min.Y - 2*gap
	var zones []dashTile
	zone := func(at image.Rectangle, id string) {
		zones = append(zones, dashTile{r: at, tess: t.I + 1, entity: t.Entity, ctl: id})
	}
	// Keep the transport controls together at the right. Shortcuts to
	// overflow lists open the full picker without starting a run.
	keys := slices.DeleteFunc(slices.Clone(t.Keys["buttons"]), func(k tessera.ControlKey) bool {
		return k.ID == "vacuum-rooms" && (v.Kind != "map" || b.Dx() < 210) || k.ID == "vacuum-routines" && len(t.VacuumSettings) == 0 && v.Kind == "routines"
	})
	if len(keys) > 0 {
		// A portrait cell can be barely a hundred pixels wide. Put the
		// keys below the report when a single row would evict the map
		// or leave too little room for the name and battery.
		side := min(h, (b.Dx()-max(92, b.Dx()/3))/len(keys)-gap)
		strip := foot
		if side < tessMinKey {
			side = min(h, (b.Dx()+gap)/len(keys)-gap)
			if side < tessMinKey || hero.Dy()-side-gap < 72 {
				return nil, false
			}
			strip.Min.Y = strip.Max.Y - side
			strip.Max.X -= (b.Dx() - len(keys)*(side+gap) + gap) / 2
			foot = foot.Sub(image.Pt(0, side+gap))
			hero.Max.Y = foot.Min.Y - 2*gap
		} else {
			foot.Max.X -= len(keys) * (side + gap)
		}
		for _, k := range keys {
			x := strip.Max.X - side
			y := strip.Min.Y + (strip.Dy()-side)/2
			at := image.Rect(x, y, x+side, y+side)
			bg, ink := lerp(card, pal.sub, 0.18), pal.text
			if k.Lit || k.ID == "start" {
				bg, ink = pal.accent, pal.bg
			}
			bg = r.pressTinted(r.press.on && r.press.at.In(at), bg, ink)
			r.roundFill(at, float64(side)/2, bg, bg)
			if len(v.Picked) > 0 && strings.HasPrefix(k.ID, "vacuum-clean:") {
				count := at
				if side >= 39 {
					r.tessKeyIcon("play", tessBand(at, 0, 48), side/2, ink)
					count = tessBand(at, 45, 95)
				}
				r.tessLine(count, strconv.Itoa(len(v.Picked)), min(24, side/2), true, ink)
			} else {
				r.tessKeyIcon(k.Icon, at, min(46, side*3/5), ink)
			}
			zone(at, k.ID)
			strip.Max.X = x - gap
		}
	}

	if v.Progress >= 0 {
		at := image.Rect(b.Min.X, hero.Max.Y+gap/2, b.Max.X, hero.Max.Y+gap)
		fill := at
		fill.Max.X = fill.Min.X + fill.Dx()*v.Progress/100
		r.roundFill(at, 1, pal.sub, pal.sub)
		if !fill.Empty() {
			r.roundFill(fill, 1, pal.accent, pal.accent)
		}
	}
	if foot.Dx() > h+122 {
		icon := t.Icon
		if icon == "" {
			icon = "robot-vacuum"
		}
		if v.Charging {
			icon = "battery-charging"
		}
		ink := pal.sub
		if t.State == "error" {
			ink = tessLegible(swatches["red"], card, pal)
		} else if t.On || t.State == "returning" {
			ink = tessLegible(swatches["mint"], card, pal)
		}
		badge := image.Rect(foot.Min.X, foot.Min.Y, foot.Min.X+h, foot.Max.Y)
		base := lerp(card, ink, .18)
		r.roundFill(badge, float64(h)/2, base, base)
		r.tessKeyIcon(icon, badge, h*3/5, ink)
		foot.Min.X += h + gap
	}
	title := t.Name
	if v.Battery >= 0 {
		title += " · " + t.Numbers.Percent(v.Battery)
	}
	line := vacuumWord(t.State)
	if v.Error != "" {
		line = v.Error
	} else if t.ConfirmPress {
		line = t.Value
	} else if n := len(v.Picked); n > 0 {
		line = vacuumWord("rooms") + " · " + strconv.Itoa(n)
	} else {
		if v.Progress >= 0 {
			line += " " + t.Numbers.Percent(v.Progress)
		}
		if v.Room != "" {
			line += " · " + v.Room
		}
		if v.Area != "" && foot.Dx() >= max(196, r.s(170)) {
			line += " · " + v.Area
		}
	}
	ink := pal.sub
	if v.Error != "" || t.State == "error" || t.ConfirmPress {
		ink = tessLegible(swatches["red"], card, pal)
	}
	r.tessLabel(tessBand(foot, 0, 52), title, min(30, h*2/5), true, pal.text, false)
	r.tessLabel(tessBand(foot, 52, 100), line, min(24, h/3), false, ink, false)

	items := hero
	if v.Kind == "map" || v.Kind == "map_rooms" {
		picture := hero
		if v.Kind == "map_rooms" && len(v.Rooms) > 0 {
			if hero.Dx()*5 >= hero.Dy()*8 {
				picture.Max.X = hero.Min.X + hero.Dx()/2 - gap/2
				items.Min.X = picture.Max.X + gap
			} else {
				items.Min.Y = hero.Min.Y + hero.Dy()*3/5
				// Two short text rows can preserve the room names when
				// two icon columns would leave just an overflow count.
				if len(v.Rooms) > 1 && hero.Dx() < 2*robotRoomWidth+gap && hero.Dy() >= 3*tessMinKey+2*gap {
					items.Min.Y = min(items.Min.Y, hero.Max.Y-2*tessMinKey-gap)
				}
				picture.Max.Y = items.Min.Y - gap
			}
		} else {
			items = image.Rectangle{}
		}
		e, m := tessera.RobotMap(t)
		if still := tessCovers.frame(e, m, picture.Size()); still != nil {
			draw.Draw(r.dst, picture, still, image.Point{}, draw.Over)
		} else {
			r.tessKeyIcon("map-outline", picture, min(80, min(picture.Dx(), picture.Dy())/2), pal.sub)
		}
		zone(picture, "vacuum-rooms")
	}
	if !items.Empty() {
		r.tessRobotChoices(items, t, pal, card, zone)
	}
	return zones, true
}

func (r *paint) tessRobotChoices(b image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA, zone func(image.Rectangle, string)) {
	v := t.Robot
	routines := v.Kind == "routines"
	n, more := len(v.Rooms), "vacuum-rooms"
	if routines {
		n, more = len(t.Choices), "vacuum-routines"
	}
	if n == 0 {
		icon := "floor-plan"
		if routines {
			icon = "lock-outline"
		}
		r.tessKeyIcon(icon, b, min(74, min(b.Dx(), b.Dy())/2), pal.sub)
		if !routines {
			zone(b, more)
		}
		return
	}
	gap := max(3, min(12, min(b.Dx(), b.Dy())/24))
	// Preserve a clear tap outside each visible choice for the main card.
	// A routine list grows down first. The room grid grows across first.
	minW, minH, maxW, maxH := robotRoomWidth, 53, 196, 158
	if routines {
		minW, minH, maxW, maxH = 170, 40, 474, 86
	} else if v.Kind == "map_rooms" && b.Dx() < 2*minW+gap && b.Dy() < 2*minH+gap {
		minH = tessMinKey
	}
	cols := min(n, 5, max(1, (b.Dx()+gap)/(minW+gap)))
	rows := min(6, max(1, (b.Dy()+gap)/(minH+gap)))
	if routines && b.Dx() < 4*b.Dy() {
		cols = min(cols, (n+rows-1)/rows)
	}
	rows = min(rows, (n+cols-1)/cols)
	cap := cols * rows
	cw, ch := min(maxW, (b.Dx()+gap)/cols-gap), min(maxH, (b.Dy()+gap)/rows-gap)
	if min(cw, ch) < tessMinKey {
		// On a very shallow face, leave the body touch to the room sheet.
		if b.Dx() >= tessMinKey && b.Dy() >= tessMinKey {
			zone(b, more)
		}
		return
	}
	for i := 0; i < min(cap, n); i++ {
		lastRow := min(cols, n-i/cols*cols)
		x := b.Min.X + (b.Dx()+gap-lastRow*(cw+gap))/2 + i%cols*(cw+gap)
		y := b.Min.Y + (b.Dy()+gap-rows*(ch+gap))/2 + i/cols*(ch+gap)
		at := image.Rect(x, y, x+cw, y+ch)
		if i == cap-1 && n > cap {
			if ch > 86 {
				at.Min.Y += (ch - 86) / 2
				at.Max.Y = at.Min.Y + 86
			}
			r.robotOption(at, "+"+strconv.Itoa(n-i), "", false, pal, card)
			zone(at, more)
		} else if routines {
			choice := t.Choices[i]
			selected := t.ConfirmPress && t.Selected == choice.Value
			r.robotOption(at, choice.Label, "play-circle-outline", selected, pal, card)
			zone(at, "vacuum-routine:"+choice.Value)
		} else {
			room := v.Rooms[i]
			key := room.Key
			if key == "" {
				key = more
			}
			r.robotRoom(at, room, slices.Index(v.Picked, room.ID)+1, pal, card)
			zone(at, key)
		}
	}
}

// The room's selection number is an overlay, not part of a label that
// might be clipped. Short cells keep the number beside the room name.
func (r *paint) robotRoom(b image.Rectangle, room tessera.VacuumRoom, order int, pal dashPal, card color.RGBA) {
	icon := room.Icon
	if icon == "" {
		icon = "floor-plan"
	}
	if b.Dy() < 54 {
		name := room.Name
		if order > 0 {
			name = strconv.Itoa(order) + " · " + name
		}
		r.robotOption(b, name, "", order > 0, pal, card)
		return
	}
	side := min(104, b.Dx()*3/4, b.Dy()-22)
	labelH := min(36, max(18, side/2))
	side = min(side, b.Dy()-labelH)
	x := (b.Min.X + b.Max.X - side) / 2
	y := (b.Min.Y + b.Max.Y - side - labelH) / 2
	disc := image.Rect(x, y, x+side, y+side)
	bg, ink := lerp(card, pal.sub, .19), pal.text
	if order > 0 {
		bg, ink = pal.accent, pal.bg
	}
	bg = r.pressTinted(r.press.on && r.press.at.In(b), bg, ink)
	r.roundFill(disc, float64(side)/2, bg, bg)
	r.tessKeyIcon(icon, disc, side/2, ink)
	if order > 0 {
		badge := min(side-3, max(17, side/3))
		left := min(b.Max.X-badge, disc.Max.X-badge*2/3)
		at := image.Rect(left, y, left+badge, y+badge)
		r.roundFill(at, float64(badge)/2, pal.text, pal.text)
		r.tessLine(at, strconv.Itoa(order), min(20, badge-2), true, pal.bg)
	}
	r.tessLine(image.Rect(b.Min.X, disc.Max.Y, b.Max.X, disc.Max.Y+labelH), room.Name, min(24, labelH-2), order > 0, pal.text)
}

func (r *paint) robotOption(b image.Rectangle, name, icon string, selected bool, pal dashPal, card color.RGBA) {
	bg, ink := lerp(card, pal.sub, .16), pal.text
	if selected {
		bg, ink = pal.accent, pal.bg
	}
	bg = r.pressTinted(r.press.on && r.press.at.In(b), bg, ink)
	r.roundFill(b, float64(min(24, b.Dy()/2)), bg, bg)
	pad := min(16, b.Dx()/12)
	b.Min.X += pad
	b.Max.X -= pad
	if icon != "" && b.Dx() >= 106 {
		size := min(48, b.Dy(), b.Dx()/4)
		r.tessKeyIcon(icon, image.Rect(b.Min.X, b.Min.Y, b.Min.X+size, b.Max.Y), size*3/4, ink)
		b.Min.X += size + pad/2
		r.tessLabel(b, name, min(28, b.Dy()*2/3), selected, ink, false)
	} else {
		r.tessLine(b, name, min(24, b.Dy()*2/3), selected, ink)
	}
}

// The linked options panel never exposes the opaque targets to the user.
// A selected setting is distinct from an action awaiting confirmation.
func (r *paint) tessRobotOptions(p *tessera.Panel, rev string, pal dashPal) {
	c := tessInfo{paint: r, p: p, rev: rev, pal: pal, gap: max(5, min(18, min(r.w, r.h)/58))}
	t := p.Tile
	status := t.Value
	if status == "" {
		status = vacuumWord(t.State)
	}
	b := c.statusHeader(t.Name, status)
	width := min(b.Dx(), max(524, min(900, min(r.w, r.h))))
	b.Min.X = (r.w - width) / 2
	b.Max.X = b.Min.X + width
	options := make([]infoKey, 0, len(t.Choices)+len(t.VacuumSettings))
	for _, routine := range t.Choices {
		options = append(options, infoKey{id: "routine:" + routine.Value, icon: "play-circle-outline", text: routine.Label})
	}
	for _, setting := range t.VacuumSettings {
		icon := setting.Icon
		if setting.Active {
			icon = "check-circle-outline"
		}
		options = append(options, infoKey{id: setting.Key, icon: icon, text: setting.Label, active: setting.Active})
	}
	reserved := max(28, min(64, c.h/14)) + c.gap
	per := min(6, max(1, (b.Dy()-reserved+c.gap)/(34+c.gap)))
	b, lo, hi := c.pager(b, len(options), per)
	h := min(88, (b.Dy()+c.gap)/max(1, hi-lo)-c.gap)
	y := (b.Min.Y + b.Max.Y - (hi-lo)*(h+c.gap) + c.gap) / 2
	for _, k := range options[lo:hi] {
		at := image.Rect(b.Min.X, y, b.Max.X, y+h)
		fill := pal
		if t.ConfirmPress {
			k.active = k.id == t.Selected || k.id == "routine:"+t.Selected
			if k.active {
				fill.accent = tessLegible(swatches["orange"], pal.card, pal)
				k.icon = "check"
			}
		}
		r.robotOption(at, k.text, k.icon, k.active, fill, pal.card)
		c.hit(at, k.id)
		y += h + c.gap
	}
	r.setDash(c.zones, r.h)
}
