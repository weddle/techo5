//go:build !dot && !spot

package display

import (
	"hash/crc32"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraVacuumSignals(t *testing.T) {
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	p := r.tessPalette()
	for state, name := range map[string]string{"cleaning": "mint", "returning": "mint", "error": "red"} {
		e := tessera.Placed{Entity: "vacuum.den", State: state, On: state == "cleaning"}
		if tessSignal(e, p, p.card) != tessLegible(swatches[name], p.card, p) {
			t.Errorf("wrong vacuum indicator for %s", state)
		}
	}
}

func TestTesseraDefaultColorsAreLocal(t *testing.T) {
	old := current()
	defer applyTheme(old)
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 480)))
	for _, name := range []string{config.DefaultTheme, "Walnut", "Slate", "Paper"} {
		if err := config.Set().Screen().Theme(name); err != nil {
			t.Fatal(err)
		}
		applyTheme(current())
		before := r.palette(dashboard.Theme{})
		p := r.tessPalette()
		if (p == before) == (name == config.DefaultTheme) || before != r.palette(dashboard.Theme{}) {
			t.Fatalf("Tessera changed the wrong colors for %s, skin %q", name, skin())
		}
		if colorContrast(p.text, p.card) < 4.5 || colorContrast(p.sub, p.card) < 4.5 {
			t.Errorf("low-contrast text for %s", name)
		}
	}
}

func TestTesseraStandardWeatherIsNotAnImplicitForecast(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	tile := tessera.Placed{Entity: "weather.home", Name: "Outside", Value: "11°C", Cols: 2, Rows: 1, Icon: "weather-cloudy"}
	frame := func() uint32 {
		clear(r.dst.Pix)
		r.tessTile(image.Rect(16, 60, 636, 281), tile, r.tessPalette(), dashAdjusting{}, time.Time{})
		return crc32.ChecksumIEEE(r.dst.Pix)
	}
	plain := frame()
	tile.Days = []tessera.Day{{Name: "Mon", High: 12, HasHigh: true}, {Name: "Tue", High: 15, HasHigh: true}}
	if frame() != plain {
		t.Fatal("received days changed the standard tile")
	}
	tile.Display = "forecast"
	if frame() == plain {
		t.Fatal("explicit forecast hidden")
	}
}

func TestTesseraSummaryStaysInsideCell(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	p := r.tessPalette()
	tile := tessera.Placed{Entity: "switch.office", Name: "Reading nook", Icon: "lightbulb", Value: "Off"}
	for _, size := range []image.Point{{104, 81}, {132, 280}, {296, 198}, {320, 77}, {641, 395}} {
		b := image.Rectangle{Min: image.Pt(50, 50), Max: size.Add(image.Pt(50, 50))}
		render := func() uint32 {
			clear(r.dst.Pix)
			cell := r.tessPaint(r.tessScale(b))
			cell.tessEntityRow(b, tile, p, p.card)
			for y := b.Min.Y - 8; y <= b.Max.Y+8; y++ {
				for x := b.Min.X - 8; x <= b.Max.X+8; x++ {
					if !image.Pt(x, y).In(b) && r.dst.RGBAAt(x, y).A != 0 {
						t.Fatalf("row exceeds %v at %d,%d", b, x, y)
					}
				}
			}
			return crc32.ChecksumIEEE(r.dst.Pix)
		}
		base := render()
		tile.On = true
		if render() == base {
			t.Errorf("active icon unchanged at %v", size)
		}
		tile.On = false
		tile.Value = ""
		if render() == base {
			t.Errorf("subtitle missing at %v", size)
		}
		tile.Value = "Off"
	}
}

func TestTesseraPlainFullPage(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	layout := tessOneControl("alarm_control_panel.den", "disarmed", "{}", `{"size":"full"}`, "{}")
	tile := tessera.Place(layout, 4, 3).Pages[0].Tiles[0]
	tile.Name = "House"
	if tile.Icon == "" || tile.Value == "" {
		t.Fatalf("test must include a badge and status: %+v", tile)
	}
	for _, size := range []image.Point{{1248, 723}, {780, 422}, {424, 693}, {1860, 200}, {206, 1820}, {187, 152}} {
		b := image.Rectangle{Max: size}.Add(image.Pt(8, 8))
		r := newRenderer(image.NewRGBA(b.Inset(-8)))
		p := r.tessPalette()
		paint := func(sample tessera.Placed) image.Rectangle {
			clear(r.dst.Pix)
			r.tessSummary(b, sample, p, p.card, dashAdjusting{})
			bounds := image.Rectangle{}
			for y := r.dst.Rect.Min.Y; y < r.dst.Rect.Max.Y; y++ {
				for x := r.dst.Rect.Min.X; x < r.dst.Rect.Max.X; x++ {
					if r.dst.RGBAAt(x, y).A != 0 {
						bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
					}
				}
			}
			if bounds.Empty() || !bounds.In(b) {
				t.Fatalf("%v invalid ink %v", size, bounds)
			}
			return bounds
		}
		with := paint(tile)
		hidden := tile
		hidden.Icon = ""
		without := paint(hidden)
		for _, painted := range []image.Rectangle{with, without} {
			if dx := painted.Min.X + painted.Max.X - b.Min.X - b.Max.X; dx < -12 || dx > 12 {
				t.Errorf("full page %v: label or badge off center: %v", size, painted)
			}
			if dy := painted.Min.Y + painted.Max.Y - b.Min.Y - b.Max.Y; dy < -32 || dy > 32 {
				t.Errorf("full page %v: unused space above or below label: %v", size, painted)
			}
		}
		if with.Dy() < without.Dy()+min(20, b.Dy()/8) {
			t.Errorf("%v: no badge above the title: with %v, without %v", size, with, without)
		}
	}
}

