//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraAvailability(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	a := &tessera.Agenda{Year: 2026, Month: 12, Day: 29, First: -1, Last: 2, Events: []tessera.Event{
		{Start: 0, End: 1440, AllDay: true, Title: "Holiday"},
		{Start: 650, End: 710, Title: "Final"},
		{Start: 580, End: 650, Title: "Second"},
		{Start: 540, End: 600, Private: true, Title: "Do not repeat"},
		{Start: 1420, End: 1470, Title: "Late"},
	}}
	a.Settings.Soon = 20
	a.Settings.Style = "busy_free"
	old := slices.Clone(a.Events)
	for _, c := range []struct {
		day, at       int
		want          string
		active, until int
	}{
		{0, 519, tr("tessera_calendar_free"), 0, 0},
		{0, 520, tr("tessera_calendar_soon"), 0, 0},
		{0, 540, tr("tessera_calendar_busy"), 1, 710},
		{0, 590, tr("tessera_calendar_busy"), 2, 710},
		{0, 650, tr("tessera_calendar_busy"), 1, 710},
		{0, 710, tr("tessera_calendar_free"), 0, 0},
		{1, 10, tr("tessera_calendar_busy"), 1, 1470},
		{1, 30, tr("tessera_calendar_free"), 0, 0},
		{3, 15, tr("tessera_unavailable"), 0, 0},
	} {
		f := calendarFocus(a, c.day, c.at)
		if f.status() != c.want || f.active != c.active || f.busyThrough != c.until {
			t.Errorf("day %d minute %d status=%s active=%d until=%d", c.day, c.at, f.status(), f.active, f.busyThrough)
		}
	}
	if !slices.Equal(old, a.Events) {
		t.Fatal("availability changed the source feed")
	}
	g := &tessCalendar{tessInfo: &tessInfo{p: &tessera.Panel{}}, a: a, base: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC), minute: 570}
	for _, at := range []int{530, 570} {
		f := calendarFocus(a, 0, at)
		name, detail := g.inlineFacts(f, false)
		if strings.Contains(name+detail, "Do not repeat") || calendarTitle(&a.Events[3]) != tr("tessera_calendar_busy") {
			t.Fatal("private appointment leaked")
		}
	}
	if rows := g.agendaRows(0, true); len(rows) != 5 || rows[0] != 3 || rows[1] != 0 {
		t.Errorf("running event must come first, got %v", rows)
	}
	a.Incomplete = true
	if f := calendarFocus(a, 0, 780); f.status() != tr("tessera_unavailable") {
		t.Fatal("incomplete feed reported free")
	}
	if f := calendarFocus(a, 0, 560); f.status() != tr("tessera_calendar_busy") {
		t.Fatal("lost known current appointment")
	}
	a.Offline, a.Incomplete = true, false
	for _, at := range []int{560, 780} {
		if f := calendarFocus(a, 0, at); f.status() != tr("tessera_unavailable") {
			t.Fatal("lost feed changed availability")
		}
	}
}

func TestTesseraAgendaTiles(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	calls := tessCalls(t)
	at := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
	for _, style := range []string{"busy_free", "events", "room"} {
		l := tessOneControl("calendar.studio", "off", "{}", `{"style":"`+style+`","size":"full","soon":50}`, `{"cal":{"d":[2026,12,29,1],"r":[-1,14],"c":[[4352464,"One"]],"e":[[0,1440,1,0,"All day"],[925,960,0,0,"Rehearsal"],[925,973,4,0,"Private"],[1500,1590,0,0,"Next"]]}}`)
		v := tessera.Place(l, 4, 3)
		tile := v.Pages[0].Tiles[0]
		a := tile.Face.Agenda
		if a.Settings.Style != style || a.Settings.Soon != 50 || !calendarFocus(a, 0, 875).soon || a.Events[2].Title != "" {
			t.Fatal("missing settings or redaction")
		}
		for _, sz := range []image.Point{{96, 80}, {140, 334}, {189, 116}, {360, 195}, {520, 320}, {810, 465}, {1210, 700}, {240, 1920}, {1920, 240}} {
			box := image.Rectangle{Min: image.Pt(1, 1), Max: sz.Add(image.Pt(1, 1))}
			r := newRenderer(image.NewRGBA(box.Inset(-1)))
			r.tessAgenda(box, tile, r.tessPalette(), at)
			if z, _ := r.dash(); len(z) != 0 {
				t.Errorf("inline calendar leaked %d controls", len(z))
			}
			for y := 0; y <= sz.Y+1; y++ {
				if r.dst.RGBAAt(0, y).A != 0 || r.dst.RGBAAt(sz.X+1, y).A != 0 {
					t.Fatalf("ink outside %s %v at y=%d", style, sz, y)
				}
			}
			for x := 0; x <= sz.X+1; x++ {
				if r.dst.RGBAAt(x, 0).A != 0 || r.dst.RGBAAt(x, sz.Y+1).A != 0 {
					t.Fatalf("ink outside %s %v at x=%d", style, sz, x)
				}
			}
		}
	}
	if len(calls()) != 0 {
		t.Fatal("render requested service")
	}
}

