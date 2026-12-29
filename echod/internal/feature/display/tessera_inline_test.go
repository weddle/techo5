//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

type inlineExample struct {
	tile tessera.Placed
	want []string
}

func inlineTiles() []inlineExample {
	var examples []inlineExample
	add := func(entity, state, a, o, x string, want ...string) {
		p := tessera.Place(tessOneControl(entity, state, a, o, x), 4, 3).Pages[0].Tiles[0]
		examples = append(examples, inlineExample{p, want})
	}
	add("climate.den", "heat", `{"temperature":21.5,"min_temp":7,"max_temp":30,"target_temp_step":0.5,"hvac_modes":["off","heat","cool","fan_only"]}`, `{"controls":"setpoint_mode"}`, "", "down", "up", "mode:off", "mode:heat", "mode:cool", "mode:fan_only")
	add("media_player.den", "playing", `{"media_title":"Afternoon music","volume_level":0.45}`, `{"controls":"volume_playback"}`, "", "slider:volume", "prev", "play", "next")
	add("cover.blinds", "open", `{"current_position":33,"current_tilt_position":44,"supported_features":143}`, `{"controls":"position_tilt"}`, "", "slider:position", "slider:tilt")
	add("cover.shade", "open", `{"current_position":33,"current_tilt_position":44,"supported_features":143}`, `{"controls":"buttons_tilt"}`, "", "open", "stop", "close", "slider:tilt")
	add("light.den", "on", `{"brightness":170}`, `{"controls":"brightness_presets","preset_levels":true,"presets":[{"b":50},{"b":70,"k":2700},{"b":75,"h":180,"s":70},{"b":100,"k":4400}]}`, "", "slider:brightness", "preset:0", "preset:1", "preset:2", "preset:3")
	add("humidifier.bedroom", "on", `{"humidity":55,"mode":"eco","available_modes":["eco","night","quiet","normal","dry","boost","auto"],"supported_features":1}`, `{"controls":"setpoint_mode"}`, "", "down", "up", "mode:eco", "mode:night", "mode:quiet", "mode:normal", "mode:dry", "mode:boost", "mode:auto")
	add("water_heater.home", "eco", `{"temperature":58,"operation_list":["eco","normal","intense"],"min_temp":30,"max_temp":75,"supported_features":3}`, `{"controls":"setpoint_mode"}`, "", "down", "up", "mode:eco", "mode:normal", "mode:intense")
	add("input_select.source", "HDMI2", `{"options":["HDMI1","HDMI2","TV","AUX"]}`, `{"controls":"stepper"}`, `{"ol":["Console","DVD","News","Phone"]}`, "choice:HDMI1", "choice:TV")
	add("input_number.volume", "7.5", `{"min":0,"max":10,"step":0.25,"unit_of_measurement":"dB"}`, `{"controls":"stepper"}`, "", "down", "up")
	add("number.volume", "40", `{"min":0,"max":100,"step":0.5,"unit_of_measurement":"dB"}`, `{"controls":"slider"}`, "", "slider:value")
	add("timer.tea", "active", `{}`, `{"controls":"buttons"}`, "", "pause", "cancel")
	add("fan.office", "on", `{"percentage":33,"supported_features":1}`, `{"controls":"speed"}`, "", "slider:percentage")
	add("automation.bedtime", "on", `{}`, `{"controls":"run"}`, "", "run")
	add("switch.fountain", "off", `{}`, `{"controls":"toggle"}`, "", "power")
	add("vacuum.demo", "idle", `{"supported_features":24592}`, `{"controls":"buttons"}`, `{"vc":{"rooms":[["office","Office","",0]]}}`, "start", "dock", "vacuum-rooms")
	return examples
}

func TestTesseraWideCenterBelongsToTheTile(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	for _, tc := range []struct {
		entity, state, a, controls string
		count                      int
	}{
		{"number.volume", "30", `{"min":0,"max":100,"step":1}`, "stepper", 2},
		{"cover.shade", "open", `{"current_position":60,"supported_features":15}`, "buttons", 3},
		{"media_player.living", "playing", `{"media_title":"Song","supported_features":16433}`, "playback", 3},
	} {
		l := tessOneControl(tc.entity, tc.state, tc.a, `{"size":"wide","controls":"`+tc.controls+`"}`, "")
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		for _, sz := range []image.Point{{256, 100}, {383, 136}, {450, 164}, {618, 232}, {933, 221}, {956, 325}} {
			b := image.Rectangle{Max: sz}
			r := newRenderer(image.NewRGBA(b))
			keys := r.tessTile(b, tile, r.tessPalette(), dashAdjusting{}, time.Time{})
			if len(keys) != tc.count {
				t.Fatalf("%s %v: %d keys", tc.entity, sz, len(keys))
			}
			for _, k := range keys {
				if k.r.Min.X <= sz.X/2 || !k.r.In(b) || min(k.r.Dx(), k.r.Dy()) < tessMinKey {
					t.Errorf("%s %v: %s misplaced at %v", tc.entity, sz, k.ctl, k.r)
				}
			}
		}
	}
}

