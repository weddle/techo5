package tessera

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestTesseraMeterRingHistory(t *testing.T) {
	s := inputFixture(t, false, `"entity":"sensor.outside","state":"-4.50","a":{"unit_of_measurement":"°C"},"o":{"display":"meter","size":"wide","min":-20,"max":30},"history":{"hours":24,"values":[1,0,null,"?",-3,-4.5]}`)
	tile := func() Placed { return s.View(time.Now()).Pages[0].Tiles[0] }
	p := tile()
	if p.Face == nil || p.Face.Meter == nil || p.Face.Meter.Value != -4.5 || p.Value != "-4.50 °C" || p.Level != nil {
		t.Fatalf("meter placement %+v", p)
	}
	if g := p.Graph; len(g) != 6 || g[0] != 1 || g[1] != 0 || !math.IsNaN(g[2]) || !math.IsNaN(g[3]) || g[4] != -3 || g[5] != -4.5 {
		t.Fatalf("ring lost reported samples or filled a gap: %v", g)
	}
	// The short update retains the trace. A new full report without it clears it.
	s.recv.Receive(packet(5, rev1, `"op":"value","i":0,"entity":"sensor.outside","state":"-4.25"`))
	if p := tile(); len(p.Graph) != 6 || p.Value != "-4.25 °C" {
		t.Errorf("partial update: %v %q", p.Graph, p.Value)
	}
	s.recv.Receive(packet(6, rev1, `"op":"state","i":0,"entity":"sensor.outside","state":"-4.00","a":{"unit_of_measurement":"°C"}`))
	if p := tile(); p.Graph != nil || p.Value != "-4.00 °C" {
		t.Errorf("full update: %v %q", p.Graph, p.Value)
	}
}

func TestTesseraMeterHistorySelection(t *testing.T) {
	for _, tc := range []struct {
		style, state string
		trace        bool
	}{
		{"ring", "0", true}, {"bar", "0", false}, {"tape", "0", false},
		{"ring", "unknown", false}, {"ring", "unavailable", false}, {"ring", "NaN", false},
	} {
		tile := placedTile(0, 0, "", "sensor.test", tc.state, `{}`)
		tile.O = json.RawMessage(`{"display":"meter","meter":"` + tc.style + `"}`)
		tile.History = json.RawMessage(`{"hours":24,"values":[0,1]}`)
		p := Place(&Layout{Begin: Begin{Pages: 1}, Pages: []Page{{}}, Tiles: []Tile{tile}}, 4, 3).Pages[0].Tiles[0]
		if (p.Graph != nil) != tc.trace {
			t.Errorf("%s %s: face %+v, history %v", tc.style, tc.state, p.Face, p.Graph)
		}
	}
}
