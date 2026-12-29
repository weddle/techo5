//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraComfortClimate(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	const id = "climate.room"
	l := tessOneControl(id, "heat_cool", `{"target_temp_low":18.5,"target_temp_high":24.5,"current_temperature":22,"current_humidity":48,"min_temp":10,"max_temp":32,"target_temp_step":0.5,"supported_features":958,"hvac_modes":["off","heat","heat_cool","cool","auto","fan_only","dry"],"fan_modes":["auto","low","high"],"fan_mode":"low","swing_modes":["off","on"],"swing_mode":"on"}`, `{}`, "")
	tessera.Preview(l, 4, 3)
	if !tessera.OpenPanel(0, id, l.Rev) {
		t.Fatal("missing climate panel")
	}
	checkComfortSizes(t, []string{"panel-close", "comfort:off", "panel-low", "panel-high", "range:low:down", "range:low:up", "mode:dry", "mode:heat", "fan:high", "swing:on"})
	got := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	tap := func(id string) {
		t.Helper()
		v, _ := tessera.Current()
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
		zones, _ := r.dash()
		for _, z := range zones {
			if z.ctl == id {
				pt := z.r.Min.Add(z.r.Max).Div(2)
				d.tessTap(pt.X, pt.Y)
				return
			}
		}
		t.Fatalf("missing control %s", id)
	}
	tap("panel-high")
	tap("range:high:down")
	tap("panel-low")
	tap("range:low:up")
	tap("swing:off")
	tap("panel-close")
	if c := got(); len(c) != 3 || c[1].Templates["target_temp_low"] != "{{ 19 }}" || c[1].Templates["target_temp_high"] != "{{ 24 }}" || c[2].Data["swing_mode"] != "off" || tessera.PanelOpen() {
		t.Fatalf("comfort commands %v", c)
	}
}

func checkComfortSizes(t *testing.T, want []string) {
	t.Helper()
	for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {1280, 800}, {800, 480}, {960, 480}, {1024, 600}, {1920, 1080}, {600, 1024}, {768, 1280}, {800, 1280}} {
		bounds := image.Rectangle{Max: sz}
		r := newRenderer(image.NewRGBA(bounds))
		seen := map[string]bool{}
		v, _ := tessera.Current()
		for page := 0; page < 30; page++ {
			v.Panel.Page = page
			r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
			zones, _ := r.dash()
			more := false
			for j, z := range zones {
				if !z.tessPanel || min(z.r.Dx(), z.r.Dy()) < 24 || !z.r.In(bounds) {
					t.Errorf("%v %s invalid size %v", sz, z.ctl, z.r)
				}
				for _, other := range zones[:j] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%v %s overlaps %s", sz, z.ctl, other.ctl)
					}
				}
				seen[z.ctl] = true
				more = more || z.ctl == "panel-next"
			}
			if !more {
				break
			}
		}
		for _, id := range want {
			if !seen[id] {
				t.Errorf("%v missing %s", sz, id)
			}
		}
	}
}

func TestTesseraComfortWater(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	if comfortModeWord("heat_pump") != "Heat pump" || comfortModeWord("Custom_Mode") != "Custom_Mode" || comfortModeWord("Über_Nacht") != "Über_Nacht" {
		t.Fatal("lost a custom label or an unformatted standard mode")
	}
	const h = "humidifier.office"
	const w = "water_heater.tank"
	l := tessOneControl(h, "on", `{"current_humidity":46,"supported_features":1,"humidity":50,"min_humidity":30,"max_humidity":80,"target_humidity_step":5,"available_modes":["normal","eco","Quiet Night"],"mode":"normal","action":"humidifying"}`, `{"tap":"detail","inline":"none"}`, "")
	tessera.Preview(l, 4, 3)
	if !tessera.OpenPanel(0, h, l.Rev) {
		t.Fatal("missing humidifier")
	}
	checkComfortSizes(t, []string{"panel-close", "comfort:off", "down", "up", "slider", "mode:Quiet Night", "mode:eco"})
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	got := tessCalls(t)
	v, _ := tessera.Current()
	r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
	zones, _ := r.dash()
	for _, z := range zones {
		if z.ctl == "slider" {
			pt := z.r.Min.Add(z.r.Max).Div(2)
			d.tessHold(pt.X, pt.Y)
			d.tessMove(z.r.Max.X, pt.Y)
			if d.dashAdjust.value != 80 || len(got()) != 0 {
				t.Fatal("humidity preview")
			}
			d.tessRelease(z.r.Max.X, pt.Y)
		}
	}
	if c := got(); len(c) != 1 || c[0].Service != "humidifier.set_humidity" || c[0].Templates["humidity"] != "{{ 80 }}" {
		t.Fatal("humidity dial did not set its own bound on release")
	}
	l = tessOneControl(w, "eco", `{"current_temperature":49.4,"temperature":53.5,"min_temp":40,"max_temp":70,"target_temp_step":0.5,"temperature_unit":"°C","supported_features":15,"operation_list":["off","eco","electric","gas","heat_pump","high_demand","Performance"],"away_mode":"off"}`, `{"tap":"detail"}`, "")
	tessera.Preview(l, 4, 3)
	if !tessera.OpenPanel(0, w, l.Rev) {
		t.Fatal("missing water heater")
	}
	checkComfortSizes(t, []string{"panel-close", "comfort:off", "down", "up", "away:on", "away:off", "mode:Performance", "mode:eco"})
}

