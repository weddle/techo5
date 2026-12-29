//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraShortControlHeadings(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	// Change only the trailing number. A clipped caption paints exactly the
	// same pixels, even though the control below it still works.
	for _, tc := range []struct {
		entity, name, controls, state, attrs, extras, first, last string
		width, height, keys                                       int
	}{
		{"cover.room", "Cover", "buttons", "open", blindMotion, "", "Open · 60%", "Open · 70%", 116, 105, 3},
		{"cover.room", "Cover", "tilt", "open", blindMotion, "", "Open · 60%", "Open · 70%", 116, 109, 1},
		{"vacuum.room", "Vacuum", "buttons", "docked", `{"supported_features":8192}`, `{"bat":84}`, "Docked · 84%", "Docked · 94%", 116, 105, 1},
		{"cover.room", "Cover", "buttons_tilt", "open", blindMotion, "", "Open · 60%", "Open · 70%", 116, 141, 4},
		{"cover.room", "Cover", "buttons_tilt", "open", blindMotion, "", "Open · 60%", "Open · 70%", 234, 153, 4},
		{"light.room", "Light", "presets", "on", `{"brightness":128,"supported_color_modes":["hs"]}`, "", "50%", "75%", 116, 141, 4},
	} {
		options := `{"controls":"` + tc.controls + `"}`
		if tc.controls == "presets" {
			options = `{"controls":"presets","presets":[{"b":10},{"b":25},{"b":50},{"b":75}]}`
		}
		l := tessOneControl(tc.entity, tc.state, tc.attrs, options, tc.extras)
		q := tessera.Place(l, 2, 2).Pages[0].Tiles[0]
		q.Name = tc.name
		b := image.Rect(0, 0, tc.width, tc.height)
		r := newRenderer(image.NewRGBA(b))
		p := r.tessPaint(r.tessScale(b))
		draw := func(value string) []byte {
			clear(r.dst.Pix)
			q.Value = value
			if q.Lamp != nil && value == tc.last {
				q.Lamp.Brightness = 75
			}
			zones := p.tessTile(b, q, p.tessPalette(), dashAdjusting{}, time.Time{})
			if len(zones) != tc.keys {
				t.Fatalf("%s: %d keys, want %d", tc.controls, len(zones), tc.keys)
			}
			end := b.Max.Y
			for _, key := range zones {
				if !key.r.In(b) || min(key.r.Dx(), key.r.Dy()) < tessMinKey {
					t.Fatalf("%s: key at %v", tc.controls, key.r)
				}
				end = min(end, key.r.Min.Y)
			}
			return bytes.Clone(r.dst.Pix[:end*r.dst.Stride])
		}
		if bytes.Equal(draw(tc.first), draw(tc.last)) {
			t.Errorf("%s %s %v lost reading", tc.name, tc.controls, b.Size())
		}
	}
}

func TestTesseraNarrowMeasuredHeading(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, tc := range []struct {
		h                  int
		a, b, iconA, iconB string
	}{
		{146, "Eco · 120°", "Eco · 130°", "water-boiler", "water-boiler"},
		// A taller tile leaves room for a larger title. Its subtitle
		// still needs enough width for the last digit of the target.
		{160, "Eco · 120°", "Eco · 121°", "water-boiler", "water-boiler"},
		{160, "Eco · 120,5°", "Eco · 120,7°", "water-boiler", "water-boiler"},
		{160, "Electric · 120,5°", "Electric · 120,7°", "water-boiler", "water-boiler"},
		{160, "Electric · 120,5°", "Electric · 120,7°", "", ""},
		{160, "Heat/Cool · 18,5–24,5°", "Heat/Cool · 18,5–24,7°", "thermostat", "thermostat"},
		{102, "High demand · 126,75°", "High demand · 126,78°", "water-boiler", "water-boiler"},
		{160, "Eco · 120°", "Eco · 120°", "water-boiler", ""},
		{80, "Eco", "Eco", "water-boiler", ""},
		{80, "Eco", "Off", "water-boiler", "water-boiler"},
	} {
		b := image.Rect(0, 0, 104, tc.h)
		r := newRenderer(image.NewRGBA(b))
		p := r.tessPaint(r.tessScale(image.Rect(0, 0, 116, 292)))
		pal := p.tessPalette()
		draw := func(value, icon string) []byte {
			clear(r.dst.Pix)
			q := tessera.Placed{Entity: "water_heater.room", Name: "Water Heater", Value: value, Icon: icon, State: "eco"}
			p.tessMeasuredHeader(b, q, "118°F", pal, pal.card)
			return bytes.Clone(r.dst.Pix)
		}
		if bytes.Equal(draw(tc.a, tc.iconA), draw(tc.b, tc.iconB)) {
			t.Errorf("%d high: %q/%q and %q/%q look alike", tc.h, tc.a, tc.iconA, tc.b, tc.iconB)
		}
	}
}

func TestTesseraShortMeasuredUnits(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	b := image.Rect(0, 0, 104, 96)
	r := newRenderer(image.NewRGBA(b))
	p := r.tessPaint(r.tessScale(image.Rect(0, 0, 116, 308)))
	pal := p.tessPalette()
	q := tessera.Placed{Entity: "climate.room", Name: "Climate", Value: "Heat", Icon: "thermostat", State: "heat"}
	draw := func(reading string) []byte {
		clear(r.dst.Pix)
		p.tessMeasuredHeader(b, q, reading, pal, pal.card)
		return bytes.Clone(r.dst.Pix)
	}
	if bytes.Equal(draw("-10,25°C"), draw("-10,25°F")) {
		t.Error("current reading lost its temperature unit")
	}
}

func TestTesseraWideMeasuredHeading(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, tc := range []struct {
		w, h, scale       int
		icon, first, last string
	}{
		{171, 184, 1024, "water-boiler", "Electric · 129.5°", "Electric · 129.7°"},
		{198, 291, 1380, "water-boiler", "Eco · 120,5°", "Eco · 120,7°"},
		{198, 291, 1380, "water-boiler", "Electric · 120°", "Electric · 121°"},
		{320, 390, 1920, "water-boiler", "High demand · 126,75°", "High demand · 126,78°"},
		{181, 115, 960, "water-boiler", "High demand · 126,75°", "High demand · 126,78°"},
		{171, 184, 1024, "", "High demand · 126,75°", "High demand · 126,78°"},
	} {
		b := image.Rect(0, 0, tc.w, tc.h)
		r := newRenderer(image.NewRGBA(b))
		p := r.tessPaint(tc.scale)
		pal := p.tessPalette()
		current := 118.0
		q := tessera.Placed{Entity: "water_heater.room", Name: "Water Heater", Icon: tc.icon, Controls: []string{"mode"}}
		q.Comfort, q.AutoCaption = &tessera.ComfortCard{Current: &current}, true
		draw := func(value string) []byte {
			clear(r.dst.Pix)
			q.Value = value
			p.tessMeasuredHeader(b, q, "118°F", pal, pal.card)
			return bytes.Clone(r.dst.Pix)
		}
		first, last := draw(tc.first), draw(tc.last)
		// Only the last digit of the target changed. It belongs in the
		// heading beside the badge, above the separate current reading.
		end := min(140, tc.h*38/100) * r.dst.Stride
		if bytes.Equal(first[:end], last[:end]) || !bytes.Equal(first[end:], last[end:]) {
			t.Errorf("%v: %q and %q must differ only above the reading", b.Size(), tc.first, tc.last)
		}
	}
}
