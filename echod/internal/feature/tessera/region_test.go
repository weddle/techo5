package tessera

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTesseraRegionLabelsUseSenderTraits(t *testing.T) {
	for _, tc := range []struct {
		wire, four, many, percent string
	}{
		{`{"numbers":"point","group_min":1,"percent_space":false}`, "1,234.50", "-1,234,567.0080", "12.5%"},
		{`{"numbers":"comma","group_min":1,"percent_space":true}`, "1.234,50", "-1.234.567,0080", "12,5 %"},
		{`{"numbers":"space","group_min":1,"percent_space":true}`, "1 234,50", "-1 234 567,0080", "12,5 %"},
		{`{"numbers":"comma","group_min":2,"percent_space":false}`, "1234,50", "-1.234.567,0080", "12,5%"},
		{`{"numbers":"point","group_min":2,"percent_space":true}`, "1234.50", "-1,234,567.0080", "12.5 %"},
		{`{"numbers":"1,234.5","group_min":4,"percent_space":true}`, "1234.50", "-1234567.0080", "12.5%"},
		{`{"numbers":"comma","group_min":"2"}`, "1234.50", "-1234567.0080", "12.5%"},
		{`{}`, "1234.50", "-1234567.0080", "12.5%"},
	} {
		var b Begin
		if err := json.Unmarshal([]byte(tc.wire), &b); err != nil {
			t.Fatal(err)
		}
		f := b.numberFormat()
		if f.Label("1234.50", "") != tc.four || f.Label("-1234567.0080", " kWh") != tc.many+" kWh" || f.Label("12.5", "%") != tc.percent {
			t.Errorf("incorrect labels for %s", tc.wire)
		}
		for _, raw := range []string{"", " ", "1.234,56", "1,234.56", "4.2 kW", "10:30", "1.2.3", "00.5", "001234", "+22", "5.", "-.1", "3e5", "NaN", "1/2", "12345 ", "A12.5", "unavailable"} {
			if got := f.Label(raw, "%"); got != raw+"%" {
				t.Errorf("changed non-decimal %q to %q", raw, got)
			}
		}
	}
}

func TestTesseraRegionSameRevisionKeepsControlNumbersRaw(t *testing.T) {
	s := inputFixture(t, false, `"entity":"input_number.target","state":"1234.50","a":{"min":0,"max":5000,"step":0.25,"unit_of_measurement":"kW"}`)
	got := calls(t)
	now := time.Now()
	frames := 0
	s.recv.drawn = func() { frames++ }
	begin := func(seq int, style string) Placed {
		t.Helper()
		a := s.recv.Receive(packet(seq, rev1, `"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":1,"home":0,"numbers":"`+style+`","group_min":1,"percent_space":true`))
		if !a.Applied || a.Status != StatusSynced {
			t.Fatalf("same revision rejected: %s", a.Status)
		}
		return s.View(now).Pages[0].Tiles[0]
	}
	first := begin(5, "comma")
	next := begin(6, "space")
	if frames != 2 {
		t.Fatalf("regional changes triggered %d frames, want two", frames)
	}
	begin(7, "space")
	if frames != 2 {
		t.Fatal("unchanged begin triggered a redundant redraw")
	}
	if first.Value != "1.234,50 kW" || next.Value != "1 234,50 kW" || first.Numbers.Label("1234.00", "") != "1.234,00" {
		t.Fatalf("stale or shared formatter: %q, %q", first.Value, next.Value)
	}
	if next.State != "1234.50" || next.Unit != "kW" || next.Level == nil || next.Level.Value != 1234.5 || next.Level.Step != 0.25 {
		t.Fatal("formatting altered control semantics")
	}
	s.SetLevel(0, next.Entity, 1234.75, now)
	if sent := got(); len(sent) != 1 || sent[0].Service != "input_number.set_value" || sent[0].Templates["value"] != "{{ 1234.75 }}" || sent[0].Data["entity_id"] != next.Entity {
		t.Fatal("regional punctuation entered a service call")
	}
	if p := s.View(now).Pages[0].Tiles[0]; p.State != "1234.75" || p.Value != "1 234,75 kW" || s.recv.Layout().Tiles[0].State != "1234.50" {
		t.Fatalf("optimistic value or receiver state changed incorrectly: %s %s", p.State, p.Value)
	}
}

