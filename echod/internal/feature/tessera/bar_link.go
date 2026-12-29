package tessera

import "time"

// A header points to a tile by index. The item position includes earlier
// unsupported or expired items, so filtering cannot shift a touch to its
// neighbor. None of this authority is saved with the layout.
type BarLink struct {
	Page, Tile int
	Entity     string
	Detail     bool
	slot       int
	rev        string
	grant      uint64
}

// Screen Manager retains acknowledged values across an answer timeout.
// A resumed layout may get only its bar again, leaving its targets unlinked.
// Request those tiles anew, without treating a bar reference as authority.
func (l *Layout) hasBarTargets() bool {
	now := time.Now()
	for _, page := range l.Pages {
		for _, item := range barItems(page.Items, now) {
			if b := item.Link; b != nil && b.Tile < len(l.Tiles) {
				return true
			}
		}
	}
	return false
}

// A bar-only tile is an information source. It never gains the ability
// to switch something or issue an action through its header.
func (it *BarItem) bind(l *Layout, page, cells int, grant uint64) {
	b := it.Link
	it.Link = nil
	if grant == 0 || b == nil || b.Tile < 0 || b.Tile >= len(l.Tiles) {
		return
	}
	t := l.Tiles[b.Tile]
	if t.I != b.Tile || !t.linked || t.In != nil || !validTileEntity(t.Entity) || t.State == "unavailable" {
		return
	}
	o := tileOptions(t)
	if o.Tap != "" && o.Tap != "auto" && o.Tap != "detail" || o.isPress(t) || o.Ask || o.Guard != "" || len(o.Act) != 0 || o.Display == "watch" {
		return
	}
	kind := domain(t.Entity)
	switch kind {
	case "light", "switch", "sensor", "binary_sensor", "input_boolean", "number", "input_number", "select", "input_select", "fan", "cover", "climate", "water_heater", "humidifier", "weather", "sun", "calendar", "person", "media_player", "vacuum", "lock":
	default:
		return
	}
	t.grant, t.numbers = grant, l.Begin.numberFormat()
	t.protect()
	p := describe(t, o, screenLang())
	if p.Gone || p.Passive {
		return
	}
	b.Page, b.Entity, b.rev, b.grant = page, t.Entity, l.Rev, grant
	// A normal tile retains its normal sheet. Do not turn a custom
	// action, bedside key or header-only entity into a control.
	if t.Slot != nil && *t.Slot >= 0 && t.Bar == 0 {
		if kind == "calendar" {
			p.Face = faceOf(t, o)
		}
		b.Detail = len(panelRows(p)) > 0 || p.Media != nil || kind == "light" || kind == "vacuum"
		// The manager links to the first copy of an entity across pages.
		// Player and vacuum sheets require that exact tile on the displayed
		// page. Otherwise show the reading, never another copy's controls.
		if (kind == "media_player" || kind == "vacuum") && (cells < 1 || *t.Slot/cells != page) {
			b.Detail = false
		}
	} else if t.Bar != 1 || t.Slot != nil {
		return
	}
	it.Link = b
	it.name, it.value = p.Name, p.Value
	if it.Text != "" {
		it.value = it.Text
	}
}

// SameBar compares identities, never ephemeral frame pointers.
func SameBar(a, b *BarLink) bool { return a == b || a != nil && b != nil && *a == *b }

func (b BarLink) item(v *View) *BarItem {
	if v.FeedStale || v.Rev != b.rev || b.grant == 0 || b.Page < 0 || b.Page >= len(v.Pages) {
		return nil
	}
	for i := range v.Pages[b.Page].Bar {
		it := &v.Pages[b.Page].Bar[i]
		if SameBar(it.Link, &b) {
			return it
		}
	}
	return nil
}

// Open rechecks the page, source, layout and item at release. A successful
// detail link may now open the existing tile's sheet. A readout stays local.
func (b BarLink) Open(page int) bool {
	s := current.Load()
	if s == nil || page != b.Page || PanelOpen() {
		return false
	}
	v := s.View(time.Now())
	if b.item(&v) == nil || current.Load() != s {
		return false
	}
	if b.Detail {
		return true
	}
	s.mu.Lock()
	if s.panel != nil {
		s.mu.Unlock()
		return false
	}
	s.clearConfirmationsLocked()
	s.panel = &panelRef{index: b.Tile, entity: b.Entity, rev: b.rev, grant: b.grant, bar: &b}
	s.mu.Unlock()
	Changed.Emit(struct{}{})
	return true
}

func (b BarLink) show(v *View) bool {
	it := b.item(v)
	if it == nil {
		return false
	}
	v.Panel = &Panel{Tile: Placed{I: b.Tile, Entity: b.Entity, Name: it.name, Value: it.value, Icon: it.Icon}, Reading: it}
	return true
}
