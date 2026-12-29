//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"slices"
	"strconv"
)

type vacuumKey struct {
	kind, index    int
	id, icon, word string
	active         bool
}

// Keep the transport actions supplied by the current sheet. Options just
// opens the tile's existing linked picker, with its own confirmation rules.
func (c vacuumNow) dialogKeys() []vacuumKey {
	var keys []vacuumKey
	if service, word, icon, ok := c.runService(); ok {
		keys = append(keys, vacuumKey{kind: vacuumPartRun, id: service, icon: icon, word: vacuumWord(word), active: true})
	}
	if other := c.secondService(); other != "" {
		icon, word := "home-import-outline", "dock"
		if other == "vacuum.stop" {
			icon, word = "stop", "stop"
		}
		keys = append(keys, vacuumKey{kind: vacuumPartDock, id: other, icon: icon, word: vacuumWord(word), active: c.State == "returning"})
	}
	if c.spot() {
		keys = append(keys, vacuumKey{kind: vacuumPartSpot, icon: "target", word: vacuumWord("spot")})
	}
	if c.locate() {
		keys = append(keys, vacuumKey{kind: vacuumPartLocate, icon: "map-marker-radius", word: vacuumWord("locate")})
	}
	if c.options {
		keys = append(keys, vacuumKey{kind: vacuumPartOptions, icon: "tune", word: vacuumWord("options")})
	}
	return keys
}

func (d *tessDialog) vacuumKey(at image.Rectangle, k vacuumKey) {
	fill, ink := lerp(d.pal.card, d.pal.text, .14), d.pal.text
	if k.active {
		fill, ink = d.pal.accent, d.pal.bg
	}
	d.button(at, k.kind, k.index, k.id, fill)
	size := min(40, at.Dy()*3/5)
	at.Min.X += d.gap / 2
	at.Max.X -= d.gap / 2
	// Give short keys to the word. Keep a selection number in the label
	// even if the associated room name needs an ellipsis.
	px := min(32, at.Dy()/2)
	if k.icon != "" && at.Dx() >= max(118, 3*size+d.gap) {
		if f := d.textFacePx(true, max(14, px)); f != nil {
			trim := max(0, (at.Dx()-d.width(f, k.word)-size-d.gap)/2)
			at.Min.X += trim
			at.Max.X -= trim
		}
		icon := at
		icon.Max.X = icon.Min.X + size
		d.tessKeyIcon(k.icon, icon, size, ink)
		at.Min.X = icon.Max.X + d.gap/2
	}
	d.label(at, k.word, px, 2, true, true, ink)
}

func (c vacuumNow) modeSummary() string {
	if c.mode == "" {
		return ""
	}
	if c.autoLevels && c.offers(vacuumFanSpeed) {
		return c.mode + " · " + vacuumWord("auto_levels")
	}
	return vacuumWord("cleaning_mode") + " · " + c.mode
}

