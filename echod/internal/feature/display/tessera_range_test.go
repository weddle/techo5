//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

const tessRangeData = `{"supported_features":2,"min_temp":10,"max_temp":32,"target_temp_step":0.5,"target_temp_low":18.5,"target_temp_high":24.5,"current_temperature":21,"hvac_modes":["heat_cool","heat","cool","off"]}`

func TestTesseraRangeTap(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	l := tessOneControl("climate.room", "heat_cool", tessRangeData, `{"size":"square","controls":"setpoint_mode"}`, "")
	tessera.Preview(l, 4, 3)
	got := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	button := func(id string) dashTile {
		t.Helper()
		v, _ := tessera.Current()
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
		zones, _ := r.dash()
		for _, z := range zones {
			if z.ctl == id {
				if min(z.r.Dx(), z.r.Dy()) < 40 {
					t.Fatalf("%s too small on Crown %v", id, z.r)
				}
				return z
			}
		}
		t.Fatalf("missing %s", id)
		return dashTile{}
	}
	tap := func(z dashTile) {
		pt := z.r.Min.Add(z.r.Max).Div(2)
		d.tessTap(pt.X, pt.Y)
	}
	low := button("range-up")
	tap(button("range-switch"))
	high := button("range-up")
	if low.sameTessZone(&high) || high.tessRange == nil || !high.tessRange.Cooling {
		t.Fatal("tap did not isolate targets")
	}
	d.tessTapZone(&low)
	if len(got()) != 0 {
		t.Fatal("switching ends or releasing an old key sent a request")
	}
	tap(button("range-down"))
	tap(button("range-switch"))
	tap(button("range-up"))
	tap(button("mode:heat"))
	if calls := got(); len(calls) != 3 || calls[0].Templates["target_temp_high"] != "{{ 24 }}" || calls[1].Templates["target_temp_low"] != "{{ 19 }}" || calls[1].Templates["target_temp_high"] != "{{ 24 }}" || calls[2].Data["hvac_mode"] != "heat" {
		t.Fatalf("unexpected commands %v", calls)
	}
}

func TestTesseraRangeFit(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	for _, tc := range []struct {
		size, controls string
		w, h           int
		compact        bool
	}{
		{"wide", "setpoint", 618, 215, false},
		{"square", "setpoint_mode", 618, 429, false},
		{"wide", "setpoint", 456, 162, false},
		{"square", "setpoint_mode", 440, 308, false},
		{"full", "setpoint_mode", 1280, 700, false},
		{"2x1", "setpoint", 286, 110, false},
		{"tall", "setpoint", 106, 220, true},
		{"tall", "setpoint_mode", 104, 162, true},
	} {
		b := image.Rect(0, 0, tc.w, tc.h)
		r := newRenderer(image.NewRGBA(b))
		for _, data := range []string{tessRangeData, strings.NewReplacer(`"min_temp":10`, `"min_temp":55`, `"max_temp":32`, `"max_temp":99`, "18.5", "68.5", "24.5", "78.5").Replace(tessRangeData)} {
			l := tessOneControl("climate.room", "heat_cool", data, `{"size":"`+tc.size+`","controls":"`+tc.controls+`"}`, "")
			p := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
			zones := r.tessTile(b, p, r.tessPalette(), dashAdjusting{}, time.Now())
			hits := map[string]bool{}
			for i, z := range zones {
				if !z.r.In(b) || min(z.r.Dx(), z.r.Dy()) < tessMinKey {
					t.Errorf("bad %s hit %v in %v", z.ctl, z.r, b)
				}
				for _, other := range zones[:i] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%s overlaps %s", z.ctl, other.ctl)
					}
				}
				hits[z.ctl] = true
			}
			if tc.compact {
				if len(zones) != 1 || !hits[tessMore] {
					t.Errorf("missing narrow disclosure %v: %v", b, hits)
				}
				continue
			}
			for _, key := range []string{"range-down", "range-switch", "range-up"} {
				if !hits[key] {
					t.Errorf("missing %s at %v: %v", key, b, hits)
				}
			}
			if tc.controls == "setpoint_mode" && (!hits["mode:heat"] || !hits["mode:heat_cool"] || !hits["mode:cool"] || !hits["mode:off"]) {
				t.Errorf("missing mode row %v: %v", b, hits)
			}
		}
	}
}

func TestTesseraPopupRangeIdentity(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	const id = "climate.room"
	got := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	plus := func(attrs string) dashTile {
		t.Helper()
		l := tessOneControl(id, "heat_cool", attrs, `{"tap":"detail","inline":"none"}`, "")
		tessera.Preview(l, 4, 3)
		if !tessera.OpenPanel(0, id, l.Rev) {
			t.Fatal("missing detail card")
		}
		v, _ := tessera.Current()
		if v.Panel.Tile.Comfort.Stepper != nil {
			t.Fatal("unexpected inline stepper")
		}
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
		zones, _ := r.dash()
		for _, z := range zones {
			if z.ctl == "range:low:up" {
				return z
			}
		}
		t.Fatal("missing low plus")
		return dashTile{}
	}
	before := plus(tessRangeData)
	after := plus(strings.Replace(tessRangeData, "24.5", "26.5", 1))
	d.tessTapZone(&before)
	if before.sameTessZone(&after) || len(got()) != 0 {
		t.Fatal("popup tap survived a change to the other target")
	}
	d.tessTapZone(&after)
	if len(got()) != 1 || got()[0].Templates["target_temp_low"] != "{{ 19 }}" || got()[0].Templates["target_temp_high"] != "{{ 26.5 }}" {
		t.Fatal("current detail-only range did not step")
	}
}