func TestTesseraModesWithAndWithoutPageFooter(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	for _, tc := range []struct{ entity, state, attrs string }{
		{"climate.den", "heat", `{"temperature":70,"min_temp":55,"max_temp":85,"hvac_modes":["heat","cool","off"]}`},
		{"water_heater.tank", "eco", `{"temperature":120,"min_temp":90,"max_temp":140,"operation_list":["eco","electric","off"],"supported_features":15}`},
	} {
		l := tessOneControl(tc.entity, tc.state, tc.attrs, `{"size":"5x2","controls":"setpoint_mode"}`, "")
		tile := tessera.Place(l, 8, 5).Pages[0].Tiles[0]
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1024, 600)))
		for _, foot := range []int{r.s(tessSide), r.s(tessDotsH)} {
			b := r.tessGrid(8, 5, foot).box(0, 0, 5, 2)
			keys := r.tessTile(b, tile, r.tessPalette(), dashAdjusting{}, time.Time{})
			count := 0
			for _, k := range keys {
				if strings.HasPrefix(k.ctl, "mode:") {
					count++
				}
			}
			if count != 3 || len(keys) != 5 {
				t.Errorf("%s at %v has %d modes and %d keys, want three modes and both steps", tc.entity, b.Size(), count, len(keys))
			}
		}
	}
}

func TestTesseraInlineEverySpan(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	examples := inlineTiles()
	count := 0
	for _, c := range [][6]int{
		{960, 480, 8, 5, 104, 81},
		{1024, 800, 8, 8, 110, 83},
		{768, 1280, 5, 8, 128, 139},
		{1280, 800, 4, 3, 289, 204},
		{1920, 1080, 5, 3, 342, 290},
	} {
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, c[0], c[1])))
		cell := r.tessPaint(min(c[0], c[4]*drawnFor/150, c[5]*drawnFor/118))
		for cols := 1; cols <= c[2]; cols++ {
			for rows := 1; rows <= c[3]; rows++ {
				b := image.Rect(7, 9, 7+c[4]*cols, 9+c[5]*rows)
				for _, ex := range examples {
					p := ex.tile
					p.Cols, p.Rows = cols, rows
					zones, ok := cell.tessCompactKeys(b, p, dashPal{}, swatches["red"], dashAdjusting{}, tessControlRows(p), time.Time{})
					if !ok || len(zones) == 0 {
						t.Errorf("%v %s: no keys for %v", b.Size(), p.Entity, p.Controls)
					}
					seen := map[string]bool{}
					for i, z := range zones {
						if z.entity != p.Entity || z.tess != p.I+1 || z.ctl == "" || !z.r.In(b) || min(z.r.Dx(), z.r.Dy()) < 24 {
							t.Errorf("%v %s: invalid %q key %v", b.Size(), p.Entity, z.ctl, z.r)
						}
						for _, other := range zones[:i] {
							if other.r.Overlaps(z.r) {
								t.Errorf("%v %s: %s overlaps %s", b.Size(), p.Entity, z.ctl, other.ctl)
							}
						}
						key := z.ctl
						if z.adjust != nil {
							key += ":" + z.adjust.Kind
						}
						if seen[key] {
							t.Errorf("%v %s: duplicate %s", b.Size(), p.Entity, key)
						}
						seen[key] = true
					}
					for _, id := range ex.want {
						if !seen[id] && !(seen[tessMore] && (strings.HasPrefix(id, "mode:") || strings.HasPrefix(id, "preset:"))) {
							t.Errorf("%v %s: missing %s, got %v", b.Size(), p.Entity, id, seen)
						}
					}
					count++
				}
			}
		}
	}
	t.Logf("checked %d tile-size and control combinations", count)
}