// On compact sheets each applicable section gets a usable row before
// extra rows are spent on more choices. A page turn occupies a real cell.
// Neither a long list nor changing selections can displace Done.
func (r *renderer) vacuumDialog(v *vacuumView, pal dashPal) {
	c := v.now
	keys := c.dialogKeys()
	rooms, speeds := c.rooms(), c.speeds()
	onFloor, floor := v.onFloor()
	w := min(r.w, max(780, min(1040, r.h*3/2)))
	mainCols := min(5, max(3, w/148))
	mainRows := (len(keys) + mainCols - 1) / mainCols
	roomCols := min(3, max(2, w/150))
	speedCols := min(4, max(2, w/160))
	wantSpeeds := min(3, (len(speeds)+speedCols-1)/speedCols)
	wantFloors, wantRooms, footer := 0, 0, 0
	if len(rooms) > 0 {
		wantFloors = min(2, (len(c.Floors)+2)/3)
		wantRooms = max(1, min(6, (len(onFloor)+roomCols-1)/roomCols))
		footer = 1
	} else if c.unlinked() {
		footer = 1
	}
	headCount := min(1, wantSpeeds) + min(1, wantRooms)
	rows := mainRows + footer + headCount + min(1, wantFloors)
	head := min(112, max(40, min(w, r.h)/6))
	maxRows := mainRows + footer + wantFloors + wantSpeeds + wantRooms
	h := head + max(1, maxRows)*min(116, max(68, w/7)) + headCount*40 + min(88, max(24, w/10))
	summary, modeH := c.modeSummary(), 0
	if summary != "" {
		modeH = max(24, head/2)
		if c.autoLevels && w < 420 {
			modeH = 36 // room for a two-line explanation
		}
		h += modeH
	}
	d := r.tessDialog(w, h, pal, false)

	name := c.Name
	if name == "" {
		name = c.Entity
	}
	state := vacuumWord(c.State)
	if c.battery != "" {
		state += " · " + c.battery
	}
	// With all six action rows on a 240px sheet, 48px remain for the
	// heading. Keep the mode separate from the state and battery.
	if room := d.body.Dy() - rows*(tessMinKey+d.gap) - d.gap; modeH > 0 && head+modeH > room {
		head = max(32, room-modeH)
		modeH = room - head
	}
	left := d.body.Min.X
	if c.charging || d.body.Dx() > 420 {
		icon := "robot-vacuum"
		if c.charging {
			icon = "battery-charging"
		}
		at := d.body
		at.Max = at.Min.Add(image.Pt(head, head))
		d.tessKeyIcon(icon, at, head*4/5, pal.accent)
		d.body.Min.X += head + d.gap
	}
	d.header(head, name, state, vacuumWord("done"), vacuumPartDone, false)
	d.body.Min.X = left
	if modeH > 0 {
		at := d.body
		at.Max.Y = at.Min.Y + modeH
		d.label(at, summary, min(28, modeH), 2, true, true, pal.sub)
		d.body.Min.Y = at.Max.Y + d.gap
	}
	if rows == 0 {
		r.finishVacuum(d.zones, d.card, pal)
		return
	}

	sectionH := min(46, max(18, d.body.Dy()/13))
	if d.body.Dy()+d.gap < rows*(tessMinKey+d.gap)+sectionH*headCount {
		sectionH = 0
	}
	available := d.body.Dy() + d.gap - sectionH*headCount
	extra := max(0, available/(max(30, min(52, min(w, h)/12))+d.gap)-rows)
	reserve := func(want int) int {
		if want == 0 {
			return 0
		}
		n := min(want-1, extra)
		extra -= n
		rows += n
		return 1 + n
	}
	floorRows := reserve(wantFloors)
	speedRows := reserve(wantSpeeds)
	roomRows := reserve(wantRooms)
	rowH := available / rows
	take := func(n int) image.Rectangle {
		at := d.body
		d.body.Min.Y += n * rowH
		at.Max.Y = d.body.Min.Y - d.gap
		return at
	}
	heading := func(word string) {
		if sectionH > 0 {
			at := d.body
			at.Max.Y = at.Min.Y + sectionH
			d.label(at, vacuumWord(word), 28, 1, true, false, pal.sub)
			d.body.Min.Y = at.Max.Y
		}
	}
	if mainRows > 0 {
		at := take(mainRows)
		cols := evenCols(len(keys), mainCols)
		for i, key := range keys {
			d.vacuumKey(dialogCell(at, i, cols, mainRows, d.gap), key)
		}
	}
	if speedRows > 0 {
		heading("suction")
		at := take(speedRows)
		cols := min(speedCols, len(speeds))
		per := cols * speedRows
		more := per < len(speeds)
		if more {
			per--
		}
		for i, k := range speedPage(len(speeds), per, v.speedPage) {
			d.vacuumKey(dialogCell(at, i, cols, speedRows, d.gap), vacuumKey{kind: vacuumPartSpeed, index: k, id: speeds[k], word: c.speedWord(k), active: speeds[k] == c.Speed})
		}
		if more {
			d.vacuumKey(dialogCell(at, per, cols, speedRows, d.gap), vacuumKey{kind: vacuumPartSpeedMore, icon: "chevron-right", word: vacuumWord("more")})
		}
	}
	if roomRows > 0 {
		heading("rooms")
		if floorRows > 0 {
			at := take(floorRows)
			// A large building gets a moving window, always including
			// the current floor and its neighbors.
			n := min(len(c.Floors), floorRows*3)
			first := min(max(0, floor-n/2), len(c.Floors)-n)
			for i := range n {
				j := first + i
				d.vacuumKey(dialogCell(at, i, evenCols(n, 3), floorRows, d.gap), vacuumKey{kind: vacuumPartFloor, index: j, id: c.Floors[j], word: floorWord(c.Floors[j]), active: j == floor})
			}
		}
		at := take(roomRows)
		cols := min(roomCols, max(1, len(onFloor)))
		shown, more := roomPage(onFloor, cols*roomRows, v.page)
		for i, j := range shown {
			room := rooms[j]
			key := vacuumKey{kind: vacuumPartRoom, index: j, id: room.ID, icon: room.Icon, word: room.Name}
			if pos := slices.Index(v.picks, room.ID); pos >= 0 {
				key.active = true
				key.icon = ""
				key.word = strconv.Itoa(pos+1) + " · " + room.Name
			}
			d.vacuumKey(dialogCell(at, i, cols, roomRows, d.gap), key)
		}
		if more {
			d.vacuumKey(dialogCell(at, cols*roomRows-1, cols, roomRows, d.gap), vacuumKey{kind: vacuumPartMore, icon: "chevron-right", word: vacuumWord("more")})
		}
		at = take(1)
		if n := len(v.picks); n > 0 {
			word := vacuumWord("clean_one")
			if n > 1 {
				word = fmt.Sprintf(vacuumWord("clean_many"), n)
			}
			d.vacuumKey(at, vacuumKey{kind: vacuumPartClean, icon: "play", word: word, active: true})
		} else {
			d.label(at, vacuumWord("pick"), min(24, head/4), 2, false, true, pal.sub)
		}
	} else if c.unlinked() {
		d.label(take(1), vacuumWord("unlinked"), 26, 3, false, false, pal.sub)
	}
	r.finishVacuum(d.zones, d.card, pal)
}
