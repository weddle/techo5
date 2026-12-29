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

func TestTesseraClockCardCalendar(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	at := time.Date(2021, 1, 1, 0, 0, 0, 0, time.FixedZone("NPT", 20700))
	c := clockData(at, time.Time{}, false)
	if c.stamp != "12:00:00 AM" || c.zone != "NPT · UTC+05:45" || c.facts[0].value != "53 / 53" || c.facts[0].note != "2020" || c.facts[6].value != "—" || c.periods[1].detail != "5 / 7" {
		t.Fatalf("New Year clock %+v", c)
	}
	at = time.Date(2024, 2, 29, 13, 45, 19, 0, time.UTC)
	c = clockData(at, at.Add(-3*time.Minute), true)
	if c.stamp != "13:45:19" || c.facts[1].value != "60 / 366" || c.facts[2].value != "2 · Q1" || c.periods[2].detail != "29 / 29" || c.facts[3].value != "Yes" || c.facts[6].value != "3 min ago" {
		t.Fatalf("February clock %+v", c)
	}
	at = time.Date(2099, 12, 31, 23, 59, 59, 0, time.UTC)
	c = clockData(at, time.Time{}, true)
	if !strings.Contains(c.facts[3].note, "2104") {
		t.Fatal("century leap rule")
	}
	for _, p := range c.periods {
		if p.done < 0 || p.done >= 1 {
			t.Errorf("out of range %+v", p)
		}
	}
	if at, offset := clockChange(at); !at.IsZero() || offset != 0 {
		t.Fatal("spurious UTC change")
	}
	if clockOffset(-12600) != "UTC-03:30" {
		t.Fatal("negative offset")
	}
}

func TestTesseraClockCardTransitionAndMoon(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		month        time.Month
		day, minutes int
	}{
		{time.March, 8, -240}, {time.November, 1, -300},
	} {
		now := time.Date(2026, tc.month, tc.day, 0, 0, 0, 0, zone)
		at, offset := clockChange(now)
		if at.Day() != tc.day || at.Month() != tc.month || offset != tc.minutes*60 {
			t.Errorf("transition at %v offset %d", at, offset)
		}
	}
	now := time.Date(2000, 1, 6, 18, 14, 0, 0, time.UTC)
	if f := clockLunar(now, "en"); f.value != "0%" || f.icon != "moon-new" {
		t.Errorf("new moon %+v", f)
	}
	if f := clockLunar(now.Add(354*time.Hour), "en"); f.value != "100%" || f.icon != "moon-full" {
		t.Errorf("full moon %+v", f)
	}
}

func TestTesseraClockCardSwipes(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	const id = "screen.clock"
	l := tessOneControl(id, "ok", "{}", "{}", "")
	tessera.Preview(l, 4, 3)
	got := tessCalls(t)
	if !tessera.OpenPanel(0, id, l.Rev) {
		t.Fatal("clock unavailable")
	}
	checkComfortSizes(t, []string{"panel-close"})
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 240, 240)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	draw := func() int {
		v, _ := tessera.Current()
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
		return v.Panel.Page
	}
	swipe := func(a, b int) int {
		d.tessHold(a, 120)
		d.tessMove(b, 120)
		d.tessRelease(b, 120)
		return draw()
	}
	if draw() != 0 || swipe(30, 210) != 0 || swipe(210, 30) != 1 || swipe(30, 210) != 0 {
		t.Fatal("clock page swipe")
	}
	last := 0
	for i := 0; i < 15; i++ {
		p := swipe(210, 30)
		if p == last {
			break
		}
		last = p
	}
	if last < 2 || last > 10 || swipe(210, 30) != last {
		t.Fatalf("clock last page %d", last)
	}
	d.tessHold(30, 120)
	d.tessMove(210, 120)
	tessera.PanelNav(0, id, l.Rev, "panel-close")
	d.tessRelease(210, 120)
	if tessera.PanelOpen() || len(got()) != 0 {
		t.Fatal("stale swipe reopened the clock or called a service")
	}
}
