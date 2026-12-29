//go:build !dot && !spot

package display

import (
	"image"
	"testing"
)

func TestTesseraVacuumDialog(t *testing.T) {
	for _, size := range dialogSizes {
		t.Run(size.String(), func(t *testing.T) {
			base := vacuumNow{Name: "Vacuum", State: "idle", Features: 32764, fromTile: true, run: "vacuum.start", other: "vacuum.return_to_base"}
			for _, rich := range []bool{false, true} {
				c := base
				c.Rooms = vacuumRooms(2, false)
				if rich {
					c.mode = "Vacuum and mop"
					c.Rooms = vacuumRooms(37, true)
					c.Floors = []string{"Ground floor", "Upper floor", "Basement", "Attic", "Other areas"}
					c.Speeds = []string{"Quiet", "Standard", "Turbo", "Strong", "Max plus", "Silent"}
				}
				v := &vacuumView{now: c}
				zones, card, screen := vacuumPartsOn(size, v)
				counts := checkDialog(t, screen, card, zones)
				if counts[vacuumPartRun] != 1 || counts[vacuumPartDone] != 1 || counts[vacuumPartDock] != 1 || counts[vacuumPartRoom] < 1 || counts[vacuumPartSpot] != 1 || counts[vacuumPartLocate] != 1 {
					t.Fatalf("lost vacuum controls: %v", counts)
				}
				if rich && (counts[vacuumPartSpeed] == 0 || counts[vacuumPartFloor] == 0) {
					t.Fatalf("missing speed or floor: %v", counts)
				}
				v.now.run = ""
				v.picks = []string{c.Rooms[0].ID}
				zones, card, screen = vacuumPartsOn(size, v)
				counts = checkDialog(t, screen, card, zones)
				if counts[vacuumPartRun] != 0 || counts[vacuumPartClean] != 1 || counts[vacuumPartDone] != 1 {
					t.Fatalf("selected area controls: %v", counts)
				}
			}
		})
	}
}

// Every page has an explicit way to continue. The room and speed carried
// by each cell stay attached to their own index, including the last page.
func TestTesseraVacuumPages(t *testing.T) {
	c := vacuumNow{State: "idle", fromTile: true, Features: vacuumCleanArea | vacuumFanSpeed | vacuumStart | vacuumCleanSpot | vacuumLocate, run: "vacuum.start", options: true, mode: "Vac & mop", battery: "84%", charging: true, Rooms: vacuumRooms(7, false), Floors: []string{"North", "South", "Central", "Workshop", "Garage"}, Speeds: []string{"Quiet", "Standard", "Turbo", "Silent", "Maximum"}}
	rooms, speeds := map[string]bool{}, map[string]bool{}
	for page := range len(c.Rooms) {
		v := &vacuumView{now: c, page: page, speedPage: page}
		zones, card, screen := vacuumPartsOn(image.Pt(240, 240), v)
		counts := checkDialog(t, screen, card, zones)
		if counts[vacuumPartOptions] != 1 || counts[vacuumPartMore] != 1 || counts[vacuumPartSpeedMore] != 1 {
			t.Fatalf("missing options or page turn: %v", counts)
		}
		for _, z := range zones {
			switch z.kind {
			case vacuumPartSpeed:
				if z.id != c.Speeds[z.index] {
					t.Fatalf("wrong speed at %d", z.index)
				}
				speeds[z.id] = true
			case vacuumPartRoom:
				if z.id != c.Rooms[z.index].ID {
					t.Fatalf("wrong area at %d", z.index)
				}
				rooms[z.id] = true
			}
		}
	}
	if len(rooms) != len(c.Rooms) || len(speeds) != len(c.Speeds) {
		t.Fatalf("parts lost across pages: %d rooms, %d speeds", len(rooms), len(speeds))
	}
}

func TestTesseraVacuumModeSummary(t *testing.T) {
	for lang, words := range vacuumWords {
		if words["cleaning_mode"] == "" || words["auto_levels"] == "" {
			t.Fatalf("missing vacuum mode words in %q", lang)
		}
	}
	c := vacuumNow{mode: "Adaptive", autoLevels: true, Features: vacuumFanSpeed}
	if got := c.modeSummary(); got != "Adaptive · "+vacuumWord("auto_levels") {
		t.Fatal("automatic levels missing", got)
	}
	c.Features = 0
	if got := c.modeSummary(); got != vacuumWord("cleaning_mode")+" · Adaptive" {
		t.Fatal("unreported suction", got)
	}
	c.mode = ""
	if c.modeSummary() != "" {
		t.Fatal("invented mode")
	}
}
