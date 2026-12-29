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
	for _, size := range []image.Point{{240, 240}, {240, 320}, {320, 240}, {240, 640}, {640, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {1024, 1024}, {2560, 720}} {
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
		seen := make([][2]int, len(v.members))
		for v.page = 0; v.page < len(v.members); v.page++ {
			r.tessLampSheet(v)
			prev, next, back := false, false, false
			if !r.colorCard.In(r.dst.Rect) {
				t.Fatal(size, "clipped list")
			}
			for j, z := range r.colorZones {
				if z.lamp != v.owner || !z.r.In(r.colorCard) || min(z.r.Dx(), z.r.Dy()) < 32 {
					t.Fatal(size, z, "unsafe target")
				}
				for _, other := range r.colorZones[:j] {
					if z.r.Overlaps(other.r) {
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
			want := [2]int{1, 1}
			if v.members[i].Tile.Gone {
				want = [2]int{}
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
