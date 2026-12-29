package tessera

import "encoding/json"

func (r *Receiver) groupLink(kind string) uint64 {
	if kind == "light" && r.caps.GroupLamps || kind == "cover" && r.caps.GroupCovers {
		return r.managerLink()
	}
	return 0
}

// A ping can renew the manager lease, but an expired roster still
// needs fresh data. Also run this on a failed transfer or revocation.
func (r *Receiver) dropMembers() {
	r.clearLampPicker()
	if r.active == nil {
		return
	}
	for i := range r.active.Tiles {
		t := &r.active.Tiles[i]
		if t.outputs != nil {
			t.clearPlayer()
			r.active.relink = true
		}
		if t.lamps != nil || t.covers != nil || t.lampScope != 0 {
			t.lampScope, t.lampRows = 0, nil
			t.lamps, t.covers = nil, nil
			r.active.relink = true
		}
	}
}

// Remove live rosters from serializable extras, including on a restored
// layout or a partial state. Never learn targets from a cache, embedded
// key, passive tile, or manager button.
func (t *Tile) takeMembers(link uint64) {
	lamps, covers := t.lamps, t.covers
	t.lamps, t.covers = nil, nil
	if len(t.X) == 0 || t.X[0] != '{' {
		return
	}
	var x map[string]json.RawMessage
	if json.Unmarshal(t.X, &x) != nil || x["lamps"] == nil && x["covers"] == nil {
		return
	}
	l, c := x["lamps"], x["covers"]
	delete(x, "lamps")
	delete(x, "covers")
	t.X = nil
	if len(x) > 0 {
		t.X, _ = json.Marshal(x)
	}
	if link == 0 || !t.linked || t.Slot == nil || !validTileData(*t) || t.A == nil || !validTileEntity(t.Entity) {
		return
	}
	o := tileOptions(*t)
	if o.Display == "watch" || o.isPress(*t) || len(o.Act) != 0 ||
		o.Tap != "" && o.Tap != "auto" && o.Tap != "detail" && o.Tap != "toggle" {
		return
	}
	switch domain(t.Entity) {
	case "light":
		if t.Entity != "light.all" && (t.State == "on" || t.State == "off") {
			t.takeLamps(link, l, lamps)
		}
	case "cover":
		if t.Entity != "cover.all" && coverState(t.State) {
			t.takeCovers(link, c, covers)
		}
	}
}
