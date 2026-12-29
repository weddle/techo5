//go:build !dot && !spot

package display

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
)

var robotImage = regexp.MustCompile("^(image|camera)\\.[a-z0-9_]+$")

// Only the existing Home Assistant still proxies, never an address from the
// layout, live camera stream, manufacturer query or manager callback.
var fetchTessRobot = func(ctx context.Context, entity string, width int) ([]byte, error) {
	if !robotImage.MatchString(entity) {
		return nil, errors.New("invalid vacuum image entity")
	}
	if strings.HasPrefix(entity, "camera.") {
		return fetchTessCam(ctx, entity, width)
	}
	return hass.Get().FetchURLContext(ctx, "/api/image_proxy/"+entity)
}

func (d *Display) tessRobotSheet(t *dashTile) {
	if d.openVacuum(t.entity) {
		ids := tessera.TakeVacuumRooms(t.tess-1, t.entity, t.tessRev)
		if len(ids) > 0 {
			d.editVacuum(t.entity, func(v *vacuumSheet) { v.picks = ids })
			d.wake()
		}
	}
}

// A large tile keeps its transport keys and status in a fixed footer. The
// upper area is entirely for the map, room choices or routines.
func (r *paint) tessRobot(box image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA) ([]dashTile, bool) {
	v := t.Robot
	gap := max(2, r.s(7))
	b := box.Inset(min(max(3, r.s(12)), min(box.Dx(), box.Dy())/12))
	h := min(r.s(72), b.Dy()/3)
	if h < 28 || b.Dx() < 96 {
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
		return k.ID == "vacuum-routines" || k.ID == "vacuum-rooms"
	})
	if len(keys) > 0 {
		side := min(h, b.Dx()/(len(keys)+2))
		for _, k := range keys {
			x := foot.Max.X - side
			y := foot.Min.Y + (h-side)/2
			at := image.Rect(x, y, x+side, y+side)
			bg, ink := lerp(card, pal.sub, 0.18), pal.text
			if k.Lit || k.ID == "start" {
				bg, ink = pal.accent, pal.bg
			}
			r.roundFill(at, float64(side)/2, bg, bg)
			if len(v.Picked) > 0 && strings.HasPrefix(k.ID, "vacuum-clean:") {
				r.mdiIconIn("play", tessBand(at, 2, 52), 21, ink)
				r.tessLine(tessBand(at, 44, 96), strconv.Itoa(len(v.Picked)), r.s(19), true, ink)
			} else {
				r.mdiIconIn(k.Icon, at, 26, ink)
			}
			zone(at, k.ID)
			foot.Max.X = x - gap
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
	if foot.Dx() > h+r.s(170) {
		icon := "robot-vacuum"
		if v.Charging {
			icon = "battery-charging"
		}
		r.mdiIconIn(icon, image.Rect(foot.Min.X, foot.Min.Y, foot.Min.X+h, foot.Max.Y), 40, pal.active)
		foot.Min.X += h
	}
	title := t.Name
	if v.Battery >= 0 {
		title += " · " + strconv.Itoa(v.Battery) + "%"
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
			line += " " + strconv.Itoa(v.Progress) + "%"
		}
		if v.Room != "" {
			line += " · " + v.Room
		}
		if v.Area != "" && foot.Dx() >= max(196, r.s(170)) {
			line += " · " + v.Area
		}
	}
	r.tessLine(tessBand(foot, 0, 51), title, r.s(23), true, pal.text)
	r.tessLine(tessBand(foot, 51, 100), line, r.s(19), false, pal.text)

	items := hero
	if v.Kind == "map" || v.Kind == "map_rooms" {
		picture := hero
		if v.Kind == "map_rooms" && len(v.Rooms) > 0 {
			if hero.Dx()*5 >= hero.Dy()*8 {
				picture.Max.X = hero.Min.X + hero.Dx()/2 - gap/2
				items.Min.X = picture.Max.X + gap
			} else {
				items.Min.Y = hero.Min.Y + hero.Dy()*3/5
				picture.Max.Y = items.Min.Y - gap
			}
		} else {
			items = image.Rectangle{}
		}
		e, m := tessera.RobotMap(t)
		if still := tessCovers.frame(e, m, picture.Size()); still != nil {
			draw.Draw(r.dst, picture, still, image.Point{}, draw.Over)
		} else {
			r.mdiIconIn("map-outline", picture, 58, pal.sub)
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
		r.mdiIconIn(icon, b, 44, pal.sub)
		if !routines {
			zone(b, more)
		}
		return
	}
	g := max(2, r.s(7))
	w := max(65, r.s(92))
	if routines {
		w = max(85, r.s(142))
	}
	cols := min(n, 4, max(1, (b.Dx()+g)/(w+g)))
	if b.Dy() > b.Dx() && n <= 4 {
		cols = 1
	}
	rows := min(6, max(1, (b.Dy()+g)/(max(28, r.s(49))+g)), (n+cols-1)/cols)
	capacity := cols * rows
	cw, ch := (b.Dx()+g)/cols-g, (b.Dy()+g)/rows-g
	for i := 0; i < min(n, capacity); i++ {
		x, y := b.Min.X+(i%cols)*(cw+g), b.Min.Y+(i/cols)*(ch+g)
		at := image.Rect(x, y, x+cw, y+ch)
		id, label, icon := "", "", ""
		var selected bool
		switch {
		case i == capacity-1 && n > capacity:
			id, label = more, "+"+strconv.Itoa(n-i)
		case routines:
			c := t.Choices[i]
			id, label = "vacuum-routine:"+c.Value, c.Label
			selected = t.ConfirmPress && t.Selected == c.Value
			icon = "play-circle-outline"
		default:
			room := v.Rooms[i]
			id, label, icon = room.Key, room.Name, room.Icon
			if icon == "" {
				icon = "floor-plan"
			}
			if id == "" {
				id = more
			}
			if pos := slices.Index(v.Picked, room.ID); pos >= 0 {
				selected = true
				label = strconv.Itoa(pos+1) + " · " + label
			}
		}
		bg, ink := lerp(card, pal.sub, 0.14), pal.text
		if selected {
			bg, ink = pal.accent, pal.bg
		}
		r.roundFill(at, float64(min(ch/2, r.s(13))), bg, bg)
		if room := ch - r.s(118); room > 0 {
			at.Min.Y += room / 2
			at.Max.Y -= room / 2
		}
		if icon != "" && ch >= max(48, r.s(74)) {
			r.mdiIconIn(icon, tessBand(at, 6, 60), 32, ink)
			at = tessBand(at, 57, 98)
		}
		at.Min.X += g
		at.Max.X -= g
		r.tessLine(at, label, r.s(21), selected, ink)
		zone(image.Rect(x, y, x+cw, y+ch), id)
	}
}
