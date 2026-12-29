package tessera

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/lib/mdi"
)

// A vacuum's sheet reads from Entity what the add-on sends its tile beyond its attributes: the suction
// speeds with their words, and the rooms linked to its segments with their icons (sent as their place in
// the icon font) and floors; a room without an id is left out, one without a name is named by its id.
func TestEntityCarriesAVacuumsRoomsAndSpeeds(t *testing.T) {
	sofa, ok := mdi.Rune("sofa")
	if !ok {
		t.Fatal("no sofa icon")
	}
	x, _ := json.Marshal(map[string]any{
		"fan": map[string]any{"o": []string{"quiet", "max"}, "l": []string{"Quiet", "Max"}},
		"vc": map[string]any{
			"rooms": []any{
				[]any{"living", "Living room", jsonNumber(int(sofa)), 0},
				[]any{"", "No id", "", 0},
				[]any{"attic", "", "", 1},
			},
			"floors": []string{"Ground floor", "Attic"},
		},
	})
	slot := 0
	Preview(&Layout{
		Rev:   "0123456789abcdef",
		Begin: Begin{Pages: 1, Tiles: 1},
		Pages: []Page{{P: 0, Title: "Home", Items: json.RawMessage(`[]`)}},
		Tiles: []Tile{{I: 0, Slot: &slot, Entity: "vacuum.robot", Name: "Robot", State: "docked",
			A: json.RawMessage(`{"supported_features":16416}`), O: json.RawMessage(`{}`), X: x}},
	}, 4, 2)
	t.Cleanup(func() { Preview(nil, 0, 0) })

	_, a, ok := Entity("vacuum.robot")
	if !ok {
		t.Fatal("no vacuum")
	}
	want := map[string]any{
		"techo5_fan_speeds": []any{"quiet", "max"},
		"techo5_fan_words":  []any{"Quiet", "Max"},
		"techo5_rooms":      []any{[]any{"living", "Living room", "sofa", 0.0}, []any{"attic", "attic", "", 1.0}},
		"techo5_floors":     []any{"Ground floor", "Attic"},
	}
	for k, v := range want {
		if !reflect.DeepEqual(a[k], v) {
			t.Errorf("%s: %#v, want %#v", k, a[k], v)
		}
	}
	if _, ok := a["techo5_unmapped"]; ok {
		t.Error("unmapped without the add-on saying so")
	}

	// A robot that cleans by area with nothing linked: the add-on says unmapped, and no rooms.
	x, _ = json.Marshal(map[string]any{"vc": map[string]any{"unmapped": 1}})
	Preview(&Layout{
		Rev:   "0123456789abcdef",
		Begin: Begin{Pages: 1, Tiles: 1},
		Pages: []Page{{P: 0, Title: "Home", Items: json.RawMessage(`[]`)}},
		Tiles: []Tile{{I: 0, Slot: &slot, Entity: "vacuum.robot", Name: "Robot", State: "docked",
			A: json.RawMessage(`{"supported_features":16384}`), O: json.RawMessage(`{}`), X: x}},
	}, 4, 2)
	_, a, _ = Entity("vacuum.robot")
	if a["techo5_unmapped"] != true || a["techo5_rooms"] != nil || a["techo5_fan_speeds"] != nil {
		t.Errorf("unmapped robot: %#v", a)
	}
}

// jsonNumber is an icon's place in the font as the add-on writes it: a number, as text.
func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// Match the tile's validated battery and option availability. An attribute
// named like a derived field must not create an option or a reading.
func TestVacuumSheetFacts(t *testing.T) {
	for _, tc := range []struct {
		name, state, attrs, extra, battery string
		linked, charging, options          bool
	}{
		{"routines", "docked", "{}", robotFacts, "72%", true, false, true},
		{"selects", "idle", "{}", robotOptions, "", true, false, true},
		{"unlinked", "docked", "{}", robotFacts, "72%", false, false, false},
		{"cleaning", "cleaning", "{}", robotFacts, "72%", true, false, false},
		{"unknown state", "unknown", "{}", `{"bat":75,"chg":1}`, "", true, false, false},
		{"empty battery", "docked", "{}", `{"bat":0,"chg":1}`, "0%", false, true, false},
		{"level wins", "docked", `{"battery_level":100}`, `{"bat":10}`, "100%", false, false, false},
		{"malformed", "docked", `{"techo5_vacuum_battery":"50%","techo5_vacuum_charging":true,"techo5_vacuum_options":true}`, `{"bat":112,"chg":2}`, "", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := liveRobot(t, "buttons", tc.state, tc.linked)
			s.recv.with(func(l *Layout) {
				l.Tiles[0].A, l.Tiles[0].X = json.RawMessage(tc.attrs), json.RawMessage(tc.extra)
			})
			_, a, ok := SheetEntity(0, "vacuum.demo", rev1)
			if !ok || a["techo5_vacuum_battery"] != tc.battery || a["techo5_vacuum_charging"] != tc.charging || a["techo5_vacuum_options"] != tc.options {
				t.Fatalf("battery %q, charging %v, options %v", a["techo5_vacuum_battery"], a["techo5_vacuum_charging"], a["techo5_vacuum_options"])
			}
		})
	}
}
