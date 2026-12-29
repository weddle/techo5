//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The robot, its docking position and the limits of the floor all belong
// to the frame that painted them. None of these rectangles is a button.
type floorLayout struct {
	floorBounds
	labels, keys     image.Rectangle
	buttons          [2]tessera.ControlKey
	count, gap, side int
	path             floorPath
}

// Use only the transport keys already resolved from the reported features.
// Settings, room lists and routines remain on the vacuum sheet.
func planFloor(b image.Rectangle, t tessera.Placed, now time.Time) floorLayout {
	var f floorLayout
	if !t.Passive && !t.Gone {
		for _, k := range t.Keys["buttons"] {
			switch k.ID {
			case "start", "pause", "stop", "dock":
				if !k.Disabled && f.count < len(f.buttons) {
					f.buttons[f.count] = k
					f.count++
				}
			}
		}
	}
	short := min(b.Dx(), b.Dy())
	f.gap = min(16, max(4, short/40))
	f.side = min(86, max(34, short/7))
	f.labels = b.Inset(f.gap)
	f.labels.Min.Y = f.labels.Max.Y - max(38, f.side)
	f.keys = f.labels
	// A standing tile can be barely a hundred pixels across. Stack the
	// controls under its two lines instead of shrinking the keys or text.
	if f.count > 0 && f.labels.Dx()-f.count*(f.side+f.gap) < 104 {
		f.side = min(f.side, (f.keys.Dx()+f.gap)/f.count-f.gap)
		f.keys.Min.Y = f.keys.Max.Y - f.side
		f.labels = f.labels.Sub(image.Pt(0, f.side+f.gap))
		f.keys.Max.X -= (f.keys.Dx() - f.count*(f.side+f.gap) + f.gap) / 2
	} else {
		f.labels.Max.X -= f.count * (f.side + f.gap)
	}
	f.ground = b
	f.ground.Max.Y = f.labels.Min.Y - f.gap
	swept, age := t.Robot.FloorTime(now)
	f.path = planFloorPath(f.ground, t.State, swept, age)
	f.robot = f.path.disc(f.path.center)
	f.dock = f.path.disc(f.path.home)
	f.dock.Min.X = b.Min.X
	return f
}

type floorPath struct {
	center, home                          image.Point
	radius, left, right, top, pitch, rows int
	lane, end                             int
	reverse                               bool
	heading                               float64
}

func (p floorPath) disc(c image.Point) image.Rectangle {
	v := image.Pt(p.radius, p.radius)
	return image.Rectangle{Min: c.Sub(v), Max: c.Add(v)}
}

// The path is illustrative, independent of any map, measured area or
// percentage. Traverse alternating rows, then sweep back up the floor.
// A pause keeps the same lane, and a return leaves that lane intact.
func planFloorPath(b image.Rectangle, state string, swept, age time.Duration) floorPath {
	r := max(1, min(74, b.Dx()/5, b.Dy()/4, max(14, b.Dy()/7)))
	p := floorPath{radius: r, lane: -1, home: image.Pt(b.Min.X+3*r/2, b.Min.Y+b.Dy()/2)}
	p.center = p.home
	switch state {
	case "idle":
		p.center.X = b.Min.X + b.Dx()*3/5
		p.heading = math.Pi
		return p
	case "cleaning", "returning", "paused", "error":
	default:
		return p
	}
	p.left, p.right = b.Min.X+5*r/2, b.Max.X-5*r/4
	room := b.Dy() - r*23/10
	p.rows = 1 + max(1, (room+r*9/10)/max(1, r*9/5))
	p.pitch = max(2, min(r*2, room/(p.rows-1))) &^ 1
	p.top = b.Min.Y + (b.Dy()-(p.rows-1)*p.pitch)/2
	seconds := min(15., max(4., float64(p.right-p.left)/float64(r)))
	phase := math.Mod(1.56+swept.Seconds()/seconds, float64(2*p.rows-2))
	step := int(phase)
	p.lane = step
	turnUp := step >= p.rows-1
	p.reverse = step >= p.rows
	if turnUp {
		p.lane = 2*p.rows - 2 - step
	}
	fraction := phase - float64(step)
	travel, turn := min(1., fraction/.84), max(0., (fraction-.84)/.16)
	if step%2 != 0 {
		travel = 1 - travel
		p.heading = math.Pi
		turn = -turn
	}
	if turnUp {
		turn = -turn
	}
	p.heading += math.Pi * turn
	p.end = p.left + int(math.Round(float64(p.right-p.left)*travel))
	p.center = image.Pt(p.end, p.top+p.lane*p.pitch)
	if p.rows > 1 {
		dy := int(math.Round(math.Abs(turn) * float64(p.pitch)))
		if turnUp {
			dy = -dy
		}
		p.center.Y += dy
	}
	switch state {
	case "returning":
		d := p.home.Sub(p.center)
		p.heading = math.Atan2(float64(d.Y), float64(d.X))
		approach := .96 * (1 - math.Exp(-age.Seconds()/4))
		p.center = p.center.Add(image.Pt(int(float64(d.X)*approach), int(float64(d.Y)*approach)))
	case "error":
		p.center.X += int(math.Round(float64(r) * .055 * math.Sin(age.Seconds()*15)))
	}
	return p
}

