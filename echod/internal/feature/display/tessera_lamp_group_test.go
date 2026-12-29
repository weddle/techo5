//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func groupLampView(n int) *lampView {
	v := &lampView{
		lampSession: lampSession{owner: &dashboard.LightColor{}},
		tile:        tessera.Placed{Name: "Reading room", On: true, Icon: "lightbulb", Lamp: &tessera.Lamp{Dim: true, Brightness: 72}},
	}
	for i := range n {
		row := tessera.Placed{
			Name: fmt.Sprintf("Reading lamp %d", i+1), Icon: "lightbulb", Value: "Off",
			Lamp: &tessera.Lamp{Dim: i%2 == 0, Color: i%2 == 0, Brightness: 60, Auto: true},
		}
		switch i {
		case 0, 1:
			row.Name = "Two similar lights with the same long name"
		case 2:
			row.Gone, row.Passive, row.Value = true, true, "Unavailable"
		}
		if i%2 == 0 && !row.Gone {
			row.On = true
			row.HS = &[2]float64{210, 65}
		}
		v.members = append(v.members, tessera.LampMember{Tile: row})
	}
	return v
}

func TestTesseraLampListSizes(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config"))
	for _, size := range []image.Point{{240, 240}, {240, 320}, {320, 240}, {240, 640}, {240, 1920}, {1920, 240}, {640, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {1024, 1024}, {2560, 720}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		v := groupLampView(24)
		r.tessLampSheet(v)
		opened := false
		for _, z := range r.colorZones {
			if z.kind == lampPartMembers && z.lamp == v.owner && z.r.In(r.colorCard) && min(z.r.Dx(), z.r.Dy()) >= 32 {
				opened = true
			}
		}
		if !opened {
			t.Fatal(size, "no group key")
		}
		v.listing = true
		v.members[4].Tile.On = false
		v.members[4].Tile.Lamp.Brightness = -1
		v.members[6].Tile.Lamp.Brightness = -1
		v.members[8].Tile.Passive = true
		seen := make([][3]int, len(v.members))
		for v.page = 0; v.page < len(v.members); v.page++ {
			r.tessLampSheet(v)
			prev, next, back := false, false, false
			if !r.colorCard.In(r.dst.Rect) {
				t.Fatal(size, "clipped list")
			}
			for j, z := range r.colorZones {
				if z.lamp != v.owner || !z.r.Union(z.hit).In(r.colorCard) || min(z.r.Dx(), z.r.Dy()) < 32 {
					t.Fatal(size, z, "unsafe target")
				}
				for _, other := range r.colorZones[:j] {
					if z.r.Union(z.hit).Overlaps(other.r.Union(other.hit)) {
						t.Fatal(size, "overlapping buttons", z, other)
					}
				}
				pt := z.r.Min.Add(z.r.Max).Div(2)
				hit, in := r.colorAt(pt.X, pt.Y)
				if !in || hit != z {
					t.Fatal(size, "lost touch")
				}
				i := int(z.value)
				switch z.kind {
				case colorPartDone:
					back = true
				case lampPartPage:
					if i == v.page+1 {
						next = true
					} else if i == v.page-1 {
						prev = true
					} else {
						t.Fatal("bad page")
					}
				case lampPartMember:
					seen[i][0]++
				case lampPartMemberPower:
					seen[i][1]++
					if z.key != "on" && z.key != "off" || (z.key == "off") != v.members[i].Tile.On {
						t.Fatal("power not scoped to state")
					}
				case lampPartMemberBrightness:
					seen[i][2]++
					if !z.r.In(z.hit) || z.r.Dx() < 100 || z.lo != 1 || z.hi != 100 {
						t.Fatal(size, "dimmer range or endpoints", z)
					}
				default:
					t.Fatal("group page exposed a parent control")
				}
			}
			if !back || prev != (v.page > 0) {
				t.Fatal(size, "bad navigation")
			}
			if !next {
				break
			}
		}
		for i, count := range seen {
			tile := v.members[i].Tile
			want := [3]int{1, 1, 0}
			if tile.Gone || tile.Passive {
				want = [3]int{}
			} else if tile.Lamp.Dim {
				want[2] = 1
			}
			if count != want {
				t.Fatal(size, "unreachable, unavailable or duplicate row", i, count)
			}
		}
	}
}

func TestTesseraLampListTouchBinding(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config"))
	v := groupLampView(7)
	v.listing = true
	d := &Display{r: testRenderer(), dashColor: v.owner, tessLamp: v.lampSession}
	d.r.tessLampSheet(v)
	for _, z := range d.r.colorZones {
		if z.kind != lampPartMemberPower || z.value != 0 {
			continue
		}
		pt := z.r.Min.Add(z.r.Max).Div(2)
		d.keepLampKey(pt.X, pt.Y)
		v.members[0].Tile.On = false
		d.r.tessLampSheet(v)
		if !d.cancelLampKey(pt.X, pt.Y) {
			t.Fatal("state changed under finger")
		}
		d.keepLampKey(pt.X, pt.Y)
		d.dashColor = &dashboard.LightColor{}
		if !d.cancelLampKey(pt.X, pt.Y) {
			t.Fatal("another sheet inherited the touch")
		}
		return
	}
	t.Fatal("no power key")
}

func TestTesseraLampListLevelScope(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	v := groupLampView(5)
	v.listing = true
	// Distinct markers for the layout calculation only. None are live
	// member grants or can issue a command.
	for i := range v.members {
		v.members[i].Ref.Index = i + 1
	}
	v.first = v.members[0].Ref
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	r.tessLampList(v)
	var rail colorZone
	for _, z := range r.colorZones {
		if z.kind == lampPartMemberBrightness && z.value == 4 {
			rail = z
		}
	}
	if rail.r.Empty() {
		t.Fatal("missing member brightness")
	}
	for _, tc := range []struct{ x, want int }{
		{rail.hit.Min.X, 1}, {rail.r.Min.X, 1}, {rail.r.Max.X - 1, 100}, {rail.hit.Max.X - 1, 100},
	} {
		ref, n, ok := v.memberLevel(v.members, rail, tc.x)
		if !ok || ref != v.members[4].Ref || n != tc.want {
			t.Fatal("endpoint resolved to wrong lamp or value", tc)
		}
	}
	reject := func(z colorZone, x int) {
		t.Helper()
		if _, _, ok := v.memberLevel(v.members, z, x); ok {
			t.Fatal("accepted stale or unsupported lamp rail")
		}
	}
	x := rail.r.Min.X
	reject(rail, rail.hit.Max.X)
	for _, i := range []int{-1, 1, 2, len(v.members)} {
		z := rail
		z.value = float64(i)
		reject(z, x)
	}
	z := rail
	z.lamp = &dashboard.LightColor{}
	reject(z, x)
	v.listing = false
	reject(rail, x)
	v.listing = true
	v.members[4].Tile.Passive = true
	reject(rail, x)
	v.members[4].Tile.Passive = false
	v.first = tessera.LampRef{}
	reject(rail, x)
}
