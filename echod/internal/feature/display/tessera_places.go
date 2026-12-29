//go:build !dot && !spot

package display

import (
	"image"
	"sort"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The manager has already chosen blocks in grid cells. Console seats
// share the block evenly in reading order, but keep their real tile
// indexes for every gesture. Widgets keep their own rows.
type tessPlace struct {
	box     image.Rectangle
	pal     dashPal
	console bool
}

func consolePalette(p dashPal, light bool) dashPal {
	if (luma(p.bg.R, p.bg.G, p.bg.B) >= 128) != light {
		p = tessFramePalette(p, true)
	}
	p.bg = p.card
	return p
}

func (r *paint) tessPlaceBar(bar image.Rectangle, sections []tessera.Section, p dashPal) dashPal {
	for _, s := range sections {
		if s.Place == "console" {
			p = consolePalette(p, s.Light)
			r.fillRect(bar, p.bg)
			break
		}
	}
	return p
}

func (r *paint) tessPlaces(g tessGrid, page tessera.PageView, p dashPal) (map[int]tessPlace, []dashTile) {
	var seats map[int]tessPlace
	var grounds []dashTile
	for _, s := range page.Sections {
		if s.Place != "console" && s.Place != "widgets" {
			continue
		}
		if seats == nil {
			seats = make(map[int]tessPlace)
		}
		box := g.box(s.Col, s.Row, s.Cols, s.Rows)
		bg := p
		console := s.Place == "console"
		if console {
			bg = consolePalette(p, s.Light)
			fill := box
			if s.Col == 0 {
				fill.Min.X = 0
			}
			fill.Max.X = r.w
			r.card(fill, p.rad, bg.bg)
			fill.Max.Y = fill.Min.Y + min(fill.Dy(), max(1, int(p.rad)+2))
			r.fillRect(fill, bg.bg)
		}
		// Gaps in either block belong to the panel. Do not interpret
		// them as a tap on unused dashboard space that starts Assist.
		grounds = append(grounds, dashTile{r: box})
		var members []int
		for j, t := range page.Tiles {
			if t.Col >= s.Col && t.Row >= s.Row && t.Col+t.Cols <= s.Col+s.Cols && t.Row+t.Rows <= s.Row+s.Rows {
				members = append(members, j)
			}
		}
		sort.SliceStable(members, func(a, b int) bool {
			u, v := page.Tiles[members[a]], page.Tiles[members[b]]
			if u.Row != v.Row {
				return u.Row < v.Row
			}
			return u.Col < v.Col
		})
		for i, j := range members {
			t := page.Tiles[j]
			b := g.box(t.Col, t.Row, t.Cols, t.Rows)
			if console {
				b.Min.X = box.Min.X + i*box.Dx()/len(members)
				b.Max.X = box.Min.X + (i+1)*box.Dx()/len(members)
				b.Min.Y, b.Max.Y = box.Min.Y, box.Max.Y
			} else if t.Row > s.Row {
				y := b.Min.Y - g.gap/2
				pad := b.Dx() / 16
				r.fillRect(image.Rect(b.Min.X+pad, y, b.Max.X-pad, y+1), lerp(p.bg, p.sub, .4))
			}
			seats[j] = tessPlace{box: b, pal: bg, console: console}
		}
	}
	return seats, grounds
}

func (r *paint) tessPlace(slot tessPlace, t tessera.Placed, rev string, adj dashAdjusting, now time.Time) []dashTile {
	b, p := slot.box, slot.pal
	body := dashTile{r: b, tessRev: rev}
	if b.Empty() {
		return nil
	}
	edge := min(b.Dx(), b.Dy())
	inset := b.Inset(min(18, edge/17))
	d := tesseraDomain(t.Entity)
	detail := func() {
		if !t.Gone && !t.Passive && t.PressGrant == 0 && edge >= 36 {
			body.tess, body.entity, body.ctl = t.I+1, t.Entity, tessMore
		}
	}
	if slot.console {
		// Empty space and captions stay inert. Only the painted disk,
		// the readout or the annulus can accept a console gesture.
		return append(r.tessConsole(inset, t, rev, p, adj), body)
	}
	if !t.Gone && edge >= 45 {
		switch {
		case t.Entity == "screen.clock" && t.Face != nil:
			// A clock drawn directly on the page has no picture ground.
			face := *t.Face
			if face.Style == "lcd" || face.Style == "pride" {
				face.Style = ""
			}
			t.Face = &face
			r.tessClock(inset, t, p, p.bg, now)
		case d == "weather":
			if inset.Dx() < 90 {
				t.Value, _, _ = strings.Cut(t.Value, " · ")
				r.tessPlaceReading(inset, t, p)
			} else {
				r.tessForecast(inset, t, p, p.bg)
			}
		case d == "calendar" && t.Face != nil && t.Face.Agenda != nil:
			r.tessAgenda(inset, t, p, now)
		case d == "todo" && t.Face != nil && t.Face.Document != nil:
			// The sidebar is read-only. Editing requires opening the list.
			// Show the first tasks whenever this widget has room for them.
			if inset.Dx() >= 124 && inset.Dy() >= 96 {
				t.Rows = max(2, t.Rows)
			}
			t.ControlData = tessera.ControlData{}
			r.tessTaskTile(inset, t, p, now)
		case d == "sensor" && t.Face != nil && t.Face.Meter != nil:
			r.tessMeter(inset, t, p, p.bg)
		default:
			r.tessPlaceReading(inset, t, p)
		}
		if t.Detail && (t.Entity == "screen.clock" || d == "weather" || d == "calendar" || d == "todo" || d == "sensor") {
			detail()
		}
	} else {
		r.tessPlaceReading(inset, t, p)
	}
	return []dashTile{body}
}

// Manually placed, unsupported kinds are always read-only. In particular
// they cannot acquire a switch action by landing on a console.
func (r *paint) tessPlaceReading(b image.Rectangle, t tessera.Placed, p dashPal) {
	if b.Dx() < 12 || b.Dy() < 14 {
		return
	}
	message := t.Value
	if t.Gone {
		message = tr("tessera_unavailable")
	}
	if message == "" {
		message = t.Name
	}
	if t.Graph != nil && b.Dy() >= 108 && b.Dx() >= 104 && !t.Gone {
		r.historyLine(tessBand(b, 70, 97), t.Graph, p.accent)
		b = tessBand(b, 0, 65)
	}
	if b.Dy() >= 46 && message != t.Name {
		r.tessLabel(tessBand(b, 62, 99), t.Name, min(34, b.Dy()/4), false, p.sub, false)
		b = tessBand(b, 0, 60)
	}
	r.tessLabel(b, message, min(88, b.Dy()*2/3), true, p.text, false)
}
