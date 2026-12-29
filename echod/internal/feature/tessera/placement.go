package tessera

import "encoding/json"

// Each tile occupies cells, a top-bar slot or a key on a bedside clock.
// Do not let a malformed placement become a tap on an invisible entity.
func validTileData(t Tile) bool {
	if len(t.A) > 0 && t.A[0] != '{' || len(t.O) > 0 && t.O[0] != '{' {
		return false
	}
	switch {
	case t.Slot != nil:
		return *t.Slot >= 0 && t.In == nil && t.K == nil && t.Bar == 0
	case t.In != nil:
		return *t.In >= 0 && t.K != nil && t.Bar == 0
	default:
		return t.Bar == 1 && t.K == nil
	}
}

// Older senders leave out the grid, meaning the screen's own.
func (r *Receiver) layoutGrid(l *Layout) (int, int) {
	g := l.Begin.Grid
	if len(g) == 0 {
		return r.caps.columns, r.caps.rows
	}
	if len(g) != 2 || g[0] < 1 || g[0] > 9 || g[1] < 1 || g[1] > 9 {
		return -1, -1
	}
	return g[0], g[1]
}

// Validate a whole transaction at commit, when every key's parent is available.
func (r *Receiver) validCells(l *Layout) bool {
	cols, rows := r.layoutGrid(l)
	if cols < 0 {
		return false
	}
	for _, p := range l.Pages {
		if !p.Sections.fits(cols, rows) || p.Sections.hasPlaces() && !r.caps.places() {
			return false
		}
	}
	cells := cols * rows
	used := make(map[int]bool, len(l.Tiles))
	keys := map[[2]int]bool{}
	seats := map[int]int{}
	for i, t := range l.Tiles {
		if t.I != i || t.Entity == "" || !validTileData(t) {
			return false
		}
		if t.In != nil {
			var k *int
			parent := *t.In
			if parent >= len(l.Tiles) || l.Tiles[parent].Slot == nil || l.Tiles[parent].Entity != "screen.nightstand" ||
				json.Unmarshal(t.K, &k) != nil || k == nil || *k < 0 || *k > 2 {
				return false
			}
			at := [2]int{parent, *k}
			if keys[at] {
				return false
			}
			keys[at] = true
			continue
		}
		if t.Slot == nil {
			continue
		}
		slot := *t.Slot
		if cells == 0 {
			if used[slot] {
				return false
			}
			used[slot] = true
			continue
		}
		if slot/cells >= len(l.Pages) {
			return false
		}
		w, h := span(tileOptions(t).Size, cols, rows)
		if slot%cols+w > cols || slot%cells/cols+h > rows {
			return false
		}
		s := l.Pages[slot/cells].Sections
		if len(s) > 0 && (w == cols && h == rows || !s.allows(slot%cols, slot%cells/cols, w, h)) {
			return false
		}
		for _, section := range s {
			if section.Place == "console" && section.overlaps(slot%cols, slot%cells/cols, w, h) {
				seats[slot/cells]++
				if seats[slot/cells] > 4 {
					return false
				}
			}
		}
		for y := range h {
			for x := range w {
				at := slot + y*cols + x
				if used[at] {
					return false
				}
				used[at] = true
			}
		}
	}
	return true
}
