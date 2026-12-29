package tessera

import "time"

func vacuumFloor(kind string) bool { return kind == "floor" || kind == "floor_wood" }

// A floor depicts the robot's state. Keep only a clock for this tile, never
// positions, a room plan or a history of readings. A new layout starts over.
type floorClock struct {
	since   time.Time
	swept   time.Duration
	running bool
}

// Credit the old state before changing it. A battery or progress update
// during the same pass must not move the robot back to the first lane.
func (t *Tile) floorState(next string) {
	if domain(t.Entity) != "vacuum" || t.floor != nil && t.State == next {
		return
	}
	switch next {
	case "cleaning", "paused", "returning", "error":
		if t.linked && vacuumFloor(tileOptions(*t).Controls) {
			now := time.Now()
			work, _ := t.floor.elapsed(now)
			t.floor = &floorClock{since: now, swept: work, running: next == "cleaning"}
			return
		}
	}
	t.floor = nil
}

func (c *floorClock) elapsed(now time.Time) (swept, age time.Duration) {
	if c == nil {
		return 0, 0
	}
	age = max(0, now.Sub(c.since))
	swept = c.swept
	if c.running {
		swept += age
	}
	return swept, age
}

// FloorTime returns illustration time on an ordinary dashboard frame.
// Missing or expired readings leave a stationary picture.
func (v *VacuumTile) FloorTime(now time.Time) (swept, age time.Duration) {
	return v.floor.elapsed(now)
}

// Floor is a local illustration, independent of the manager's map modes.
func (v *VacuumTile) Floor() bool { return v != nil && vacuumFloor(v.Kind) }
