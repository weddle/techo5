//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraMonthLabels(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	p := calendarTestPanel()
	a := p.Tile.Face.Agenda
	p.Mode = "month"
	// Compare the selected date alone, apart from the adjacent event list.
	cell := func(w, h int) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		r := newRenderer(img)
		g := tessCalendar{tessInfo: &tessInfo{paint: &r.paint, p: p, pal: r.tessPalette(), gap: 12}, a: a, base: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)}
		g.dayCell(img.Bounds(), 0, true, true)
		if len(g.zones) != 1 || g.zones[0].ctl != "panel-cal-at:0" {
			t.Fatal("changed month date control")
		}
		return img.Pix
	}
	large, small := cell(110, 92), cell(32, 24)
	a.Events[2].Title = "Call"
	if bytes.Equal(large, cell(110, 92)) || !bytes.Equal(small, cell(32, 24)) {
		t.Fatal("third title should appear only in a roomy cell")
	}
	a.Events[1].Private = true
	p.Calendar.Hidden = 4
	masked := cell(110, 92)
	a.Events[1].Title = "Private title"
	a.Events[2].Title = "Hidden title"
	if !bytes.Equal(masked, cell(110, 92)) {
		t.Fatal("month leaked protected labels")
	}
}

func TestTesseraUpcomingFocus(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	p := calendarTestPanel()
	p.Mode = "up_next"
	a := p.Tile.Face.Agenda
	p.Calendar.Hidden = 2
	a.Events = append(a.Events, tessera.Event{Start: 880, End: 920, Title: "First"}, tessera.Event{Start: 700, End: 870, Title: "Past"})
	keys, _ := drawCalendarTestPanel(t, p, 1280, 800)
	first, later := keys[a.EventKey(3)], keys[a.EventKey(0)]
	if first.Empty() || later.Empty() || first.Dy() <= later.Dy() || first.Max.Y > later.Min.Y || !keys[a.EventKey(1)].Empty() || !keys[a.EventKey(4)].Empty() {
		t.Fatalf("wrong lead item: %v", keys)
	}
	key := a.EventKey(3)
	a.Events[3].Private = true
	keys, private := drawCalendarTestPanel(t, p, 1280, 800)
	a.Events[3].Title = "Do not show"
	_, changed := drawCalendarTestPanel(t, p, 1280, 800)
	if !keys[key].Empty() || !bytes.Equal(private, changed) {
		t.Fatal("private lead item leaked")
	}
}

func TestTesseraMonthWeeks(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, tc := range []struct{ year, month, days, leading, weeks int }{
		{2027, 2, 28, 0, 4}, // Monday
		{2024, 2, 29, 3, 5}, // leap year
		{2026, 12, 31, 1, 5},
		{2026, 3, 31, 6, 6}, // Sunday
	} {
		p := calendarTestPanel()
		p.Mode = "month"
		a := p.Tile.Face.Agenda
		a.Year, a.Month, a.Day = tc.year, tc.month, 1
		a.First, a.Last = -7, 31
		a.Settings.WeekNumbers = true
		p.Calendar.Selected, p.Calendar.Day = true, tc.days-1
		end := (tc.days - 1) * 1440
		a.Events = []tessera.Event{{Start: end + 600, End: end + 660, Title: "Last day"}}
		for _, width := range []int{240, 1280} {
			height, prefix := 240, "panel-cal-date:"
			if width == 1280 {
				height, prefix = 800, "panel-cal-at:"
			}
			keys, _ := drawCalendarTestPanel(t, p, width, height)
			first := keys[prefix+"0"]
			last := keys[prefix+strconv.Itoa(tc.days-1)]
			gap := min(width, height) / 52
			gap = max(5, gap)
			if first.Empty() || last.Max.Y != height-gap || keys["panel-cal-at:-1"].Empty() || keys["panel-cal-at:"+strconv.Itoa(tc.days)].Empty() {
				t.Errorf("%+v at %d: incomplete month or navigation %v %v", tc, width, first, last)
			}
			for day := range tc.days {
				box := keys[prefix+strconv.Itoa(day)]
				row := (tc.leading + day) / 7
				want := first.Min.Y + (last.Max.Y-first.Min.Y)*row/tc.weeks
				if box.Empty() || box.Min.Y != want {
					t.Fatalf("%+v at %d: date %d at %v, want row %d", tc, width, day+1, box, row)
				}
			}
			if width == 1280 && keys[a.EventKey(0)].Empty() {
				t.Errorf("missing last appointment for %+v", tc)
			}
		}
	}
}

func TestTesseraWeekStartOptions(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	p := calendarTestPanel()
	p.Mode = "week"
	a := p.Tile.Face.Agenda
	a.First = -1
	for mode, first := range map[string]int{"today": 0, "monday": -1} {
		a.Settings.WeekStart = mode
		keys, _ := drawCalendarTestPanel(t, p, 1280, 800)
		for day := -1; day <= 6; day++ {
			key := "panel-cal-date:" + strconv.Itoa(day)
			if got, want := !keys[key].Empty(), day >= first && day < first+7; got != want {
				t.Errorf("%s %s present=%t", mode, key, got)
			}
		}
		// A timed event at 15:00 belongs seven tenths through the 08–18 grid.
		head := keys["panel-cal-date:0"]
		start := keys[a.EventKey(0)]
		if start.Empty() || start.Min.Y < head.Max.Y+(800-head.Max.Y)*2/3 || start.Min.Y > head.Max.Y+(800-head.Max.Y)*3/4 {
			t.Errorf("%s lost weekly hours: %v", mode, start)
		}
	}
}
