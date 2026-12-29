package tessera

import (
	"testing"
	"time"
)

func TestSunCardLocalClocks(t *testing.T) {
	const id = "sun.sun"
	const x = `{"rise":"06:04","set":"19:27"}`
	got := calls(t)
	s := screenOf(t,
		[5]string{id, "above_horizon", "{}", `{}`, x},
		[5]string{id, "below_horizon", "{}", `{"tap":"detail","display":"watch"}`, x},
		[5]string{id, "below_horizon", "{}", `{"sub":"text:Moonlight"}`, x},
		[5]string{id, "above_horizon", "{}", `{"tap":"none"}`, x},
		[5]string{id, "unknown", "{}", "{}", x},
		[5]string{id, "unavailable", "{}", "{}", x})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	now := time.Now()
	s.recv.with(func(l *Layout) { l.Begin.Clock24h = true })
	v := s.View(now)
	tiles := v.Pages[0].Tiles
	if tiles[0].Value != "06:04 – 19:27" || tiles[0].Icon != "weather-sunset-down" || tiles[1].Icon != "weather-sunset-up" || tiles[1].Face.Kind != "watch" || tiles[2].Value != "Moonlight" {
		t.Fatalf("sun subtitles or icons %v", tiles)
	}
	for i := range tiles {
		if s.Tap(i, id, now) != (i < 3) || OpenPanel(i, id, rev1) != (i < 3) {
			t.Fatalf("unexpected tap at %d", i)
		}
		PanelNav(i, id, rev1, "panel-close")
	}
	s.recv.with(func(l *Layout) { l.Begin.Clock24h = false })
	if got := s.View(now).Pages[0].Tiles[0].Value; got != "6:04 AM – 7:27 PM" {
		t.Errorf("regional clock %q", got)
	}
	if len(got()) > 0 {
		t.Fatal("Sun must never call a service")
	}
}

func TestSunCardMissingEvent(t *testing.T) {
	for _, tc := range []struct {
		f         *Face
		rise, set string
	}{
		{nil, "", ""},
		{&Face{Rise: "00:00", Set: "24:00"}, "12:00 AM", ""},
		{&Face{Rise: "invalid", Set: "12:00"}, "", "12:00 PM"},
		{&Face{Rise: "03:24", Set: ""}, "3:24 AM", ""},
	} {
		rise, set := tc.f.SunTimes(false)
		if rise != tc.rise || set != tc.set {
			t.Errorf("clock pair %q %q", rise, set)
		}
	}
}
