//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraWindowCard(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	const id = "cover.window"
	for _, tc := range []struct {
		attrs, options   string
		positions, tilts int
	}{
		{blindMotion, `{"tilt_open":"50","inline":"none"}`, 1, 1},
		{blindMotion, `{"closes":"sides","cover_kind":"curtain","fabric":"green"}`, 2, 1},
		{blindMotion, `{"cover_look":"flat","closes":"bottom"}`, 1, 1},
		{`{"device_class":"garage","supported_features":255,"current_position":25,"current_tilt_position":40,"battery_level":13}`, `{"cover_kind":"blind"}`, 0, 0},
		{`{"device_class":"gate","supported_features":3}`, `{}`, 0, 0},
		{`{"device_class":"blind","supported_features":128,"current_tilt_position":100}`, `{}`, 0, 1},
		{`{"device_class":"blind","supported_features":112,"current_tilt_position":50}`, `{}`, 0, 0},
	} {
		l := tessOneControl(id, "open", tc.attrs, tc.options, "")
		tessera.Preview(l, 4, 3)
		if !tessera.OpenPanel(0, id, l.Rev) {
			t.Fatalf("missing cover panel %s", tc.attrs)
		}
		v, _ := tessera.Current()
		for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {1280, 800}, {800, 480}, {960, 480}, {1024, 600}, {1920, 1080}, {600, 1024}, {768, 1280}, {800, 1280}} {
			frame := image.NewRGBA(image.Rectangle{Max: sz})
			r := newRenderer(frame)
			r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
			zones, _ := r.dash()
			adjusted := map[string]int{}
			for j, z := range zones {
				if !z.tessPanel || z.ctl == "" || z.tessRev != l.Rev || z.entity != id || !z.r.In(frame.Bounds()) || min(z.r.Dx(), z.r.Dy()) < 24 {
					t.Fatalf("%v bad control %s %v", sz, z.ctl, z.r)
				}
				for _, prev := range zones[:j] {
					if prev.r.Overlaps(z.r) {
						t.Errorf("%v %s overlaps %s", sz, prev.ctl, z.ctl)
					}
				}
				if z.adjust == nil {
					continue
				}
				adjusted[z.adjust.Kind]++
				track := z.tessTrack
				if track.Empty() || !track.In(z.r) {
					t.Errorf("%v invalid motor track %v in %v", sz, track, z.r)
				}
				start := z.tessSlide(image.Point{}, track.Min.X, track.Max.Y-1)
				end := z.tessSlide(image.Point{}, track.Max.X-1, track.Min.Y)
				if z.tessReverse {
					start, end = end, start
				}
				if start != 0 || end != 100 {
					t.Errorf("%v lost travel %v..%v", sz, start, end)
				}
				if !z.tessVertical && (tc.positions != 2 || z.adjust.Kind != "position" || z.tessReverse != (adjusted["position"] == 1)) {
					t.Error("a split curtain has opposing horizontal tracks")
				}
			}
			if adjusted["position"] != tc.positions || adjusted["tilt"] != tc.tilts {
				t.Errorf("%v %s wrong motors %v", sz, tc.attrs, adjusted)
			}
		}
	}
}

func TestTesseraWindowCardTouches(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	sent := tessCalls(t)
	const id = "cover.demo"
	open := func(state, attrs, options string) {
		t.Helper()
		l := tessOneControl(id, state, attrs, options, "")
		tessera.Preview(l, 4, 3)
		if !tessera.OpenPanel(0, id, l.Rev) {
			t.Fatal("missing detail")
		}
	}
	find := func(key string) dashTile {
		t.Helper()
		v, _ := tessera.Current()
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
		zones, _ := r.dash()
		for _, z := range zones {
			if z.ctl == key || z.adjust != nil && z.adjust.Kind == key {
				return z
			}
		}
		t.Fatalf("missing %s", key)
		return dashTile{}
	}
	tap := func(k string) { z := find(k); pt := z.r.Min.Add(z.r.Max).Div(2); d.tessTap(pt.X, pt.Y) }
	open("opening", blindMotion, `{"cover_kind":"curtain","tilt_open":"50","inline":"none"}`)
	for i, kind := range []string{"position", "tilt"} {
		z := find(kind)
		pt := z.r.Min.Add(z.r.Max).Div(2)
		end := pt
		if z.tessVertical {
			end.Y = z.tessTrack.Min.Y
		} else {
			end.X = z.tessTrack.Min.X
		}
		d.tessHold(pt.X, pt.Y)
		d.tessMove(end.X, end.Y)
		if d.dashAdjust.kind != kind || d.dashAdjust.value != 100 || len(sent()) != i {
			t.Fatalf("bad preview for %s: got %s %v, %d calls", kind, d.dashAdjust.kind, d.dashAdjust.value, len(sent()))
		}
		d.tessRelease(end.X, end.Y)
	}
	if c := sent(); len(c) != 2 || c[0].Service != "cover.set_cover_position" || c[0].Templates["position"] != "{{ 100 }}" || c[1].Service != "cover.set_cover_tilt_position" || c[1].Templates["tilt_position"] != "{{ 100 }}" {
		t.Fatalf("wrong commands %v", c)
	}
	open("closed", `{"device_class":"door","current_position":0,"supported_features":15}`, `{"cover_kind":"blind"}`)
	tap("disabled:close")
	tap("open")
	if v, _ := tessera.Current(); len(sent()) != 2 || !v.Panel.Tile.Confirm {
		t.Fatal("missing confirmation")
	}
	tap("panel-close")
	open("closed", `{"device_class":"gate","current_position":0,"supported_features":15}`, `{}`)
	synctest.Test(t, func(t *testing.T) {
		tap("open")
		if len(sent()) != 2 {
			t.Fatal("reused a confirmation")
		}
		synctest.Sleep(600 * time.Millisecond) // advance only the virtual clock
		tap("open")
		if c := sent(); len(c) != 3 || c[2].Service != "cover.open_cover" || c[2].Data["entity_id"] != id {
			t.Fatalf("wrong gate action %v", c)
		}
	})
}

func TestTesseraWindowStatusOnly(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	const id = "cover.plain"
	for _, attrs := range []string{
		`{"device_class":"shade","supported_features":0}`,
		`{"device_class":"blind","supported_features":0,"current_position":0,"current_tilt_position":60,"battery_level":20}`,
	} {
		l := tessOneControl(id, "closed", attrs, "{}", "")
		tessera.Preview(l, 4, 3)
		if !tessera.OpenPanel(0, id, l.Rev) {
			t.Fatal("no status card")
		}
		v, _ := tessera.Current()
		for _, sz := range []image.Point{{240, 240}, {1920, 240}, {240, 1920}, {1280, 800}} {
			r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
			r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
			z, _ := r.dash()
			if len(z) != 1 || z[0].ctl != "panel-close" || z[0].adjust != nil || !z[0].tessPanel {
				t.Errorf("%v: unexpected status controls: %v", sz, z)
			}
		}
	}
}
