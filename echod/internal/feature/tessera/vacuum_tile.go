package tessera

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The larger robot faces in Tessera's vacuum catalogue. A map names a still
// from HA. It never supplies a URL, a stream or a service to call.
type VacuumTile struct {
	Kind, MapEntity, MapMark string
	Battery, Progress        int // -1 if absent
	Charging, Unmapped       bool
	Room, Error, Area        string
	Rooms                    []VacuumRoom
	Picked                   []string
	CustomStatus             bool
	floor                    *floorClock
	grant                    uint64
}

type VacuumRoom struct {
	ID, Name, Icon, Floor, Key string
}

var vacuumArea = regexp.MustCompile("^[A-Za-z0-9_-]{1,40}$") // vacuum_card.AREA_ID

func vacuumBattery(a, x map[string]any) int {
	if n, ok := presetInt(a, "battery_level", 0, 100); ok {
		return n
	}
	if n, ok := presetInt(x, "bat", 0, 100); ok {
		return n
	}
	return -1
}

// VacuumTransport is shared by the inline keys and the robot sheet. No
// capabilities can be inferred from missing or malformed flags. The second
// key is Dock, or Stop when the robot can stop but cannot return to base.
func VacuumTransport(state string, a map[string]any) (features int, run, other string) {
	f, ok := presetInt(a, "supported_features", 0, 1<<24)
	if !ok {
		return 0, "", ""
	}
	switch state {
	case "cleaning", "returning":
		switch {
		case state == "cleaning" && f&vacuumCanPause != 0:
			run = "vacuum.pause"
		case f&vacuumCanStop != 0:
			run = "vacuum.stop"
		case f&vacuumTurnOff != 0:
			run = "vacuum.turn_off"
		}
	case "idle", "docked", "paused":
		if f&vacuumCanStart != 0 {
			run = "vacuum.start"
		} else if f&vacuumTurnOn != 0 {
			run = "vacuum.turn_on"
		}
	case "error": // may still offer Dock
	default:
		return 0, "", ""
	}
	if state != "docked" && state != "returning" && f&vacuumReturn != 0 {
		other = "vacuum.return_to_base"
	} else if (state == "cleaning" || state == "paused") && f&vacuumCanStop != 0 && run != "vacuum.stop" {
		other = "vacuum.stop"
	}
	return f, run, other
}

func (p *Placed) vacuumKeys(t Tile, a map[string]any) {
	_, run, other := VacuumTransport(t.State, a)
	for _, service := range [...]string{run, other} {
		switch service {
		case "vacuum.pause":
			p.addKey("buttons", "pause", "pause", service, "", true)
		case "vacuum.stop", "vacuum.turn_off":
			p.addKey("buttons", "stop", "stop", service, "", false)
		case "vacuum.start", "vacuum.turn_on":
			p.addKey("buttons", "start", "play", service, "", false)
		case "vacuum.return_to_base":
			p.addKey("buttons", "dock", "home", service, "", false)
		}
	}
}

func (p *Placed) robotTile(t Tile, o options, a, x, vc map[string]any) {
	v := &VacuumTile{Kind: o.Controls, Battery: vacuumBattery(a, x), Progress: -1}
	p.Robot = v
	if v.Floor() {
		if p.Gone || t.State == "unknown" || t.State == "" {
			v.Battery = -1
			return
		}
		v.floor = t.floor
		_, v.CustomStatus = chosenSub(o.Sub, t.X)
	}
	_, v.Charging = presetInt(x, "chg", 1, 1)
	_, v.Unmapped = presetInt(vc, "unmapped", 1, 1)
	if !v.Floor() || t.State == "error" {
		v.Error, _ = presetWord(vc["err"])
	}
	if t.State == "cleaning" || t.State == "paused" {
		v.Room, _ = presetWord(x["room"])
		if n, ok := presetInt(vc, "pg", 0, 100); ok {
			v.Progress = n
		}
		if n, ok := num(vc, "ar"); ok && n >= 0 && n < 100000 {
			v.Area = p.Numbers.Label(strings.TrimSuffix(strconv.FormatFloat(n, 'f', 1, 64), ".0"), " m²")
		}
	}

	if _, ok := presetInt(a, "supported_features", 0, 1<<24); !ok {
		return
	}
	if v.Kind == "map" || v.Kind == "map_rooms" {
		v.MapEntity, v.MapMark = robotPicture(t, vc)
		v.grant = t.grant
	}
	if (v.Kind != "rooms" && v.Kind != "map_rooms") || !feature(a, 16384, false) || v.Unmapped {
		return
	}
	// Keep the existing room sheet's icon and floor parsing. Only a live
	// packet can activate a room. A restored layout remains readable.
	meta := map[string]any{}
	vacuumExtras(x, meta)
	rooms, _ := meta["techo5_rooms"].([]any)
	floors, _ := meta["techo5_floors"].([]any)
	seen := make(map[string]bool)
	for _, raw := range rooms {
		row := raw.([]any)
		room := VacuumRoom{ID: row[0].(string), Name: row[1].(string), Icon: row[2].(string)}
		if seen[room.ID] {
			v.Rooms = nil
			return // ambiguous ID
		}
		seen[room.ID] = true
		if floor := int(row[3].(float64)); floor >= 0 && floor < len(floors) {
			room.Floor, _ = floors[floor].(string)
		}
		if t.linked && (t.State == "idle" || t.State == "docked") {
			room.Key = "vacuum-pick:" + room.ID + ":" + room.Floor + ":" + room.Name
		}
		v.Rooms = append(v.Rooms, room)
		if len(v.Rooms) == 24 {
			break
		}
	}
}

