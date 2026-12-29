//go:build !dot && !spot

package display

import (
	"image"
	"slices"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The receiver uses the ordinary page list for Next/Previous. Dock is
// an additional visibility preference and has no bearing on links.
func tessPageChoices(v tessera.View, dock bool) []int {
	var pages []int
	for i, p := range v.Pages {
		if !p.Excluded && (!dock || p.Dock == nil || *p.Dock) {
			pages = append(pages, i)
		}
	}
	return pages
}

type tessDockState struct {
	group  int // one based, zero when closed
	step   int
	tapped time.Time
}

// Called under mu on every change of owner. A release from the old
// surface remains consumed until the next contact.
func (d *Display) tessDockResetLocked() {
	d.tessDock = tessDockState{}
	if d.dashEdge == edgeTessNav {
		d.dashDrag = drawnDrag{}
	}
}

// A new page must not be chosen through a modal or a stale frame.
// Consume a stale hit even if the chooser is already gone.
func (d *Display) tessDockTap(t *dashTile, now time.Time) bool {
	d.mu.Lock()
	up := d.tessDock.group > 0
	ctl := ""
	if t != nil {
		ctl = t.ctl
	}
	nav := ctl == "page-dock" || ctl == "page-prev" || ctl == "page-next"
	if !nav {
		d.tessDock.step = 0
	}
	d.mu.Unlock()
	modal := strings.HasPrefix(ctl, "dock-")
	if up != modal {
		return true // a press on the page below, or on a chooser already closed
	}
	if !modal && !nav {
		return false
	}
	d.tessDockCommand(ctl, t, now)
	return true
}

// All choices are local. Read the current navigation metadata, then
// validate the revision and page under the same lock as manual navigation.
func (d *Display) tessDockCommand(ctl string, t *dashTile, now time.Time) {
	v, on := tessera.Pages()
	if !on || len(v.Pages) == 0 || t != nil && t.tessRev != v.Rev {
		return
	}
	panel := tessera.PanelOpen()
	d.mu.Lock()
	stale := d.tessRev != "" && d.tessRev != v.Rev
	busy := d.view.Phase != "" && d.view.Phase != "idle"
	if stale || busy || d.dashAlarm != nil {
		d.mu.Unlock()
		return
	}
	d.tessSyncLocked(v)
	page := d.tessPage
	pages := tessPageChoices(v, true)
	capacity := 1
	if len(pages) > 0 {
		capacity = dockLayout(d.r.w, d.r.h, len(pages)).capacity()
	}
	dock := &d.tessDock
	clearPending := false
	covered := panel || d.dashColor != nil || d.dashMedia != nil || d.dashClimate != nil ||
		d.dashFan != nil || d.dashVacuum != nil || d.dashLibrary != nil
	switch {
	case ctl == "page-up" && (dock.group > 0 || len(pages) == 0 || covered):
		d.dashColor, d.dashMedia, d.dashClimate, d.dashFan, d.dashVacuum, d.dashLibrary = nil, nil, nil, nil, nil, nil
		clearPending = d.tessOpenLocked(v, v.Home, false)
	case covered: // navigation keys underneath a sheet are inactive
	case dock.group > 0:
		switch ctl {
		case "dock-close":
			d.tessDockResetLocked()
		case "dock-prev":
			dock.group = max(1, dock.group-1)
		case "dock-next":
			if dock.group*capacity < len(pages) {
				dock.group++
			}
		case "dock-pick":
			if at := slices.Index(pages, t.page-1); at >= 0 && at/capacity+1 == dock.group {
				clearPending = d.tessOpenLocked(v, t.page-1, false)
			}
		}
	case ctl == "page-up" || ctl == "page-dock" || ctl == "page-next" || ctl == "page-prev":
		// A quick successive press near a chevron can land on the dots.
		// Treat it as continuing the same action until the finger pauses.
		step := 0
		switch ctl {
		case "page-next":
			step = 1
		case "page-prev":
			step = -1
		case "page-dock":
			if now.Sub(dock.tapped) < 700*time.Millisecond {
				step = dock.step
			}
		}
		if step == 0 {
			if len(pages) > 0 {
				*dock = tessDockState{group: 1 + max(0, slices.Index(pages, page))/capacity}
				d.dashDrag, d.dashAdjust = drawnDrag{}, dashAdjusting{}
				clearPending = true
			}
		} else if !v.Pages[page].Excluded {
			if next, ok := turnPage(v, page, step); ok {
				clearPending = d.tessOpenLocked(v, next, false)
				dock.step, dock.tapped = step, now
			}
		}
	}
	d.mu.Unlock()
	if clearPending {
		tessera.CancelPending()
	}
	d.wake()
}

// Only the footer and the bare bottom margin can start a navigation
// gesture. A level, keypad, inline button or music list owns its contact.
func (d *Display) tessNavStart(x, y int, sheet bool) bool {
	if y < d.r.h-max(24, d.r.s(tessDotsH)) {
		return false
	}
	if sheet {
		return y >= d.r.h-d.r.s(tessSide) && !d.onColorSheet(x, y)
	}
	t := d.tileAt(x, y)
	if t == nil {
		return y >= d.r.h-d.r.s(tessSide)
	}
	return t.page > 0 && t.tess == 0 && t.adjust == nil && !t.tessPanel && !strings.HasPrefix(t.ctl, "dock-")
}

// A pull follows the last vertical displacement. Estimate flick speed
// over touch samples, not frames, so a slow render cannot change the
// outcome. Hold and the first drag can arrive at the same instant.
type tessDockMotion struct {
	dy, sample, speed int
	last              time.Time
}

func (m *tessDockMotion) move(delta image.Point, at time.Time) bool {
	y := delta.Y
	if abs(y) <= abs(delta.X) {
		y = 0
		m.speed = 0
	}
	change := m.dy != y
	m.dy = y
	if dt := at.Sub(m.last); dt >= 8*time.Millisecond {
		m.speed = 0
		if dt < 150*time.Millisecond && y != 0 {
			m.speed = (y - m.sample) * 1000 / int(dt.Milliseconds())
		}
		m.sample, m.last = y, at
	}
	return change
}

// Keep the page visible underneath. The preview is visual only. The
// actual page group is chosen at release by tessDockCommand.
func (m *tessDockMotion) position(v tessera.View, page, w, h, group int) (int, int) {
	if group != 0 {
		return group, max(0, m.dy)
	}
	if m.dy >= 0 {
		return 0, 0
	}
	pages := tessPageChoices(v, true)
	if len(pages) == 0 {
		return 0, 0
	}
	l := dockLayout(w, h, len(pages))
	return 1 + max(0, slices.Index(pages, page))/l.capacity(), max(0, h-l.box.Min.Y+m.dy)
}

func (m *tessDockMotion) settle(dy, travel int, up bool, at time.Time) bool {
	if abs(dy) < max(12, travel/24) {
		return up
	}
	if age := at.Sub(m.last); age >= 0 && age < 100*time.Millisecond && abs(m.speed) > max(320, 2*travel) {
		return m.speed < 0
	}
	visible := -dy
	if up {
		visible += travel
	}
	return visible > travel/4
}

func (d *Display) tessNavRelease(start, end image.Point) {
	d.mu.Lock()
	valid, up, m := d.dashDrag.down, d.tessDock.group > 0, d.dashDrag.dock
	d.dashDrag = drawnDrag{}
	d.mu.Unlock()
	if !valid {
		return
	}
	dx, dy := end.X-start.X, end.Y-start.Y
	far := max(28, min(d.r.s(tessSwipe), d.r.h/6))
	if m != nil && m.dy != 0 {
		d.wake() // the partial chooser must go even when the pull is abandoned
	}
	if m != nil && abs(dy) > abs(dx) && (!up && dy < 0 || up && dy > 0) {
		v, on := tessera.Pages()
		if n := len(tessPageChoices(v, true)); on && n > 0 {
			now := time.Now()
			if m.dy != dy {
				m.move(end.Sub(start), now)
			}
			travel := d.r.h - dockLayout(d.r.w, d.r.h, n).box.Min.Y
			if m.settle(dy, travel, up, now) != up {
				if up {
					d.tessDockCommand("dock-close", nil, now)
				} else {
					d.tessDockCommand("page-up", nil, now)
				}
			}
			return
		}
	}
	switch {
	case abs(dy) > abs(dx) && dy <= -far && start.Y >= d.r.h-max(24, d.r.s(tessDotsH)):
		d.tessDockCommand("page-up", nil, time.Now())
	case up && abs(dy) > abs(dx) && dy >= far:
		d.tessDockCommand("dock-close", nil, time.Now())
	case up && abs(dx) > abs(dy) && dx <= -far:
		d.tessDockCommand("dock-next", nil, time.Now())
	case up && abs(dx) > abs(dy) && dx >= far:
		d.tessDockCommand("dock-prev", nil, time.Now())
	}
}
