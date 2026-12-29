//go:build !dot && !spot

package display

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// A bad reference must never put a different page on the screen. Do not echo
// the reference or a list of potentially private page names in the error.
var errTessPage = errors.New("no unique matching Tessera page")

func tessFind(v tessera.View, ref string, id bool) int {
	if ref == "" {
		return -1
	}
	hit := -1
	for i, p := range v.Pages {
		value := strings.TrimSpace(p.Title)
		if id {
			value = p.ID
		}
		if strings.EqualFold(value, ref) {
			if hit >= 0 {
				return -1
			}
			hit = i
		}
	}
	return hit
}

// tessResolve accepts stock show_page IDs and one-based numbers, then exact
// page titles. Explicit prefixes let a numeric or reserved title be selected.
func tessResolve(v tessera.View, ref string) int {
	ref = strings.TrimSpace(ref)
	if kind, value, ok := strings.Cut(ref, ":"); ok {
		value = strings.TrimSpace(value)
		switch strings.ToLower(kind) {
		case "id":
			return tessFind(v, value, true)
		case "title":
			return tessFind(v, value, false)
		case "index":
			return tessNumber(v, value)
		}
	}
	// Even an all-decimal 16-character ID is never a position.
	if len(ref) == 16 {
		if _, err := strconv.ParseUint(ref, 16, 64); err == nil {
			return tessFind(v, ref, true)
		}
	}
	if ref == "" || ref[0] == '@' {
		return -1
	}
	if strings.Trim(ref, "0123456789") == "" {
		return tessNumber(v, ref)
	}
	return tessFind(v, ref, false)
}

func tessNumber(v tessera.View, number string) int {
	n, err := strconv.ParseUint(number, 10, 16)
	if err != nil || n < 1 || int(n) > len(v.Pages) {
		return -1
	}
	return int(n) - 1
}

// Keep the selected page through a reorder, even before the next frame. If
// that page went away, go home. Older layouts have no IDs.
func (d *Display) tessSyncLocked(v tessera.View) {
	if len(v.Pages) == 0 || d.tessRev != v.Rev {
		d.tessDockResetLocked()
	}
	if len(v.Pages) == 0 {
		d.tessPage, d.tessRev, d.tessID, d.tessTrail = 0, "", "", nil
		return
	}
	if d.tessRev != v.Rev {
		if d.tessID != "" {
			d.tessPage = tessFind(v, d.tessID, true)
		} else if d.tessRev == "" {
			d.tessPage = v.Home
		}
	}
	if d.tessPage < 0 || d.tessPage >= len(v.Pages) {
		d.tessPage, d.tessTrail = max(0, min(v.Home, len(v.Pages)-1)), nil
	}
	d.tessRev, d.tessID = v.Rev, v.Pages[d.tessPage].ID
}

func (d *Display) tessOpenLocked(v tessera.View, page int, back bool) bool {
	if back {
		page = v.Home
		for len(d.tessTrail) > 0 {
			n := len(d.tessTrail) - 1
			prev := tessFind(v, d.tessTrail[n], true)
			d.tessTrail = d.tessTrail[:n]
			if prev >= 0 && prev != d.tessPage {
				page = prev
				break
			}
		}
	}
	if page < 0 || page >= len(v.Pages) {
		return false
	}
	if page == v.Home {
		d.tessTrail = nil
	} else if !back && page != d.tessPage && d.tessID != "" {
		d.tessTrail = append(d.tessTrail, d.tessID)
		if len(d.tessTrail) > 8 {
			d.tessTrail = d.tessTrail[1:]
		}
	}
	d.tessInterruptedLocked()
	d.tessDockResetLocked()
	d.tessPage, d.tessID = page, v.Pages[page].ID
	d.dashDrag, d.dashAdjust = drawnDrag{}, dashAdjusting{}
	return true
}

// tessShowPage selects a page without changing the saved dashboard. Only
// dashboard.Show raises a dashboard on behalf of HA. Local keys stay local.
func (d *Display) tessShowPage(ref string) error {
	v, on := tessera.Pages()
	if !on || len(v.Pages) == 0 {
		return errors.New("no active Tessera layout")
	}
	ref = strings.TrimSpace(ref)
	d.mu.Lock()
	d.tessSyncLocked(v)
	page, back := d.pageReferenceLocked(v, d.tessPage, ref)
	ok := d.tessOpenLocked(v, page, back)
	if ok {
		d.dashTouched = time.Now()
	}
	d.mu.Unlock()
	if !ok {
		return errTessPage
	}
	tessera.CancelPending()
	d.wake()
	return nil
}

// Resolve a reference without applying it. A temporary context takes no
// entry out of the manual back stack.
func (d *Display) pageReferenceLocked(v tessera.View, from int, ref string) (page int, back bool) {
	page = -1
	switch strings.ToLower(ref) {
	case "@home":
		page = v.Home
	case "@back":
		back = true
		page = v.Home
		for i := len(d.tessTrail) - 1; i >= 0; i-- {
			prev := tessFind(v, d.tessTrail[i], true)
			if prev >= 0 && prev != from {
				page = prev
				break
			}
		}
	case "@next", "@previous":
		step := 1
		if strings.EqualFold(ref, "@previous") {
			step = -1
		}
		if p, ok := turnPage(v, from, step); ok {
			page = p
		}
	default:
		page = tessResolve(v, ref)
	}
	return page, back
}

func (d *Display) tessGo(page int) { d.tessNavigate(page, "", false) }

func (d *Display) tessNavigate(page int, rev string, back bool) {
	v, on := tessera.Pages()
	if on && rev != "" && rev != v.Rev {
		return // the frame under the finger belongs to an old layout
	}
	d.mu.Lock()
	if !on {
		// A renderer preview has no receiver.
		d.tessPage = page
	} else {
		d.tessSyncLocked(v)
		d.tessOpenLocked(v, page, back)
	}
	d.mu.Unlock()
	tessera.CancelPending()
	d.wake()
}
