//go:build !dot && !spot

package display

import (
	"encoding/json"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func tessOneControl(entity, state, attrs, options, x string) *tessera.Layout {
	l := sheetLayout()
	l.Begin.Tiles = 1
	l.Tiles = l.Tiles[:1]
	tile := &l.Tiles[0]
	tile.Entity, tile.Name, tile.State = entity, "Living room", state
	tile.A, tile.O, tile.X = json.RawMessage(attrs), json.RawMessage(options), json.RawMessage(x)
	return l
}

func TestTesseraPanelSizes(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	remote := tessOneControl("remote.tv", "on", `{"supported_features":4,"activity_list":["TV","Music","Radio","News","Sports"],"current_activity":"TV"}`, `{"tap":"detail"}`, `{"keys":["UP","DOWN","LEFT","RIGHT","ENTER","RETURN_KEY","HOME","PLAY","VOLUME_UP","VOLUME_DOWN","MUTE"]}`)
	choices := tessOneControl("input_select.source", "HDMI1", `{"options":["HDMI1","HDMI2","USB","TV","HDMI3","HDMI4","Music","Phone"]}`, `{}`, `{"ol":["Console","Cable","USB","TV","Theatre","Game","Listen","Stream"]}`)
	humidity := tessOneControl("humidifier.bedroom", "on", `{"humidity":55,"mode":"eco","available_modes":["eco","night","quiet","normal","dry","boost","auto"],"supported_features":1}`, `{}`, "")
	blinds := tessOneControl("cover.slats", "open", `{"current_position":90,"current_tilt_position":25,"supported_features":255}`, `{"tap":"detail"}`, "")
	matrix := []struct {
		layout *tessera.Layout
		want   []string
	}{
		{remote, []string{"power", "command:UP", "command:MUTE", "command:ENTER", "command:RETURN_KEY"}},
		{choices, []string{"choice:HDMI1", "choice:HDMI2", "panel-next"}},
		{humidity, []string{"mode:eco", "comfort:off", "up", "down", "slider:humidity", "panel-next"}},
		{blinds, []string{"open", "close", "stop", "slider:position", "slider:tilt", "tilt-open", "tilt-stop", "tilt-close"}},
	}
	for _, size := range []image.Point{{800, 480}, {1024, 600}, {960, 480}, {1280, 800}, {1920, 1080}, {800, 1280}, {768, 1280}} {
		bounds := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(bounds))
		for _, tc := range matrix {
			l := tc.layout
			tessera.Preview(l, 4, 2)
			entity := l.Tiles[0].Entity
			if !tessera.OpenPanel(0, entity, l.Rev) {
				t.Fatalf("could not open %s", entity)
			}
			v, _ := tessera.Current()
			r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
			zones, _ := r.dash()
			seen := make(map[string]bool)
			for i, z := range zones {
				if !z.tessPanel || z.entity != entity || z.tessRev != v.Rev || z.tess != 1 || !z.r.In(bounds) || z.r.Dy() < r.s(30) || z.r.Dx() < r.s(30) {
					t.Errorf("bad panel key for %v %s: %+v", size, entity, z)
				}
				for _, prev := range zones[:i] {
					if prev.r.Overlaps(z.r) {
						t.Errorf("overlapping %s and %s on %v", prev.ctl, z.ctl, size)
					}
				}
				id := z.ctl
				if z.adjust != nil {
					id += ":" + z.adjust.Kind
				}
				seen[id] = true
			}
			for _, id := range append([]string{"panel-close"}, tc.want...) {
				if !seen[id] {
					t.Errorf("%v %s missing %s. Found %v", size, entity, id, seen)
				}
			}
		}
	}
}

func TestTesseraPickerAndPanelGestures(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("select.source", "HDMI1", `{"options":["HDMI1","HDMI2","USB","TV","HDMI3","HDMI4","Music","Phone"]}`, `{}`, `{"ol":["Console","Cable","USB","TV","Theatre","Game","Listen","Stream"]}`)
	tessera.Preview(l, 4, 2)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	got := tessCalls(t)
	previous := tessAssist
	tessAssist = func() { t.Error("picker started Assist") }
	t.Cleanup(func() { tessAssist = previous })
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	find := func(ctl string) image.Point {
		t.Helper()
		v, _ := tessera.Current()
		r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
		zones, _ := r.dash()
		for _, z := range zones {
			if z.ctl == ctl {
				return z.r.Min.Add(z.r.Max).Div(2)
			}
		}
		t.Fatalf("no key %s", ctl)
		return image.Point{}
	}
	tap := func(ctl string) { t.Helper(); pt := find(ctl); d.tessTap(pt.X, pt.Y) }
	tap("")
	if !tessera.PanelOpen() {
		t.Fatal("ordinary dropdown tap did not open picker")
	}
	tap("panel-next")
	d.tessTap(5, 5)
	tap("choice:Music")
	if c := got(); len(c) != 1 || c[0].Service != "select.select_option" || c[0].Data["option"] != "Music" {
		t.Fatalf("picker calls %+v", c)
	}
	tap("panel-prev")
	pt := find("choice:HDMI2")
	tessera.CancelPending()
	d.tessTap(pt.X, pt.Y)
	if len(got()) != 1 {
		t.Fatal("stale picker target fired after navigation")
	}
	pt = find("")
	d.tessHold(pt.X, pt.Y)
	d.tileHeld()
	d.tessRelease(pt.X, pt.Y)
	if !tessera.PanelOpen() {
		t.Fatal("long press did not open picker")
	}
	tap("panel-close")
	if tessera.PanelOpen() {
		t.Fatal("picker back key did not dismiss")
	}
}