func robotPicture(t Tile, vc map[string]any) (string, string) {
	if t.grant == 0 || !t.linked || t.State == "unavailable" {
		return "", ""
	}
	ref, _ := vc["map"].(map[string]any)
	e := str(ref, "e")
	m, ok := presetWord(ref["m"])
	// o... belongs to a custom plan kept by the manager. A trailing ~
	// requires a separate live robot layer. Neither is the HA still.
	if !ok || strings.HasPrefix(m, "o") || strings.HasSuffix(m, "~") || !validTileEntity(e) || (domain(e) != "image" && domain(e) != "camera") {
		return "", ""
	}
	return e, strconv.FormatUint(t.grant, 10) + ":" + m
}

// RobotMap rechecks the committed association before the display accesses
// the HA still cache. No pictures are requested from layout previews.
func RobotMap(p Placed) (string, string) {
	v, s := p.Robot, current.Load()
	if v == nil || s == nil || v.MapEntity == "" || v.grant == 0 {
		return "", ""
	}
	t, _, _, ok := s.tile(p.I, p.Entity, time.Now())
	if !ok || domain(t.Entity) != "vacuum" || t.grant != v.grant || tileOptions(t).Controls != v.Kind {
		return "", ""
	}
	vc, _ := attrs(t.X)["vc"].(map[string]any)
	e, mark := robotPicture(t, vc)
	if e != v.MapEntity || mark != v.MapMark {
		return "", ""
	}
	return e, mark
}

func cleanKey(ids []string) string { return "vacuum-clean:" + strings.Join(ids, ",") }

func (p *Placed) showRoomOrder(rooms []string) {
	p.Robot.Picked = slices.Clone(rooms)
	// Once rooms have been picked the all-house key is replaced, never
	// reused. A stale or expired selection must not start the whole robot.
	p.Keys["buttons"] = slices.DeleteFunc(p.Keys["buttons"], func(k ControlKey) bool { return k.ID == "start" })
	p.addKey("buttons", cleanKey(rooms), "play", "", "", true)
}

func (s *Screen) vacuumControl(i int, raw Tile, rev string, p Placed, what string, now time.Time) bool {
	if strings.HasPrefix(what, "vacuum-routine:") && p.Robot.Kind == "routines" {
		s.runRoutine(i, raw, rev, p, strings.TrimPrefix(what, "vacuum-routine:"), now)
		return true
	}
	if p.Robot.Kind != "rooms" && p.Robot.Kind != "map_rooms" {
		return false
	}
	s.mu.Lock()
	h := s.held[i]
	var ids []string
	if h.holds(raw, rev, now) {
		ids = slices.Clone(h.rooms)
	}
	if what == "start" {
		s.mu.Unlock()
		return len(ids) > 0
	}
	if strings.HasPrefix(what, "vacuum-pick:") {
		for _, room := range p.Robot.Rooms {
			if room.Key != what {
				continue
			}
			if at := slices.Index(ids, room.ID); at >= 0 {
				ids = slices.Delete(ids, at, at+1)
			} else {
				ids = append(ids, room.ID)
			}
			delete(s.held, i)
			if len(ids) > 0 {
				h = pending{rooms: ids, roomSource: string(raw.X), grant: raw.grant}.on(raw, rev, now)
				s.held[i] = h
				time.AfterFunc(h.life(), func() { Changed.Emit(struct{}{}) })
			}
			s.mu.Unlock()
			Changed.Emit(struct{}{})
			return true
		}
	}
	if len(ids) == 0 || what != cleanKey(ids) {
		s.mu.Unlock()
		return false
	}
	delete(s.held, i)
	s.mu.Unlock()
	Changed.Emit(struct{}{})
	// Consume exactly the selected list. Never silently drop a room, append
	// one from a key string, or carry it into a different layout.
	t, _, active, ok := s.tile(i, raw.Entity, time.Now())
	if !ok || active != rev || !h.holds(t, rev, time.Now()) || !feature(attrs(t.A), 16384, false) {
		return true
	}
	CallSecret(t.Entity, "vacuum.clean_area", map[string]any{"cleaning_area_id": ids})
	return true
}

// TakeVacuumRooms transfers a tile's selection to the existing paged room
// sheet. Once there it is never reused by the tile.
func TakeVacuumRooms(i int, entity, rev string) []string {
	s := current.Load()
	if s == nil || domain(entity) != "vacuum" {
		return nil
	}
	now := time.Now()
	raw, _, active, ok := s.tile(i, entity, now)
	if !ok || rev != active {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if h := s.held[i]; len(h.rooms) > 0 && h.holds(raw, rev, now) {
		delete(s.held, i)
		return slices.Clone(h.rooms)
	}
	return nil
}