func TestTesseraInlineOverflowOpensDetails(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("humidifier.bedroom", "on", `{"humidity":55,"mode":"eco","available_modes":["eco","night","quiet","normal","dry","boost","auto"],"supported_features":1}`, `{"controls":"setpoint_mode"}`, "")
	tessera.Preview(l, 8, 4)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	calls := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 480)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	tap := func(id string) {
		t.Helper()
		v, _ := tessera.Current()
		r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
		zones, _ := r.dash()
		for _, z := range zones {
			if z.ctl == id {
				pt := z.r.Min.Add(z.r.Max).Div(2)
				d.tessTap(pt.X, pt.Y)
				return
			}
		}
		t.Fatalf("missing %s", id)
	}
	tap(tessMore)
	if !tessera.PanelOpen() || len(calls()) != 0 {
		t.Fatal("overflow was not a local action")
	}
	tap("panel-next")
	tap("mode:auto")
	if c := calls(); len(c) != 1 || c[0].Data["mode"] != "auto" || c[0].Service != "humidifier.set_mode" {
		t.Errorf("wrong option %+v", c)
	}
}

func TestTesseraStackedCommand(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, tc := range []struct{ entity, state, row, id string }{
		{"automation.light", "on", "run", "run"}, {"automation.light", "on", "toggle", "power"},
		{"button.gate", "unknown", "run", "run"}, {"fan.bed", "on", "speed", "slider"},
		{"fan.bed", "on", "toggle", "power"}, {"input_boolean.tea", "off", "toggle", "power"},
		{"input_button.tea", "unknown", "run", "run"}, {"remote.tv", "on", "toggle", "power"},
		{"scene.morning", "unknown", "run", "run"}, {"script.sunset", "off", "run", "run"},
		{"switch.desk", "off", "toggle", "power"},
	} {
		for _, size := range []string{"square", "tall"} {
			layout := tessOneControl(tc.entity, tc.state, `{"percentage":40,"supported_features":1}`, `{"size":"`+size+`","controls":"`+tc.row+`"}`, "{}")
			tile := tessera.Place(layout, 4, 3).Pages[0].Tiles[0]
			tile.Name = "Hall"
			box := image.Rect(0, 0, 618, 478)
			if size == "tall" {
				box.Max.X = 301
			} else if tc.entity == "switch.desk" {
				// A square on the largest Panel has a wide, height-capped heading.
				box = image.Rect(0, 0, 1242, 1196)
			}
			var key image.Rectangle
			render := func() image.Rectangle {
				return inkBounds(box.Dx(), box.Dy(), func(r *renderer) {
					cell := r.tessPaint(1280)
					p := cell.tessPalette()
					keys, ok := cell.tessCompactKeys(box, tile, p, p.card, dashAdjusting{}, tessControlRows(tile), time.Time{})
					if !ok || len(keys) != 1 || keys[0].ctl != tc.id || keys[0].entity != tc.entity ||
						!keys[0].r.In(box) || keys[0].r.Dy() < 80 || !key.Empty() && key != keys[0].r {
						t.Fatalf("%s %s: misplaced or missing %s: %+v", tc.entity, size, tc.row, keys)
					}
					key = keys[0].r
					clear(r.dst.Pix[key.Min.Y*r.dst.Stride:])
				})
			}
			visible := render()
			tile.Icon = ""
			hidden := render()
			for _, ink := range []image.Rectangle{visible, hidden} {
				if ink.Empty() || abs(ink.Min.X+ink.Max.X-box.Dx()) > 12 || ink.Max.Y >= key.Min.Y-8 {
					t.Errorf("%s %s: heading off center or crowded against key: %v vs %v", tc.entity, size, ink, key)
				}
			}
			if visible.Dy()-hidden.Dy() < 108 || hidden.Dy() < 56 {
				t.Errorf("%s %s: badge and labels too small: %v vs %v", tc.entity, size, visible, hidden)
			}
		}
	}
}

func TestTesseraCompactModeKey(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 240, 840)))
	for _, example := range inlineTiles() {
		tile := example.tile
		switch tile.Entity {
		case "climate.den", "humidifier.bedroom", "water_heater.home":
		default:
			continue
		}
		for _, height := range []int{114, 115, 116} {
			b := image.Rect(3, 24, 119, 24+height)
			cell := r.tessPaint(r.tessScale(b))
			keys := cell.tessTile(b, tile, cell.tessPalette(), dashAdjusting{}, time.Time{})
			mode, more := false, false
			for i, k := range keys {
				mode = mode || strings.HasPrefix(k.ctl, "mode:")
				more = more || k.ctl == tessMore
				if !k.r.In(b) || min(k.r.Dx(), k.r.Dy()) < tessMinKey {
					t.Errorf("%s key %q %v in %v", tile.Entity, k.ctl, k.r, b)
				}
				for _, other := range keys[:i] {
					if other.r.Overlaps(k.r) {
						t.Errorf("%s %v: %q overlaps %q", tile.Entity, b, k.ctl, other.ctl)
					}
				}
			}
			if len(keys) != 4 || !mode || !more {
				t.Errorf("%s %v lost its stepper, first mode or disclosure", tile.Entity, b)
			}
		}
	}
}
