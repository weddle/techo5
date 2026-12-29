package tessera

import (
	"encoding/json"
	"testing"
)

func TestTesseraCoverWatchKeepsItsDetailAccess(t *testing.T) {
	for _, data := range []string{
		`{"current_position":60,"current_tilt_position":35,"supported_features":255}`,
		`{"current_tilt_position":35,"supported_features":128}`,
		`{"device_class":"garage","current_position":60,"supported_features":15}`,
		`{}`,
	} {
		tile := placedTile(0, 0, "", "cover.upstairs", "open", data)
		get := func(o string) Placed {
			tile.O = json.RawMessage(o)
			return Place(&Layout{Begin: Begin{Pages: 1}, Pages: []Page{{}}, Tiles: []Tile{tile}}, 4, 3).Pages[0].Tiles[0]
		}
		base := get(`{"display":"standard","tap":"detail"}`)
		p := get(`{"display":"watch","controls":"position_tilt","tap":"detail"}`)
		if p.Face == nil || p.Face.Kind != "watch" || p.Face.Window != nil || !p.NoInline || len(p.Controls) != 0 {
			t.Errorf("%s did not select a control-free Watch: %+v %v", data, p.Face, p.Controls)
		}
		if p.Taps != base.Taps || p.Detail != base.Detail || p.Passive != base.Passive || p.TapService != base.TapService ||
			p.Value != base.Value || (p.Level != nil) != (base.Level != nil) || (p.Tilt != nil) != (base.Tilt != nil) ||
			len(p.Keys["buttons"]) != len(base.Keys["buttons"]) {
			t.Errorf("cover Watch changed details or permissions: %s", data)
		}
		muted := get(`{"display":"watch","tap":"none","sub":"text:Landing"}`)
		if !muted.Passive || muted.Taps || !muted.NoInline || muted.Value != "Landing" {
			t.Errorf("custom Watch lost its label or became active: %s", data)
		}
		tile.State = "unavailable"
		if gone := get(`{"display":"watch","sub":"text:Landing"}`); !gone.Gone || !gone.Passive || gone.Taps || gone.Face != nil || gone.Value == "Landing" {
			t.Errorf("unavailable cover still active: %s", data)
		}
	}
}
