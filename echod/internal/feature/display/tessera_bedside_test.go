//go:build !dot && !spot

package display

import (
	"hash/crc32"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraBedsidePlaces(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	keys := [3]*tessera.Placed{
		{I: 1, Entity: "light.bed", Name: "Bedside light", Icon: "lightbulb", Taps: true, On: true},
		{I: 3, Entity: "sensor.room", Name: "Temperature", Reading: true, Value: "19.4°C", Bare: true, Passive: true},
		{I: 5, Entity: "lock.door", Name: "Door", Icon: "lock", Taps: true, Confirm: true, Bare: true},
	}
	at := time.Date(2026, 12, 29, 14, 35, 13, 0, time.UTC)
	for _, dim := range []image.Point{{1216, 690}, {756, 398}, {568, 914}, {214, 408}, {216, 188}, {1860, 178}} {
		b := image.Rectangle{Max: dim}.Add(image.Pt(12, 12))
		r := newRenderer(image.NewRGBA(b.Inset(-12)))
		p := r.tessPalette()
		q := planBedside(b, keys)
		if q.stacked != (dim.Y > 2*dim.X) || q.clock.Empty() || !q.clock.In(b) {
			t.Fatal("clock geometry", dim)
		}
		areas := []image.Rectangle{q.clock}
		for i, k := range q.disks {
			if k.Dx() != k.Dy() || k.Dx() < 36 {
				t.Fatal("tiny key", dim, k)
			}
			areas = append(areas, k, q.captions[i])
		}
		for i, box := range areas {
			if !box.In(b) || box.Empty() {
				t.Fatal("outside", dim, box)
			}
			for _, earlier := range areas[:i] {
				if box.Overlaps(earlier) {
					t.Fatalf("%v overlap %v and %v", dim, box, earlier)
				}
			}
		}
		tile := tessera.Placed{Entity: "screen.nightstand", Face: &tessera.Face{Kind: "screen.nightstand", Keys: keys}}
		frame := func() ([]dashTile, uint32) {
			clear(r.dst.Pix)
			zones := r.tessClock(b, tile, p, p.card, at)
			return zones, crc32.ChecksumIEEE(r.dst.Pix)
		}
		zones, stamp := frame()
		if len(zones) != 3 || zones[0].tess != 2 || zones[1].tess != 0 || zones[2].tess != 6 {
			t.Fatal("wrong target", dim, zones)
		}
		for i, z := range zones {
			if z.r != q.disks[i] || z.r.Overlaps(q.captions[i]) {
				t.Fatal("hit includes caption", dim, z.r)
			}
		}
		tile.Clock24h = true
		if _, other := frame(); stamp == other {
			t.Fatal("12/24 preference ignored")
		}
		tile.Face.Keys[1] = nil
		fewer, _ := frame()
		if len(fewer) != 2 || fewer[1].r != zones[2].r || fewer[1].tess != zones[2].tess {
			t.Fatal("missing middle key moved lock")
		}
		tile.Face.Keys = [3]*tessera.Placed{}
		if none, _ := frame(); len(none) != 0 {
			t.Fatal("empty shortcuts fired")
		}
	}
}

func TestTesseraBedsideGuardAndAlarm(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 820, 480)))
	p := r.tessPalette()
	b := r.dst.Rect.Inset(12)
	at := time.Date(2026, 12, 29, 14, 35, 12, 0, time.UTC)
	k := tessera.Placed{I: 3, Entity: "lock.door", Name: "Door", Icon: "lock", Taps: true, Bare: true}
	tile := tessera.Placed{Entity: "screen.nightstand", Face: &tessera.Face{Kind: "screen.nightstand", Keys: [3]*tessera.Placed{&k}}}
	frame := func(now time.Time) uint32 {
		clear(r.dst.Pix)
		r.tessClock(b, tile, p, p.card, now)
		return crc32.ChecksumIEEE(r.dst.Pix)
	}
	plain := frame(at)
	if plain != frame(at.Add(time.Second)) {
		t.Fatal("normal clock changed within a minute")
	}
	k.Confirm = true
	if plain == frame(at) {
		t.Fatal("missing confirmation")
	}
	k.Confirm = false
	k.Entity = "alarm_control_panel.house"
	k.State = "pending"
	if frame(at) == frame(at.Add(time.Second)) {
		t.Fatal("pending alarm indicator missing")
	}
	k.State = "disarmed"
	if frame(at) != frame(at.Add(time.Second)) {
		t.Fatal("disarmed alarm changed")
	}
}
