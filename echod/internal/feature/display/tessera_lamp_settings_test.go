//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func fixtureLampMenu() *tessera.LampSettings {
	return &tessera.LampSettings{Scope: 74, Rows: []tessera.LampSetting{
		{Kind: "effect", Current: "Aurora", Icon: "creation"},
		{Kind: "select", Name: "Palette", Current: "Sunrise"},
		{Kind: "select", Name: "Playlist", Current: "Night"},
		{Kind: "select", Name: "Preset", Current: "Amber"},
		{Kind: "number", Name: "Speed", Min: 5, Max: 105, Step: 5, Value: 35},
		{Kind: "number", Name: "Intensity", Min: 0, Max: 1, Step: .2, Value: .4},
	}}
}

func checkLampInputs(t *testing.T, r *renderer, v *lampView) {
	t.Helper()
	r.tessLampSheet(v)
	if !r.colorCard.In(r.dst.Rect) {
		t.Fatal("clipped card")
	}
	for i, z := range r.colorZones {
		if !z.r.In(r.colorCard) || min(z.r.Dx(), z.r.Dy()) < tessMinKey || z.lamp != v.owner {
			t.Fatalf("%v clipped light target %+v", r.dst.Rect, z)
		}
		for _, other := range r.colorZones[:i] {
			if z.r.Overlaps(other.r) {
				t.Fatal("overlapping lamp controls", z, other)
			}
		}
	}
}

func TestTesseraLampSettingsSizes(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, sz := range placeSizes {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		v := groupLampView(2)
		v.menu = fixtureLampMenu()
		checkLampInputs(t, r, v)
		enabled := map[int]bool{}
		for _, z := range r.colorZones {
			enabled[z.kind] = true
		}
		if !enabled[lampPartMembers] || !enabled[lampPartSettings] || !enabled[lampPartBrightness] {
			t.Fatal("parent lost controls", sz)
		}
		v.settings = true
		visible := map[int]bool{}
		for v.page = 0; v.page < 6; v.page++ {
			checkLampInputs(t, r, v)
			next := false
			for _, z := range r.colorZones {
				switch z.kind {
				case colorPartDone:
				case lampPartSetting, lampPartNumber:
					row := int(z.value)
					if visible[row] || z.key != lampMenuKey(v.menu, 0) || (row >= 4) != (z.kind == lampPartNumber) {
						t.Fatal("wrong row", row)
					}
					visible[row] = true
					if row == 5 {
						for _, tc := range []struct {
							x      int
							expect float64
						}{{z.r.Min.X, 0}, {z.r.Min.X + z.r.Dx()*3/4, .8}, {z.r.Max.X - 1, 1}} {
							if pos, ok := settingAt(v.menu, z, tc.x); !ok || pos != tc.expect {
								t.Fatal("decimal step", sz, tc, pos)
							}
						}
						z.key = "old"
						if _, ok := settingAt(v.menu, z, z.r.Min.X); ok {
							t.Fatal("stale slider")
						}
					}
				case lampPartSettingPage:
					next = next || int(z.value) == v.page+1
				default:
					t.Fatal("underlying lamp key visible", sz, z)
				}
			}
			if !next {
				break
			}
		}
		if len(visible) != 6 {
			t.Fatal("missing linked settings", sz, visible)
		}
		v.page = 0
		v.picker = new(tessera.LampPicker)
		v.choices = tessera.LampChoices{ID: 7}
		for i := range 356 {
			v.choices.Names = append(v.choices.Names, fmt.Sprintf("Pattern %03d", i))
		}
		checkLampInputs(t, r, v)
		last := 0
		for _, z := range r.colorZones {
			if z.kind == lampPartConfirm {
				t.Fatal("unselected option was confirmable")
			}
			if z.kind == lampPartSettingPage {
				last = max(last, int(z.value))
			}
		}
		if last == 0 {
			t.Fatal("no final page")
		}
		v.chosen = len(v.choices.Names)
		checkLampInputs(t, r, v)
		for _, z := range r.colorZones {
			if z.kind == lampPartConfirm {
				t.Fatal("invisible option was confirmable")
			}
		}
		v.page = last
		checkLampInputs(t, r, v)
		found, confirm := false, false
		for _, z := range r.colorZones {
			if z.kind == lampPartOption && int(z.value) == v.chosen-1 {
				found = true
			}
			if z.kind == lampPartConfirm && int(z.value) == v.chosen-1 {
				confirm = true
			}
		}
		if !found || !confirm {
			t.Fatal("unreachable last option", sz)
		}
		for _, q := range []tessera.LampChoices{{Loading: true}, {Failed: true}, {}} {
			v.choices = q
			checkLampInputs(t, r, v)
			if len(r.colorZones) != 1 || r.colorZones[0].kind != colorPartDone {
				t.Fatal("unexpected action while loading or failed")
			}
		}
	}
}

func TestTesseraLampSettingsClipped(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 240, 240)))
	v := groupLampView(0)
	v.settings = true
	v.menu = fixtureLampMenu()
	v.menu.Rows = v.menu.Rows[3:5]
	const long = "WWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWW"
	v.menu.Rows[0].Name, v.menu.Rows[1].Name = long, long
	checkLampInputs(t, r, v)
	if len(r.colorZones) != 1 || r.colorZones[0].kind != colorPartDone {
		t.Fatal("clipped helper names offered a target")
	}
	v.picker = new(tessera.LampPicker)
	v.choices = tessera.LampChoices{ID: 7, Names: []string{long}}
	v.chosen = 1
	checkLampInputs(t, r, v)
	if len(r.colorZones) != 1 || r.colorZones[0].kind != colorPartDone {
		t.Fatal("clipped option allowed confirmation")
	}
}

func TestTesseraLampSettingsUnlinked(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	d, l := lampRig(t, 800, 480)
	l.Tiles[0].X = []byte(`{"rows":[{"e":"select.palette","n":"Palette","s":"A","c":2}]}`)
	tessera.Preview(l, 4, 2)
	got := tessCalls(t)
	v := lampRender(t, d)
	if v.menu != nil {
		t.Fatal("cached helpers available without a grant")
	}
	for _, z := range d.r.colorZones {
		if z.kind >= lampPartSettings {
			t.Fatal("unlinked settings displayed")
		}
	}
	d.tessLamp.settings = true
	old := d.tessLamp.owner
	lampRender(t, d)
	if len(d.r.colorZones) != 1 {
		t.Fatal("stale settings are actionable")
	}
	key := d.r.colorZones[0]
	center := key.r.Min.Add(key.r.Max).Div(2)
	d.tessTap(center.X, center.Y)
	if d.tessLamp.settings || d.dashColor == nil || d.dashColor == old || len(got()) != 0 {
		t.Fatal("Back did not return to parent")
	}
}
