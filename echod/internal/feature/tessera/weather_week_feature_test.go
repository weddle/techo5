//go:build !dot && !spot

package tessera

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestWeatherWeekHelloAndLayout(t *testing.T) {
	g := grid{1280, 800, 4, 3}
	r := NewReceiver(capabilities(g), nil)
	r.newID = func() string { return session }
	a := hello(t, r)
	if !slices.Contains(a.Features, "weather_hours") || !slices.Contains(a.Features, "weather_week") || slices.Contains(a.Features, "tile_press") {
		t.Fatalf("unexpected weather capabilities %v", a.Features)
	}
	var days, hours []string
	for i := range 7 {
		days = append(days, fmt.Sprintf(`{"w":%d,"h":12,"l":6,"r":0}`, i))
	}
	for i := range 48 {
		hours = append(hours, fmt.Sprintf(`{"o":%d,"h":8,"r":0.1}`, i+23))
	}
	for n, body := range []string{
		`"op":"begin","pages":1,"tiles":1,"home":0,"clock_24h":true`,
		`"op":"page","p":0`,
		`"op":"tile","i":0,"slot":0,"entity":"weather.test","state":"cloudy","o":{"display":"hourly","size":"square"},"a":{"precipitation_unit":"mm"},"x":{"days":[` + strings.Join(days, ",") + `],"hours":[` + strings.Join(hours, ",") + `]}`,
		`"op":"commit"`,
	} {
		got := r.Receive(packet(n+1, rev1, body))
		if n < 3 && got.Status != StatusLoading || n == 3 && got.Status != StatusSynced {
			t.Fatalf("packet %d: %s", n+1, got.Status)
		}
	}
	tile := Place(r.Layout(), 4, 3).Pages[0].Tiles[0]
	if !tile.Hourly || len(tile.Days) != 48 || len(tile.Weather.Daily) != 7 || tile.Days[47].Name != "22:00" || tile.Days[47].HourOffset != 70 || tile.Weather.RainUnit != "mm" {
		t.Fatalf("incomplete weekly forecast %+v", tile.Weather)
	}
}
