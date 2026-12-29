//go:build !dot && !spot

package display

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraRegionAdjustmentsAndHistory(t *testing.T) {
	l := tessOneControl("input_number.threshold", "1234.5", `{"min":0,"max":5000,"step":0.25,"unit_of_measurement":"W"}`, `{}`, "")
	l.Begin.Numbers = json.RawMessage(`"comma"`)
	l.Begin.GroupMin = json.RawMessage("1")
	l.Begin.PercentSpace = json.RawMessage("true")
	p := tessera.Place(l, 4, 2).Pages[0].Tiles[0]
	for _, tc := range []struct {
		kind  string
		value float64
		want  string
	}{
		{"value", 1234.75, "1.234,75 W"},
		{"value", 0.000025, "0,000025 W"},
		{"temperature", 21.5, "21,5°"},
		{"position", 40.1, "40 %"},
	} {
		if got := tessLevelLabel(p, dashboard.Adjust{Kind: tc.kind}, tc.value); got != tc.want {
			t.Errorf("%s: %s", tc.kind, got)
		}
	}
	h := &tessera.History{Start: 1, End: 3601, Dec: 3, Unit: "W", Values: []*float64{new(1200.5)}}
	if text := historyReading(p, h, dashAdjusting{entity: p.Entity, kind: historyCursor}); !strings.Contains(text, "1.200,500 W") {
		t.Errorf("missing cursor precision %s", text)
	}
	h.Unit = "%"
	if text := historyValue(p.Numbers, h, 45.5); text != "45,500 %" {
		t.Errorf("history percent %s", text)
	}
	h.Words = [][]string{{"1234.5", "1,234.50"}}
	if text := historyReading(p, h, dashAdjusting{}); text != "1,234.50" {
		t.Errorf("translated history label changed %s", text)
	}

	l.Begin.Numbers = nil
	q := tessera.Place(l, 4, 2).Pages[0].Tiles[0]
	if text := tessLevelLabel(q, dashboard.Adjust{Kind: "value"}, 1234.75); text != "1234.75 W" {
		t.Errorf("unknown style changed label %s", text)
	}
	if text := historyValue(q.Numbers, h, 45.5); text != "45.500%" {
		t.Errorf("unknown style changed raw percent %s", text)
	}
}