func TestTesseraClimateChoiceGroups(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	const id = "climate.demo"
	l := tessOneControl(id, "heat", `{"temperature":21,"current_temperature":19.4,"min_temp":10,"max_temp":32,"target_temp_step":1,"hvac_modes":["off","heat","heat_cool","cool","auto","fan_only","dry"],"supported_features":959,"fan_modes":["auto","low","high"],"swing_modes":["off","on"],"fan_mode":"low","swing_mode":"on"}`, `{}`, "")
	tessera.Preview(l, 4, 3)
	got := tessCalls(t)
	mode, _ := comfortMode("fan_only")
	if icon, word := comfortRole("fan"); icon == mode || word == "" {
		t.Fatal("speed indistinguishable from HVAC fan mode")
	}
	for _, size := range []image.Point{{800, 480}, {600, 1024}, {240, 240}} {
		if !tessera.OpenPanel(0, id, l.Rev) {
			t.Fatal("missing thermostat")
		}
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		d := &Display{r: r, poke: make(chan struct{}, 1)}
		rows := map[image.Point]int{}
		var up image.Rectangle
		var high dashTile
		for page := 0; page < 8; page++ {
			v, _ := tessera.Current()
			r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
			zones, _ := r.dash()
			var next, back dashTile
			speeds := map[int]int{}
			for _, z := range zones {
				switch {
				case strings.HasPrefix(z.ctl, "mode:"):
					rows[image.Pt(page, z.r.Min.Y)]++
					if z.r.Dx() < 2*z.r.Dy() {
						t.Fatalf("%v %s lacks room for a labeled mode", size, z.ctl)
					}
				case strings.HasPrefix(z.ctl, "fan:"):
					speeds[z.r.Min.Y]++
					if z.ctl == "fan:high" {
						high = z
					}
				case z.ctl == "up":
					if !up.Empty() && up != z.r {
						t.Fatalf("%v shifting target", size)
					}
					up = z.r
				case z.ctl == "panel-next":
					next = z
				case z.ctl == "panel-close":
					back = z
				}
			}
			for _, n := range speeds {
				if n != 3 {
					t.Fatalf("%v split speed row on page %d", size, page)
				}
			}
			if next.ctl == "" {
				d.tessTapZone(&back)
				break
			}
			d.tessTapZone(&next)
		}
		want := 2
		if size.X == 240 {
			want = 3
		}
		for _, n := range rows {
			if n != 6/want {
				t.Fatalf("%v unbalanced mode rows %v", size, rows)
			}
		}
		if len(rows) != want || high.ctl == "" || up.Empty() || tessera.PanelOpen() {
			t.Fatalf("%v unexpected rows %v or missing controls", size, rows)
		}
		d.tessTapZone(&high)
		l.Tiles[0].State = "unavailable"
		tessera.Preview(l, 4, 3)
		if tessera.OpenPanel(0, id, l.Rev) {
			t.Fatal("offline thermostat remained active")
		}
		d.tessTapZone(&high)
		if len(got()) != 0 {
			t.Fatal("navigation, cancellation or stale speed sent an action")
		}
		l.Tiles[0].State = "heat"
		tessera.Preview(l, 4, 3)
	}
}

func TestTesseraClimateLongLabel(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	// A distinguishing suffix must survive on a compact, single-key row.
	render := func(label string) []byte {
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, 185, 32)))
		c := tessInfo{paint: &r.paint, p: &tessera.Panel{}, pal: r.tessPalette()}
		c.climateButton(r.dst.Bounds(), infoKey{id: "fan:" + label, text: label})
		if len(c.zones) != 1 || c.zones[0].ctl != "fan:"+label {
			t.Fatal("label wrapping changed its raw option")
		}
		return r.dst.Pix
	}
	const prefix = "Slower than normal · Quiet mode "
	if bytes.Equal(render(prefix+"A"), render(prefix+"B")) {
		t.Fatal("long options render identically")
	}
}

func TestTesseraClimateNarrowTargets(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	if err := config.Set().Screen().Language("ru"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Set().Screen().Language("") })
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 240, 240)))
	c := tessInfo{paint: &r.paint}
	if names := c.climateTargetLabels(62); names != [2]string{fanWord("low"), fanWord("high")} {
		t.Fatal("missing compact pair", names)
	}
	if names := c.climateTargetLabels(220); names != [2]string{climateWord("low"), climateWord("high")} {
		t.Fatal("lost full target names", names)
	}
}