// The same single-cell tile has enough room for both its identity and
// an appointment on the standard grids. Check the actual paint path.
func TestTesseraAgendaSingleDetails(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	l := tessOneControl("calendar.studio", "off", "{}", `{"display":"standard"}`,
		`{"cal":{"d":[2026,12,29,1],"r":[-1,14],"e":[[970,1030,0,0,"Practice"]]}}`)
	l.Begin.Clock24h = true
	tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
	at := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
	for _, size := range []image.Point{{303, 233}, {185, 168}, {144, 112}, {237, 103}, {109, 98}} {
		box := image.Rectangle{Max: size}
		img := image.NewRGBA(box)
		r := newRenderer(img)
		cell := r.tessPaint(r.tessScale(box))
		draw := func(name string, day, end int, title string, private bool) []byte {
			clear(img.Pix)
			tile.Name = name
			a := tile.Face.Agenda
			a.Day = day
			a.Events[0].End, a.Events[0].Title, a.Events[0].Private = end, title, private
			if keys := cell.tessTile(box, tile, r.tessPalette(), dashAdjusting{}, at.AddDate(0, 0, day-29)); len(keys) != 0 {
				t.Fatal("agenda added an inline action")
			}
			return slices.Clone(img.Pix)
		}
		base := draw("Studio", 29, 1030, "Practice", false)
		for what, got := range map[string][]byte{
			"name":  draw("Room", 29, 1030, "Practice", false),
			"date":  draw("Studio", 30, 1030, "Practice", false),
			"title": draw("Studio", 29, 1030, "Lecture", false),
			"end":   draw("Studio", 29, 1040, "Practice", false),
		} {
			if bytes.Equal(base, got) {
				t.Errorf("%v missing %s", size, what)
			}
		}
		if !bytes.Equal(draw("Studio", 29, 1030, "Practice", true), draw("Studio", 29, 1030, "Lecture", true)) {
			t.Fatal("private title affected the tile")
		}
	}
}

func TestTesseraAgendaStamps(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 320, 240)))
	g := tessCalendar{
		tessInfo: &tessInfo{paint: &r.paint, p: &tessera.Panel{}},
		base:     time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
		minute:   875,
	}
	for _, tc := range []struct {
		width, start, end    int
		clock24, dated, next bool
		want                 string
	}{
		{240, 970, 1030, true, false, true, "Next · 16:10 – 17:10"},
		{88, 970, 1030, true, false, true, "16:10 – 17:10"},
		{240, 970, 1030, false, false, true, "Next · 4:10 PM – 5:10 PM"},
		{88, 970, 1030, false, false, true, "4:10–5:10 PM"},
		{300, 1420, 1490, true, false, true, "Next · Tue 23:40 – Wed 00:50"},
		{300, 1970, 2030, true, false, false, "Wed, Dec 30 · 08:50 – 09:50"},
		{94, 1970, 2030, true, false, false, "Dec 30 · 08:50"},
		{94, 1970, 2030, true, true, false, "08:50 – 09:50"},
	} {
		g.p.Tile.Clock24h = tc.clock24
		e := tessera.Event{Start: tc.start, End: tc.end}
		s, _ := g.agendaStamp(tc.width, e, tc.dated, tc.next)
		if s != tc.want {
			t.Errorf("width %d got %q, want %q", tc.width, s, tc.want)
		}
	}
}