func (r *paint) tessFloor(box image.Rectangle, f floorLayout, t tessera.Placed, pal dashPal, card color.RGBA) []dashTile {
	r.clipped(f.ground, func() {
		r.floorSurface(f.ground, f.path, t.Robot.Kind == "floor_wood")
		r.floorMachine(f.path, t.State, t.Robot.Charging)
		r.roundPicture(box, r.cardRadius(box, pal.rad), pal.bg)
	})
	if n := t.Robot.Progress; n >= 0 {
		bar := f.ground
		bar.Min.Y = f.ground.Max.Y
		bar.Max.Y += max(2, f.side/15)
		r.fillRect(bar, lerp(card, pal.sub, .34))
		bar.Max.X = bar.Min.X + bar.Dx()*n/100
		if !bar.Empty() {
			ink := pal.accent
			if t.State == "paused" {
				ink = pal.sub
			}
			r.fillRect(bar, ink)
		}
	}
	r.robotStatus(f.labels, t, pal, card, f.gap)
	var zones []dashTile
	for _, k := range f.buttons[:f.count] {
		x, y := f.keys.Max.X-f.side, f.keys.Min.Y+(f.keys.Dy()-f.side)/2
		at := image.Rect(x, y, x+f.side, y+f.side)
		bg, ink := lerp(card, pal.sub, .19), pal.text
		if k.Lit || k.ID == "start" {
			bg, ink = pal.accent, pal.bg
		}
		bg = r.pressTinted(r.press.on && r.press.at.In(at), bg, ink)
		r.roundFill(at, float64(f.side)/2, bg, bg)
		r.tessKeyIcon(k.Icon, at, f.side*3/5, ink)
		zones = append(zones, dashTile{r: at, tess: t.I + 1, entity: t.Entity, ctl: k.ID})
		f.keys.Max.X = x - f.gap
	}
	return zones
}

// The map, room, routine and floor faces all reserve the same two lines.
// Keep the battery separate so a long name cannot displace the reading.
func (r *paint) robotStatus(b image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA, gap int) {
	v, h := t.Robot, b.Dy()
	ink := pal.sub
	switch t.State {
	case "error":
		ink = tessLegible(swatches["red"], card, pal)
	case "cleaning", "returning":
		ink = tessLegible(swatches["mint"], card, pal)
	case "paused":
		ink = tessLegible(swatches["orange"], card, pal)
	}
	if t.Icon != "" && b.Dx() >= h+132 {
		badge := image.Rect(b.Min.X, b.Min.Y, b.Min.X+h, b.Max.Y)
		base := lerp(card, ink, .18)
		r.roundFill(badge, float64(h)/2, base, base)
		r.tessKeyIcon(t.Icon, badge, h*3/5, ink)
		b.Min.X = badge.Max.X + gap
	}
	title, status := tessBand(b, 0, 52), tessBand(b, 52, 100)
	px, small := min(34, h*2/5)&^1, min(26, h/3)&^1
	if v.Battery >= 0 || v.Charging {
		size := max(12, min(22, small, b.Dx()/9)) &^ 1
		word := ""
		if v.Battery >= 0 {
			word = t.Numbers.Percent(v.Battery)
		}
		width := r.width(r.textFacePx(false, size), word)
		icon := size
		if !v.Charging && title.Dx() < width+icon+2*gap+72 {
			icon = 0
		}
		// Keep the battery beside a short title, reserving enough width
		// for the whole reading even when a long name is elided.
		labelWidth := r.width(r.textFacePx(true, px), t.Name)
		title.Max.X = min(title.Min.X+labelWidth, title.Max.X-width-icon-gap-gap/3)
		cell := image.Rect(title.Max.X+gap, title.Min.Y, title.Max.X+gap+icon, title.Max.Y)
		if icon > 0 {
			glyph, c := "battery", pal.sub
			if v.Charging {
				glyph, c = "battery-charging", tessLegible(swatches["green"], card, pal)
			}
			r.tessKeyIcon(glyph, cell, size, c)
		}
		cell.Min.X = cell.Max.X + gap/3
		cell.Max.X = cell.Min.X + width
		r.tessLabel(cell, word, size, false, pal.sub, false)
	}
	line := vacuumWord(t.State)
	if v.Error != "" || t.ConfirmPress {
		ink = tessLegible(swatches["red"], card, pal)
	} else if t.State != "error" {
		ink = pal.sub
	}
	switch {
	case t.ConfirmPress || t.Gone || t.State == "unknown" || t.State == "":
		line = t.Value
	case v.Error != "":
		line = v.Error
	case len(v.Picked) > 0:
		line = vacuumWord("rooms") + " · " + strconv.Itoa(len(v.Picked))
	case v.CustomStatus:
		line = t.Value
	default:
		if v.Progress >= 0 {
			line += " · " + t.Numbers.Percent(v.Progress)
		}
		for _, word := range []string{v.Room, v.Area} {
			if word == "" {
				continue
			}
			candidate := line + " · " + word
			if r.width(r.textFacePx(false, max(12, small*3/4)), candidate) > status.Dx() {
				break
			}
			line = candidate
		}
	}
	if t.Labels.Name || t.Labels.Value {
		if t.Labels.Name {
			words := r.tessLabelLines(r.textFacePx(true, px), t.Name, title.Dx(), 1, true, t.Labels.Step)
			if len(words) > 0 {
				t.Name = words[0]
			}
		}
		if t.Labels.Value && !t.Gone && !t.Confirm {
			words := r.tessLabelLines(r.textFacePx(false, small), line, status.Dx(), 1, true, t.Labels.Step)
			if len(words) > 0 {
				line = words[0]
			}
		}
	}
	r.tessLabel(title, t.Name, px, true, pal.text, false)
	r.tessLabel(status, line, small, false, ink, false)
}
