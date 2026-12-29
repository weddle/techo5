//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

const blindMotion = `{"device_class":"blind","current_position":60,"current_tilt_position":35,"supported_features":255}`

func TestTesseraWindowGeometry(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	boxes := []image.Point{{104, 162}, {208, 162}, {378, 268}, {620, 480}, {278, 630}, {128, 1024}, {1580, 172}, {960, 780}}
	for _, tc := range []struct {
		a, o     string
		expected []string
	}{
		{blindMotion, `{"controls":"buttons_tilt"}`, []string{"position", "tilt", "open", "stop", "close"}},
		{blindMotion, `{"controls":"position_tilt","inline":"none"}`, []string{"position", "tilt"}},
		{blindMotion, `{"controls":"buttons_tilt","inline":"none"}`, []string{"tilt", "open", "stop", "close"}},
		{blindMotion, `{"controls":"tilt","tilt_open":"50"}`, []string{"tilt"}},
		{`{"device_class":"blind","current_position":100,"current_tilt_position":20,"supported_features":11}`, `{"controls":"buttons_tilt"}`, []string{"disabled:open", "stop", "close"}},
		{`{"device_class":"gate","current_position":60,"current_tilt_position":20,"supported_features":255}`, `{"controls":"buttons_tilt","cover_kind":"blind"}`, []string{"open", "stop", "close"}},
	} {
		p := tessera.Place(tessOneControl("cover.test", "open", tc.a, tc.o, ""), 4, 3).Pages[0].Tiles[0]
		p.Rows = 2
		for _, size := range boxes {
			frame := image.NewRGBA(image.Rectangle{Max: size.Add(image.Pt(8, 8))})
			r := newRenderer(frame)
			box := frame.Bounds().Inset(4)
			zones, ok := r.tessCompactKeys(box, p, r.palette(dashboard.Theme{}), swatches["gray"], dashAdjusting{}, tessControlRows(p), time.Time{})
			var names []string
			for j, z := range zones {
				if !z.r.In(box) || min(z.r.Dx(), z.r.Dy()) < tessMinKey {
					t.Errorf("%v %s: bad touch box %v", size, z.ctl, z.r)
				}
				for _, other := range zones[:j] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%v: overlapping control %v and %v", size, z.r, other.r)
					}
				}
				id := z.ctl
				if z.adjust != nil {
					id = z.adjust.Kind
					if !z.tessVertical || z.tessTrack.Empty() || !z.tessTrack.In(z.r) ||
						z.tessSlide(image.Point{}, 0, z.tessTrack.Min.Y) != 100 || z.tessSlide(image.Point{}, 0, z.tessTrack.Max.Y-1) != 0 {
						t.Errorf("%v %s: bad vertical track %v", size, id, z.tessTrack)
					}
				}
				names = append(names, id)
			}
			if !ok || !slices.Equal(names, tc.expected) {
				t.Errorf("%v %s: got %v, expected %v", size, tc.o, names, tc.expected)
			}
		}
	}
}

func TestTesseraWindowDispatch(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("cover.test", "open", blindMotion, `{"size":"square","controls":"buttons_tilt"}`, "")
	tessera.Preview(l, 4, 3)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	calls := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	v, _ := tessera.Current()
	r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
	zones, _ := r.dash()
	for _, z := range zones {
		if z.ctl != "slider" || z.adjust == nil {
			continue
		}
		pt := z.r.Min.Add(z.r.Max).Div(2)
		before := len(calls())
		d.tessTap(pt.X, pt.Y)
		d.tessHold(pt.X, pt.Y)
		d.tessMove(pt.X+48, pt.Y)
		d.tessRelease(pt.X+48, pt.Y)
		d.tessHold(pt.X, pt.Y)
		d.tessMove(pt.X, z.r.Min.Y)
		if d.dashAdjust.kind != z.adjust.Kind || d.dashAdjust.value != 100 || len(calls()) != before {
			t.Error("wrong control or early dispatch")
		}
		d.tessRelease(pt.X, z.r.Min.Y)
		service := "cover.set_cover_position"
		if z.adjust.Kind == "tilt" {
			service = "cover.set_cover_tilt_position"
		}
		if sent := calls(); len(sent) != before+1 || sent[before].Service != service || sent[before].Data["entity_id"] != "cover.test" {
			t.Errorf("wrong service for %s: %+v", z.adjust.Kind, sent)
		}
	}
	if len(calls()) != 2 {
		t.Errorf("expected position and tilt, got %d actions", len(calls()))
	}
}

