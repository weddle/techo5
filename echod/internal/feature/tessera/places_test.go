//go:build !dot && !spot

package tessera

import (
	"encoding/json"
	"slices"
	"testing"
)

const mixedPlaces = `[[0,0,1,3,"","","",8],[1,1,3,2,"","Workshop","13 W",0],[1,0,3,1,"","","",20]]`

// Override only the negotiated feature list to test older profiles.
func placesReceiver(t *testing.T, features ...string) *Receiver {
	t.Helper()
	r, _ := newTestReceiver(t)
	caps := capabilities(grid{columns: 4, rows: 3})
	caps.Features = features
	r.takes(caps)
	hello(t, r)
	r.Receive(packet(1, rev1, `"op":"begin","pages":1,"tiles":1,"inbox":"text.synthetic_tile_settings"`))
	return r
}

// Layout support is independent of permission to operate equipment.
func TestPlacesProfile(t *testing.T) {
	for _, g := range []grid{gridFor(false, false), gridFor(true, false), gridFor(false, true), gridForSize(240, 240), gridForSize(600, 1024), gridForSize(2560, 720)} {
		r, _ := newTestReceiver(t)
		r.takes(capabilities(g))
		a := hello(t, r)
		if !slices.Contains(a.Features, "sections") || !slices.Contains(a.Features, "places") || slices.Contains(a.Features, "tile_press") {
			t.Fatal("unexpected geometry or action capability", g, a.Features)
		}
	}
}

func TestPlacesRequireBothFeatures(t *testing.T) {
	for _, set := range [][]string{nil, {"places"}, {"sections"}, {"sections", "places"}} {
		r := placesReceiver(t, set...)
		a := r.Receive(packet(2, rev1, `"op":"page","p":0,"sections":`+mixedPlaces))
		if len(set) != 2 {
			if a.Status != errSections || r.pending.gotPages[0] {
				t.Fatal("place accepted", set)
			}
			continue
		}
		if a.Status != StatusLoading {
			t.Fatal("places page", a)
		}
		r.Receive(packet(3, rev1, `"op":"tile","slot":1,"i":0,"entity":"light.room","state":"on","a":{}`))
		if r.Receive(packet(4, rev1, `"op":"commit"`)).Status != StatusSynced {
			t.Fatal("commit")
		}
		if r.Receive(packet(5, rev1, `"op":"sums","p":0,"t":["","21 W",""]`)).Status != StatusSynced {
			t.Fatal("ordered update")
		}
		parsed := r.Layout()
		s := parsed.Pages[0].Sections
		if len(s) != 3 || s[0].Place != "widgets" || s[1].Summary != "21 W" || s[2].Place != "console" || !s[2].Light {
			t.Fatalf("mixed page %+v", s)
		}
		if r.Receive(packet(6, rev1, `"op":"sums","p":0,"t":["","50 W","hidden"]`)).Status != errSections || r.Layout().Pages[0].Sections[1].Summary != "21 W" {
			t.Fatal("non-atomic summary")
		}
		backup := parsed.forDisk()
		data, _ := json.Marshal(backup)
		var copy Layout
		if json.Unmarshal(data, &copy) != nil || !copy.Pages[0].Sections[2].Light || copy.Pages[0].Sections[1].Summary != "" {
			t.Fatal("unsafe round trip")
		}
		normal := placesReceiver(t, "sections")
		normal.Restore(&copy)
		if normal.Layout() != nil {
			t.Fatal("unsupported restore")
		}
		legacy := capabilities(gridFor(true, false))
		legacy.Features = []string{"sections"}
		r.takes(legacy)
		if r.Layout() != nil {
			t.Fatal("kept disabled places")
		}
	}
}

func TestPlacesRejectMalformed(t *testing.T) {
	for _, bad := range []string{
		`[[0,0,4,1,"","Named","",4]]`,
		`[[0,0,4,1,"","", "text",4]]`,
		`[[0,0,4,1,123,"","",4]]`,
		`[[0,0,4,1,"","","",12]]`,
		`[[0,0,4,1,"","","",5]]`,
		`[[0,0,4,1,"","","",24]]`,
		`[[1,0,3,1,"","","",4]]`,
		`[[0,0,4,3,"","","",4]]`,
		`[[0,1,4,1,"","","",4]]`,
		`[[0,0,1,1,"","","",8]]`,
		`[[0,0,1,3,"","","",8],[0,0,4,1,"","","",4]]`,
		`[[0,0,1,3,"","","",8],[2,0,2,1,"","","",4]]`,
	} {
		r := placesReceiver(t, "sections", "places")
		if r.Receive(packet(2, rev1, `"op":"page","p":0,"sections":`+bad)).Status != errSections || r.pending.gotPages[0] {
			t.Fatal("invalid place", bad)
		}
	}
}

// The first sensor is in the sidebar, the second is an ordinary
// tile on the same page. Only the widget should show the supplied trace.
func TestPlacesWidgetSensorTrace(t *testing.T) {
	var l Layout
	if err := json.Unmarshal([]byte(`{"begin":{"pages":1,"tiles":2},"pages":[{"p":0,"sections":`+mixedPlaces+`}],"tiles":[
		{"i":0,"slot":0,"entity":"sensor.carbon","state":"642","history":{"values":[460,530,514,600,842,700,642]}},
		{"i":1,"slot":5,"entity":"sensor.other","state":"620","history":{"values":[460,530,514,600,620]}}
	]}`), &l); err != nil {
		t.Fatal(err)
	}
	v := Place(&l, 4, 3)
	if len(v.Pages) != 1 || len(v.Pages[0].Tiles) != 2 || len(v.Pages[0].Tiles[0].Graph) != 7 || v.Pages[0].Tiles[1].Graph != nil {
		t.Fatal("incorrect sensor trace selection")
	}
}
