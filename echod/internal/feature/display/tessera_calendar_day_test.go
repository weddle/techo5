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

func calendarTestPanel() *tessera.Panel {
	a := &tessera.Agenda{Year: 2026, Month: 12, Day: 29, First: 0, Last: 6, Events: []tessera.Event{
		{Start: 900, End: 960, Title: "Practice"},
		{Start: 930, End: 990, Title: "Presentations", Source: 1},
		{Start: 1020, End: 1080, Title: "Meetup", Source: 2},
	}}
	a.Sources = []tessera.CalendarSource{{Name: "Studio"}, {Name: "Work"}, {Name: "Games"}}
	a.Settings.Hours = [2]int{8, 18}
	return &tessera.Panel{Mode: "day", Tile: tessera.Placed{Entity: "calendar.test", Name: "Calendar", Clock24h: true, Face: &tessera.Face{Agenda: a}}}
}

// Inspect the actual panel's static hit map. Event keys must still identify
// the original rows after sorting, clipping or hiding an appointment.
func drawCalendarTestPanel(t *testing.T, p *tessera.Panel, w, h int) (map[string]image.Rectangle, []byte) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r := newRenderer(img)
	if !r.tessInformation(p, "revision", r.tessPalette(), time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)) {
		t.Fatal("missing calendar")
	}
	keys, _ := r.dash()
	zones := make(map[string]image.Rectangle)
	for j, k := range keys {
		if k.tessRev != "revision" || k.entity != p.Tile.Entity || !k.tessPanel || !k.r.In(img.Bounds()) || min(k.r.Dx(), k.r.Dy()) < 24 {
			t.Fatalf("invalid %s at %v", k.ctl, k.r)
		}
		for _, other := range keys[:j] {
			if k.r.Overlaps(other.r) {
				t.Fatalf("%s overlaps %s", k.ctl, other.ctl)
			}
		}
		zones[k.ctl] = k.r
	}
	return zones, img.Pix
}

func TestTesseraDayAppointments(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	p := calendarTestPanel()
	a := p.Tile.Face.Agenda
	for _, size := range []image.Point{{800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}} {
		keys, _ := drawCalendarTestPanel(t, p, size.X, size.Y)
		one, two, later := keys[a.EventKey(0)], keys[a.EventKey(1)], keys[a.EventKey(2)]
		if one.Empty() || two.Empty() || one.Max.X > two.Min.X || two.Min.Y <= one.Min.Y || two.Min.Y >= one.Max.Y || later.Dx() <= one.Dx() || later.Min.Y < two.Max.Y {
			t.Errorf("%v lost start times or overlap columns: %v %v %v", size, one, two, later)
		}
		if !keys["panel-cal-at:-1"].Empty() || keys["panel-cal-at:1"].Empty() || keys["panel-cal-menu"].Empty() || keys["panel-cal-today"].Empty() {
			t.Errorf("incorrect day navigation on %v", size)
		}
	}
	p.Calendar.Hidden = 2
	keys, _ := drawCalendarTestPanel(t, p, 1280, 800)
	if !keys[a.EventKey(1)].Empty() || keys[a.EventKey(0)].Dx() != keys[a.EventKey(2)].Dx() {
		t.Fatal("hidden event took a column")
	}
	p.Calendar.Hidden = 0
	key := a.EventKey(1)
	a.Events[1].Private = true
	keys, private := drawCalendarTestPanel(t, p, 1280, 800)
	a.Events[1].Title = "Redacted"
	_, redacted := drawCalendarTestPanel(t, p, 1280, 800)
	if !keys[key].Empty() || keys[a.EventKey(0)].Dx() >= keys[a.EventKey(2)].Dx() || !bytes.Equal(private, redacted) {
		t.Fatal("private appointment not masked in its own column")
	}
}

func TestTesseraDayListFallback(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	p := calendarTestPanel()
	a := p.Tile.Face.Agenda
	for _, s := range []image.Point{{240, 240}, {1920, 240}} {
		keys, _ := drawCalendarTestPanel(t, p, s.X, s.Y)
		if keys["panel-next"].Empty() || keys[a.EventKey(0)].Empty() {
			t.Fatalf("no paged appointments on %v", s)
		}
	}
	// The weekly range must not hide an earlier day appointment.
	a.Events[0].Start = 120
	keys, _ := drawCalendarTestPanel(t, p, 1280, 800)
	if keys[a.EventKey(0)].Empty() || keys[a.EventKey(0)].Max.X > keys[a.EventKey(1)].Min.X {
		t.Fatal("day failed to include an event outside the weekly hours")
	}
	a.Events = nil
	for i := range 15 {
		a.Events = append(a.Events, tessera.Event{Start: 900 + i, End: 960, Title: "Meeting"})
	}
	seen := map[string]bool{}
	for page := 0; page < len(a.Events); page++ {
		p.Page = page
		keys, _ = drawCalendarTestPanel(t, p, 1280, 800)
		for id := range keys {
			seen[id] = true
		}
		if keys["panel-next"].Empty() {
			break
		}
	}
	for i := range a.Events {
		if !seen[a.EventKey(i)] {
			t.Fatalf("row %d not reachable", i)
		}
	}
	p.Page = 0
	a.Events = nil
	_, empty := drawCalendarTestPanel(t, p, 800, 480)
	a.Incomplete = true
	_, missing := drawCalendarTestPanel(t, p, 800, 480)
	if bytes.Equal(empty, missing) {
		t.Fatal("missing event data presented as an empty day")
	}
}

func TestTesseraDayMarker(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	p := calendarTestPanel()
	a := p.Tile.Face.Agenda
	a.Events = a.Events[:1]
	a.Events[0].End = 920
	draw := func(minute int) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 800, 500))
		r := newRenderer(img)
		g := tessCalendar{tessInfo: &tessInfo{paint: &r.paint, p: p, pal: r.tessPalette(), gap: 9}, a: a, base: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC), minute: minute}
		if !g.timeGrid(img.Bounds(), 0, 1) || len(g.zones) != 1 || g.zones[0].ctl != a.EventKey(0) {
			t.Fatal("short appointment missing")
		}
		box := g.zones[0].r
		if box.Min.Y < 96 || box.Min.Y > 100 {
			t.Fatalf("wrong start on adaptive 13–24 scale: %v", box)
		}
		return img.SubImage(box.Inset(3)).(*image.RGBA)
	}
	before, during := draw(875), draw(915)
	for y := 0; y < before.Rect.Dy(); y++ {
		x, w := y*before.Stride, 4*before.Rect.Dx()
		if !bytes.Equal(before.Pix[x:x+w], during.Pix[x:x+w]) {
			t.Fatal("current-time marker crossed appointment content")
		}
	}
}