func TestTesseraWindowStrips(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config"))
	for _, tc := range []struct {
		size, controls string
		w, h           int
		vertical       bool
	}{
		{"single", "position_tilt", 104, 81, false},
		{"single", "position_tilt", 300, 230, false},
		{"wide", "position_tilt", 618, 232, true},
		{"3x1", "position", 650, 145, true},
		{"4x1", "tilt", 960, 143, true},
		{"wide", "buttons_tilt", 480, 188, false},
	} {
		p := tessera.Place(tessOneControl("cover.test", "open", blindMotion, `{"controls":"`+tc.controls+`","size":"`+tc.size+`"}`, ""), 4, 3).Pages[0].Tiles[0]
		b := image.Rect(0, 0, tc.w, tc.h)
		r := newRenderer(image.NewRGBA(b))
		keys := r.tessTile(b, p, r.tessPalette(), dashAdjusting{}, time.Time{})
		var kinds []string
		for i, z := range keys {
			if z.adjust == nil {
				continue
			}
			kinds = append(kinds, z.adjust.Kind)
			tr := z.tessTrack
			if !tr.In(z.r) || tr.Empty() || !z.r.In(b) || z.tessVertical != tc.vertical || z.tessSlide(image.Point{}, tr.Min.X, tr.Max.Y-1) != 0 || z.tessSlide(image.Point{}, tr.Max.X-1, tr.Min.Y) != 100 {
				t.Errorf("%s %s %s lacks an accurate track: %v", tc.size, tc.controls, z.adjust.Kind, tr)
			}
			for _, prev := range keys[:i] {
				if prev.r.Overlaps(z.r) {
					t.Error("overlapping controls")
				}
			}
		}
		want := []string{tc.controls}
		if tc.controls == "position_tilt" {
			want = []string{"position", "tilt"}
		}
		if tc.controls == "buttons_tilt" {
			want = []string{"tilt"}
		}
		if !slices.Equal(kinds, want) {
			t.Errorf("%s %s sliders %v, want %v", tc.size, tc.controls, kinds, want)
		}
	}
}

func TestTesseraWindowTravel(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config"))
	for _, tc := range []struct {
		kind, closes string
		vertical     bool
		reverse      []bool
	}{
		{"blind", "top", true, []bool{false}},
		{"blind", "bottom", true, []bool{true}},
		{"awning", "top", true, []bool{true}},
		{"curtain", "left", false, []bool{true}},
		{"curtain", "right", false, []bool{false}},
		{"curtain", "sides", false, []bool{true, false}},
	} {
		for _, size := range []string{"wide", "square"} {
			o := `{"controls":"position_tilt","size":"` + size + `","cover_kind":"` + tc.kind + `","closes":"` + tc.closes + `","tilt_open":"50"}`
			p := tessera.Place(tessOneControl("cover.test", "open", blindMotion, o, ""), 4, 3).Pages[0].Tiles[0]
			b := image.Rect(0, 0, 580, p.Rows*200)
			r := newRenderer(image.NewRGBA(b))
			zones, ok := r.tessWindowTile(b, p, r.tessPalette(), swatches["gray"], dashAdjusting{}, tessControlRows(p), time.Time{})
			if !ok || len(zones) != len(tc.reverse)+1 {
				t.Fatal(size, tc.kind, tc.closes, "lost controls")
			}
			for i, z := range zones {
				track := z.tessTrack
				lo := z.tessSlide(image.Point{}, track.Min.X, track.Max.Y-1)
				hi := z.tessSlide(image.Point{}, track.Max.X-1, track.Min.Y)
				if track.Empty() || !track.In(z.r) || !z.r.In(b) {
					t.Fatal("unreachable grip", size, tc, z)
				}
				if i == len(tc.reverse) {
					if z.adjust.Kind != "tilt" || z.adjust.Value != 35 || !z.tessVertical || lo != 0 || hi != 100 || p.Face.Window.Tilt != 70 || windowTiltAngle(p, 50) != 0 || windowTiltAngle(p, 75) >= 0 {
						t.Fatal("tilt calibration changed the motor scale", size, tc, z)
					}
					continue
				}
				if tc.reverse[i] {
					lo, hi = hi, lo
				}
				if z.adjust.Kind != "position" || z.tessVertical != tc.vertical || lo != 0 || hi != 100 {
					t.Fatal("wrong direction", size, tc, z)
				}
			}
		}
	}
}
