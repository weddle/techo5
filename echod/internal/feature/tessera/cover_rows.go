package tessera

// CoverReadings are display-only. Only Level, Tilt and the action keys
// confer permission to move a cover. A missing reading is -1.
type CoverReadings struct {
	Position, Tilt float64
	Battery        int
}

func coverPercent(a map[string]any, key string) (float64, bool) {
	if v, ok := num(a, key); ok && v >= 0 && v <= 100 {
		return v, true
	}
	return -1, false
}

func coverIcon(kind, state string) string {
	open := state == "open" || state == "opening"
	choose := func(raised, lowered string) string {
		if open {
			return raised
		}
		return lowered
	}
	switch kind {
	case "garage", "garage_door":
		return choose("garage-open", "garage")
	case "gate":
		return choose("gate-open", "gate")
	case "door":
		return choose("door-open", "door-closed")
	case "curtain":
		return choose("curtains", "curtains-closed")
	case "blind":
		return choose("blinds-open", "blinds")
	case "awning":
		return "awning"
	case "damper":
		return "air-filter"
	case "shade":
		return choose("roller-shade", "roller-shade-closed")
	case "window":
		return choose("window-open", "window-closed")
	}
	if state == "closed" {
		return "window-shutter"
	}
	return "window-shutter-open"
}

// Drawing options rotate the arrows and choose the fabric. They must never
// override HA's device class for access controls.
func coverDesign(a map[string]any, o options) (kind, closes string) {
	kind, closes = o.CoverKind, o.Closes
	if kind == "" || kind == "auto" {
		kind = str(a, "device_class")
	}
	if closes == "" || closes == "auto" {
		switch kind {
		case "curtain":
			closes = "sides"
		case "gate":
			closes = "left"
		default:
			closes = "top"
		}
	}
	return kind, closes
}

func coverArrows(a map[string]any, o options) (string, string) {
	kind, closes := coverDesign(a, o)
	switch {
	case closes == "sides" || kind == "door":
		return "arrow-expand-horizontal", "arrow-collapse-horizontal"
	case closes == "left":
		return "arrow-left", "arrow-right"
	case closes == "right":
		return "arrow-right", "arrow-left"
	case closes == "bottom" || kind == "awning":
		return "arrow-down", "arrow-up"
	}
	return "arrow-up", "arrow-down"
}

// The manager can leave the requested rows in place as capabilities change.
// Build keys from the current state both when drawing and when dispatching.
// As in Tessera's cover_keys, an assumed endpoint is no reason to disable a
// motor. An actual endpoint permits reversing a move already in progress.
func (p *Placed) coverControls(t Tile, o options, a map[string]any) {
	if _, supplied := a["supported_features"]; supplied {
		if _, ok := presetInt(a, "supported_features", 0, 1<<31-1); !ok {
			p.Passive, p.Taps, p.Level, p.Controls = true, false, nil, nil
			return
		}
	}
	read := &CoverReadings{Battery: -1, Tilt: -1}
	read.Position, _ = coverPercent(a, "current_position")
	if n, ok := presetInt(a, "battery_level", 0, 100); ok {
		read.Battery = n
	}
	p.CoverInfo = read
	open, close := coverArrows(a, o)
	assumed, _ := a["assumed_state"].(bool)
	up, down := t.State == "open", t.State == "closed"
	if v := read.Position; v >= 0 {
		up, down = v >= 99.5, v <= .5
	}
	add := func(row string, bit int, id, icon, service string, active, end bool) {
		if !feature(a, bit, row == "buttons") {
			return
		}
		p.addKey(row, id, icon, service, "", active)
		p.Keys[row][len(p.Keys[row])-1].Disabled = end && !assumed
	}
	// Open, stop and close go through the guard-aware handler in screen.go.
	add("buttons", coverOpen, "open", open, "", t.State == "opening", up && t.State != "closing")
	add("buttons", coverStop, "stop", "stop", "", false, false)
	add("buttons", coverClose, "close", close, "", t.State == "closing", down && t.State != "opening")
	if accessCover(a) {
		return
	}
	v, known := coverPercent(a, "current_tilt_position")
	read.Tilt = v
	tiltRow := "tilt"
	if known && feature(a, coverTiltPosition, false) {
		p.Tilt = &Level{Kind: "tilt", Value: v, Min: 0, Max: 100, Step: 1}
		// The slider owns the inline row. Keep the motor's independent
		// open/stop/close keys available on the full card.
		tiltRow = "tilt-buttons"
	}
	up, down = known && v >= 99.5, known && v <= .5
	if o.TiltOpen == "50" {
		up, down = known && v >= 49.5 && v <= 50.5, up || down
	}
	add(tiltRow, coverTiltOpen, "tilt-open", "chevron-double-up", "cover.open_cover_tilt", false, up)
	add(tiltRow, coverTiltStop, "tilt-stop", "stop", "cover.stop_cover_tilt", false, false)
	add(tiltRow, coverTiltClose, "tilt-close", "chevron-double-down", "cover.close_cover_tilt", false, down)
}