func TestTesseraFullActionHeader(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	layout := tessOneControl("input_boolean.den", "on", "{}", `{"controls":"toggle","size":"full"}`, "{}")
	tile := tessera.Place(layout, 4, 3).Pages[0].Tiles[0]
	header := image.Rect(40, 120, 1240, 510)
	paint := func(tile tessera.Placed) image.Rectangle {
		return inkBounds(1280, 800, func(r *renderer) {
			p := r.tessPalette()
			r.tessKeyHeader(header, tile, p, p.card, dashAdjusting{}, time.Time{})
		})
	}
	with := paint(tile)
	tile.Icon = ""
	without := paint(tile)
	for _, b := range []image.Rectangle{with, without} {
		if b.Empty() || !b.In(header) || abs(b.Min.X+b.Max.X-header.Min.X-header.Max.X) > 12 ||
			abs(b.Min.Y+b.Max.Y-header.Min.Y-header.Max.Y) > 32 {
			t.Errorf("heading %v not centered inside %v", b, header)
		}
	}
	if with.Dy() <= without.Dy() {
		t.Errorf("hidden badge still takes space: %v vs %v", with, without)
	}
	tile.FullPage = false
	if b := paint(tile); b.Min.X > header.Min.X+16 {
		t.Errorf("large span changed to full-page layout: %v", b)
	}
}

func TestTesseraStackedStatus(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, tc := range []struct{ entity, state string }{
		{"alarm_control_panel.home", "armed_home"}, {"binary_sensor.gate", "off"},
		{"lock.gate", "locked"}, {"person.demo", "home"}, {"sensor.office", "642"},
	} {
		for _, size := range []string{"square", "tall"} {
			layout := tessOneControl(tc.entity, tc.state, "{}", `{"size":"`+size+`","tap":"none"}`, "{}")
			tile := tessera.Place(layout, 4, 3).Pages[0].Tiles[0]
			tile.Name = "Hall"
			box := image.Rect(0, 0, 618, 478)
			if size == "tall" {
				box.Max.X = 301
			}
			if !tile.Passive || tile.Value == "" || tile.Icon == "" {
				t.Fatalf("expected passive status for %s, got %+v", tc.entity, tile)
			}
			render := func() image.Rectangle {
				return inkBounds(box.Dx(), box.Dy(), func(r *renderer) {
					p := r.tessPalette()
					r.tessSummary(box, tile, p, p.card, dashAdjusting{})
				})
			}
			visible := render()
			tile.Icon = ""
			hidden := render()
			for _, ink := range []image.Rectangle{visible, hidden} {
				if ink.Empty() || abs(ink.Min.X+ink.Max.X-box.Dx()) > 12 || abs(ink.Min.Y+ink.Max.Y-box.Dy()) > 32 {
					t.Errorf("%s %s: status off center in %v: %v", tc.entity, size, box, ink)
				}
			}
			if visible.Dy()-hidden.Dy() < min(box.Dx(), box.Dy())/3 || hidden.Dy() < 56 {
				t.Errorf("%s %s: badge and labels do not fill the center: %v vs %v", tc.entity, size, visible, hidden)
			}
		}
	}
}

func TestTesseraStackedLabelsKeepTheirEndings(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 570, 323)))
	p := r.tessPalette()
	tile := tessera.Placed{Entity: "switch.entry", Rows: 2, Cols: 2, Icon: "toggle-switch", Value: "On"}
	render := func(suffix string) uint32 {
		clear(r.dst.Pix)
		tile.Name = "Entrée éclairée près de l’escalier et de la porte du " + suffix
		r.tessFullSummary(r.dst.Bounds(), tile, p, p.card)
		return crc32.ChecksumIEEE(r.dst.Pix)
	}
	if render("jardin") == render("garage") {
		t.Fatal("the heading lost the part that distinguishes these switches")
	}
}

func TestTesseraStackedSummaryScope(t *testing.T) {
	box := image.Rect(0, 0, 570, 323)
	for _, tile := range []tessera.Placed{
		{Entity: "switch.room", Rows: 1},
		{Entity: "switch.room", Rows: 2, Confirm: true},
		{Entity: "switch.room", Rows: 2, Display: "watch"},
		{Entity: "sensor.room", Rows: 2, Face: &tessera.Face{Kind: "meter"}},
		{Entity: "light.room", Rows: 2},
		{Entity: "screen.button", Rows: 2},
	} {
		if tessRoomySummary(box, tile) {
			t.Errorf("unexpected plain heading for %s %q", tile.Entity, tile.Display)
		}
	}
}