func TestTesseraCombinedControls(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	got := tessCalls(t)
	for _, tc := range []struct {
		layout *tessera.Layout
		want   []string
	}{
		{tessOneControl("media_player.den", "playing", `{"volume_level":0.3}`, `{"size":"square","controls":"volume_playback"}`, ""), []string{"volume", "prev", "play", "next"}},
		{tessOneControl("cover.shade", "open", `{"current_position":50,"current_tilt_position":10,"supported_features":132}`, `{"size":"square","controls":"position_tilt"}`, ""), []string{"position", "tilt"}},
		{tessOneControl("input_number.gain", "10", `{"min":0,"max":20,"unit_of_measurement":"dB"}`, `{"size":"square","controls":"stepper"}`, ""), []string{"down", "up"}},
		{tessOneControl("timer.pasta", "active", `{}`, `{"size":"square","controls":"buttons"}`, ""), []string{"pause", "cancel"}},
	} {
		tessera.Preview(tc.layout, 4, 2)
		v, _ := tessera.Current()
		r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
		zones, _ := r.dash()
		seen := make(map[string]bool)
		for _, z := range zones {
			if z.ctl == "" {
				continue
			}
			id := z.ctl
			if z.adjust != nil {
				pt := z.r.Min.Add(z.r.Max).Div(2)
				d.tessTap(pt.X, pt.Y)
				if len(got()) != 0 {
					t.Error("a slider tap performed a different action")
				}
				id = z.adjust.Kind
				if id == "tilt" {
					if !z.tessVertical {
						t.Error("a two-row tilt control should stand beside the blind")
					}
					d.tessHold(pt.X, pt.Y)
					d.tessMove(pt.X, pt.Y-40)
					d.tessMove(pt.X, pt.Y-100)
					d.tessRelease(pt.X, pt.Y-100)
				}
			}
			seen[id] = true
		}
		for _, id := range tc.want {
			if !seen[id] {
				t.Errorf("%s missing %s. Found %v", tc.layout.Tiles[0].Entity, id, seen)
			}
		}
	}
	if c := got(); len(c) != 1 || c[0].Service != "cover.set_cover_tilt_position" {
		t.Errorf("tilt slide sent %+v", c)
	}
}

func TestTesseraDriftCannotRetargetTile(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	got := tessCalls(t)
	draw := func(l *tessera.Layout) {
		tessera.Preview(l, 4, 2)
		v, _ := tessera.Current()
		r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
	}
	draw(tessLayout())
	x, y := 160, 200
	d.tessHold(x, y)
	d.tessMove(x, y+13)
	replacement := tessOneControl("switch.replacement", "off", "{}", "{}", "")
	replacement.Rev = "next"
	draw(replacement)
	d.tessRelease(x, y+13)
	if len(got()) != 0 {
		t.Error("gesture affected a new tile")
	}
	d.tessHold(x, y)
	d.tessMove(x, y+13)
	d.tessRelease(x, y+13)
	if c := got(); len(c) != 1 || c[0].Service != "switch.toggle" {
		t.Errorf("same tile gesture lost: %+v", c)
	}
}

func TestTesseraCoverEndpointStaysInert(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	got := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 480)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	draw := func(a, id string) dashTile {
		t.Helper()
		l := tessOneControl("cover.blind", "open", a, `{"controls":"buttons_tilt"}`, "")
		tessera.Preview(l, 8, 4)
		v, _ := tessera.Current()
		r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
		zones, _ := r.dash()
		for _, z := range zones {
			if z.ctl == id {
				return z
			}
		}
		t.Fatalf("missing %s", id)
		return dashTile{}
	}
	const end = `{"device_class":"blind","current_position":100,"current_tilt_position":35,"supported_features":255}`
	const mid = `{"device_class":"blind","current_position":40,"current_tilt_position":35,"supported_features":255}`
	disabled := draw(end, "disabled:open")
	pt := disabled.r.Min.Add(disabled.r.Max).Div(2)
	d.tessTap(pt.X, pt.Y)
	active := draw(mid, "open")
	d.tessTapZone(&disabled)
	draw(end, "disabled:open")
	d.tessTapZone(&active)
	if len(got()) != 0 {
		t.Fatal("a disabled or stale key dispatched a service")
	}
	draw(mid, "open")
	d.tessTap(pt.X, pt.Y)
	if c := got(); len(c) != 1 || c[0].Service != "cover.open_cover" {
		t.Fatalf("wrong live key: %+v", c)
	}
}
