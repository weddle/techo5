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

func TestTesseraCalendarWeekHours(t *testing.T) {
	for _, c := range []struct {
		first, last int
		hours       [2]int
		want        [2]int
	}{
		{9, 18, [2]int{}, [2]int{8, 19}},
		{0, 24, [2]int{}, [2]int{0, 24}},
		{23, 24, [2]int{}, [2]int{13, 24}},
		{0, 1, [2]int{}, [2]int{0, 11}},
		{24, 0, [2]int{}, [2]int{8, 20}},
		{0, 24, [2]int{7, 16}, [2]int{7, 16}},
	} {
		start, end := agendaHours(c.first, c.last, c.hours)
		if [2]int{start, end} != c.want {
			t.Errorf("%+v got %d through %d", c, start, end)
		}
	}
}

func TestTesseraCalendarOvernight(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	sz := image.Pt(1280, 800)
	r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
	a := &tessera.Agenda{First: 0, Last: 6, Year: 2026, Month: 12, Day: 29, Events: []tessera.Event{
		{Start: 1320, End: 1800, Title: "Late shift"},
		{Start: 120, End: 1560, Title: "A full day"},
		{Start: 0, End: 1440, AllDay: true, Title: "Holiday"},
		{Start: 0, End: 1440, AllDay: true, Title: "Closure"},
		{Start: 0, End: 1440, AllDay: true, Title: "Anniversary"},
	}}
	p := &tessera.Panel{Mode: "week", Tile: tessera.Placed{Face: &tessera.Face{Agenda: a}, Clock24h: true}}
	c := &tessInfo{paint: &r.paint, p: p, pal: r.tessPalette(), gap: 12}
	g := tessCalendar{tessInfo: c, a: a, base: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC), minute: 875}
	g.week(r.dst.Bounds())
	var overnight, dayLong []image.Rectangle
	more := false
	for j, z := range c.zones {
		for _, before := range c.zones[:j] {
			if z.r.Overlaps(before.r) {
				t.Fatalf("overlap %s, %s", z.ctl, before.ctl)
			}
		}
		switch z.ctl {
		case a.EventKey(0):
			overnight = append(overnight, z.r)
		case a.EventKey(1):
			dayLong = append(dayLong, z.r)
		case "panel-cal-date:0":
			more = more || z.r.Min.Y > 50
		}
	}
	if len(overnight) != 2 || overnight[0].Min.Y <= overnight[1].Min.Y || len(dayLong) != 2 || dayLong[0].Min.Y != dayLong[1].Min.Y || !more {
		t.Fatalf("overnight %v, full day %v, overflow %v", overnight, dayLong, more)
	}
	if text := g.times(a.Events[0]); !strings.Contains(text, "22:00") || !strings.Contains(text, "06:00") || len(text) <= len("22:00 – 06:00") {
		t.Errorf("ambiguous interval %q", text)
	}
}

func TestTesseraCalendarCard(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	calls := tessCalls(t)
	l := tessOneControl("calendar.demo", "off", "{}", `{"start_view":"week","week_start":"monday","week_numbers":true,"hours":[8,18],"size":"square"}`, `{"cal":{"d":[2026,12,29,1],"r":[-1,14],"c":[[4352464,"One"],[16039242,"Two"]],"e":[[900,960,0,0,"Event with a very long title for narrow displays","Room"],[925,927,0,1,"Overlap"],[975,1030,4,1,"Private"],[1440,2880,1,0,"All day"],[1490,1510,0,1,"Morning"]],"m":3}}`)
	for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {800, 1280}} {
		tessera.Preview(l, 4, 3)
		d := &Display{r: newRenderer(image.NewRGBA(image.Rectangle{Max: sz})), poke: make(chan struct{}, 1)}
		d.tessTapZone(&dashTile{tess: 1, tessRev: l.Rev, entity: l.Tiles[0].Entity})
		now := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
		draw := func() ([]dashTile, *tessera.Panel) {
			t.Helper()
			v, _ := tessera.Current()
			if v.Panel == nil {
				t.Fatalf("%v missing panel", sz)
			}
			d.r.tesseraPage(v, true, 0, dashAdjusting{}, now)
			keys, _ := d.r.dash()
			for j, k := range keys {
				if !k.tessPanel || k.tessRev != l.Rev || !strings.HasPrefix(k.ctl, "panel-") || min(k.r.Dx(), k.r.Dy()) < 24 || !k.r.In(d.r.dst.Bounds()) {
					t.Errorf("%v invalid %s target %q at %v", sz, v.Panel.Mode, k.ctl, k.r)
				}
				for _, other := range keys[:j] {
					if k.r.Overlaps(other.r) {
						t.Errorf("%v %s and %s overlap", sz, k.ctl, other.ctl)
					}
				}
			}
			return keys, v.Panel
		}
		tap := func(prefix string) {
			t.Helper()
			keys, p := draw()
			for _, k := range keys {
				if strings.HasPrefix(k.ctl, prefix) {
					pt := k.r.Min.Add(k.r.Max).Div(2)
					d.tessTap(pt.X, pt.Y)
					return
				}
			}
			t.Fatalf("%v missing %q in %s", sz, prefix, p.Mode)
		}
		if _, p := draw(); p.Mode != "week" {
			t.Fatal("wrong initial view")
		}
		tap("panel-cal-date:0")
		if _, p := draw(); p.Mode != "day" || p.Calendar.Day != 0 {
			t.Fatal("did not select day")
		}
		tap("panel-cal-item:")
		if _, p := draw(); p.Calendar.Event == "" {
			t.Fatal("event did not open")
		}
		tap("panel-cal-back")
		tap("panel-cal-menu")
		tap("panel-cal-source:1")
		tap("panel-cal-month")
		if _, p := draw(); p.Calendar.Hidden != 2 || p.Mode != "month" {
			t.Fatal("source filter lost")
		}
		tap("panel-cal-menu")
		tap("panel-cal-up_next")
		tap("panel-close")
		if tessera.PanelOpen() {
			t.Fatal("close did not dismiss calendar")
		}
	}
	if len(calls()) != 0 {
		t.Fatal("calendar browsing emitted a service")
	}
}
