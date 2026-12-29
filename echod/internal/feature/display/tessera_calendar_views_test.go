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