func TestTesseraRegionIsPerLayoutAndLeavesOtherTextAlone(t *testing.T) {
	const literal = "1234.50"
	l := &Layout{
		Begin: Begin{Numbers: json.RawMessage(`"comma"`), GroupMin: json.RawMessage("1"), PercentSpace: json.RawMessage("true")},
		Pages: []Page{{Items: json.RawMessage(`[{"k":"text","t":"1234.50"}]`)}},
		Tiles: []Tile{
			placedTile(0, 0, "", "sensor.load", literal, `{"unit_of_measurement":"W"}`),
			placedTile(1, 1, "", "number.speed", "36.50", `{"unit_of_measurement":"%"}`),
			placedTile(2, 2, "", "climate.room", "heat", `{"temperature":20.5,"current_temperature":18.5}`),
			placedTile(3, 3, "", "weather.garden", "sunny", `{"temperature":15.5,"temperature_unit":"°C","humidity":54}`),
			placedTile(4, 4, "", "input_text.note", literal, `{"mode":"text"}`),
			placedTile(5, 5, "", "select.channel", literal, `{"options":["1234.50","1000"]}`),
			placedTile(6, 6, "", "fan.bed", "on", `{"percentage":65}`),
			placedTile(7, 7, "", "switch.demo", "on", `{}`),
		},
	}
	l.Tiles[7].O = json.RawMessage(`{"sub":"text:1234.50"}`)
	v := Place(l, 4, 2)
	q := v.Pages[0].Tiles
	if q[0].Value != "1.234,50 W" || q[1].Value != "36,50 %" || !strings.Contains(q[2].Value, "18,5°") || !strings.Contains(q[2].Value, "20,5°") || !strings.Contains(q[3].Value, "15,5°C") || q[3].Weather.Readings[0].Value != "54 %" || !strings.HasSuffix(q[6].Value, "65 %") {
		t.Fatal("missing local numeric label")
	}
	if q[4].Value != literal || q[5].Value != literal || q[5].Choices[0].Value != literal || q[7].Value != literal || v.Pages[0].Bar[0].Text != literal {
		t.Fatal("rewrote a literal value or already formatted text")
	}
	for _, tc := range []struct{ name, want string }{{"point", "1,234.50 W"}, {"space", "1 234,50 W"}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			copy := *l
			copy.Begin.Numbers = json.RawMessage(`"` + tc.name + `"`)
			for range 16 {
				if view := Place(&copy, 4, 2); view.Pages[0].Tiles[0].Value != tc.want || q[0].Numbers.Label(literal, " W") != "1.234,50 W" {
					t.Fatal("per-screen number format leaked")
				}
			}
		})
	}
}

func TestTesseraRegionAppliesToFocusedLampAndBedsideKeys(t *testing.T) {
	s := inputFixture(t, false, `"entity":"light.desk","state":"on","a":{"brightness":160},"o":{}`)
	s.recv.Receive(packet(5, rev1, `"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":1,"home":0,"numbers":"comma","group_min":1,"percent_space":true`))
	p, ok := (LampRef{Index: 0, Entity: "light.desk", Rev: rev1}).Read()
	if !ok || !strings.HasSuffix(p.Value, "63 %") || p.Numbers.Percent(25) != "25 %" {
		t.Fatal("focused lamp lost its live style")
	}
	l := s.recv.Layout()
	if l.Tiles[0].numbers != (NumberFormat{}) {
		t.Fatal("per-view style escaped into tile data")
	}
	l.Tiles[0] = placedTile(0, 0, "", "screen.nightstand", "ok", `{}`)
	l.Tiles = append(l.Tiles, Tile{I: 1, In: new(0), K: json.RawMessage("0"), Entity: "sensor.power", State: "1234.5", A: json.RawMessage(`{"unit_of_measurement":"W"}`)})
	l.Begin.Tiles = 2
	k := Place(l, 4, 2).Pages[0].Tiles[0].Face.Keys[0]
	if k == nil || k.Value != "1.234,5 W" || k.State != "1234.5" {
		t.Fatal("bedside reading lost its layout's number format")
	}
}
func TestTesseraRegionSkipsNumericCodesAndInstants(t *testing.T) {
	f := Begin{Numbers: json.RawMessage(`"point"`)}.numberFormat()
	for _, class := range []string{"date", "timestamp", "enum"} {
		state := "1234567890"
		if got := f.words("", "sensor", state, map[string]any{"device_class": class}); got != state {
			t.Errorf("%s became %s", class, got)
		}
	}
}
