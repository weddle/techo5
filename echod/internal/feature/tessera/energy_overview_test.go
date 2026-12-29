//go:build !dot && !spot

package tessera

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const usageReport = `"what":"usage","span":"week","back":0,"t0":1798416000,"o":0,"n":7,"now":2,"tb":5,"u":4,"k":["solar","grid"],"s":[[1,0,null,null,null,null,null],[1,2,null,null,null,null,null]],"tot":[1,3]`
const trackedReport = `"what":"devices","span":"week","back":0,"t0":1798416000,"o":0,"n":7,"now":2,"tb":5,"u":4,"pg":0,"pages":1,"per":4,"t":3,"x":1,"max":2,"d":[{"e":"sensor.a","n":"Charger","v":2,"in":1},{"e":"sensor.b","n":"Charger","v":1}]`

func TestEnergyOverviewRead(t *testing.T) {
	keyedLampPeer(t, 1)
	const entity = "screen.energy_today"
	s, events := energyFixture(t, true, entity, `{}`, `{}`)
	s.grid = gridFor(true, false)
	if !OpenPanel(0, entity, rev1) {
		t.Fatal("missing panel")
	}
	nav := func(k string) { PanelNav(0, entity, rev1, cardEnergy(t, s).Key(k)) }
	nav("week")
	seq := 4
	answer := func(view, body string) {
		seq++
		ack := s.recv.Receive(packet(seq, rev1, fmt.Sprintf(`"op":"energy","view":%s,%s`, view, body)))
		if ack.Status != StatusSynced {
			t.Fatalf("unexpected reply status %s", ack.Status)
		}
	}
	primary := (*events)[1].Data["view"]
	answer(primary, usageReport)
	h := cardEnergy(t, s)
	if h.Loading || h.Report == nil || len(*events) != 3 {
		t.Fatalf("missing related read, queries = %d", len(*events))
	}
	request := (*events)[2]
	side := request.Data["view"]
	if request.Name != "esphome.screen_energy" || side == "" || side == primary || request.Data["what"] != "devices" || request.Data["id"] != "" || request.Data["page"] != "0" || request.Data["per"] != "4" || request.Data["span"] != "week" || request.Data["back"] != "0" || request.Data["rev"] != rev1 || request.Data["session"] != session || request.Data["inbox"] != "text.synthetic_tile_settings" {
		t.Fatal("wrong scope for equipment")
	}
	for _, bad := range []string{`"t0":1798502400`, `"u":9`, `"o":3600`, `"now":3`, `"back":1`, `"span":"day"`, `"per":2`, `"pg":1`, `"id":"sensor.branch"`, `"tb":1`, `"d":[{"e":"sensor.partial","n":"Missing","v":null}]`, `"o":null`, `"back":null`, `"now":null`, `"pg":null`, `"t":null`, `"x":null`, `"max":null`} {
		answer(side, trackedReport+","+bad)
		nav("equipment:0")
		if len(*events) != 3 || cardEnergy(t, s).Report != h.Report {
			t.Errorf("mismatched equipment accepted for %s", bad)
		}
	}
	answer(primary, trackedReport)
	nav("equipment:0")
	if len(*events) != 3 {
		t.Fatal("used primary scope to accept side report")
	}
	answer(side, trackedReport)
	nav("row:0")
	nav("equipment:2")
	if len(*events) != 3 || cardEnergy(t, s).Report != h.Report || cardEnergy(t, s).What != "usage" {
		t.Fatal("equipment took over main view or wrong row selected")
	}
	old := cardEnergy(t, s).Key("equipment:0")
	nav("equipment:1")
	if len(*events) != 4 || (*events)[3].Data["id"] != "sensor.b" || (*events)[3].Data["what"] != "device" {
		t.Fatal("did not drill into exact statistic")
	}
	nav("back")
	PanelNav(0, entity, rev1, old)
	if len(*events) != 4 || cardEnergy(t, s).Report != h.Report {
		t.Fatal("return, cache or stale scope")
	}
	nav("equipment:0")
	if len(*events) != 5 || (*events)[4].Data["id"] != "sensor.a" || (*events)[4].Data["what"] != "devices" {
		t.Fatal("did not open group")
	}
	nav("back")
	nav("devices")
	if cardEnergy(t, s).What != "devices" || cardEnergy(t, s).Report == nil || len(*events) != 5 {
		t.Fatal("missing cached equipment tab")
	}
}

func TestEnergyOverviewEligibility(t *testing.T) {
	for _, tc := range []struct {
		name     string
		w, h     int
		from, to string
		request  bool
	}{
		{"fixed", 800, 480, "", "", true},
		{"short", 1920, 240, "", "", false},
		{"thin", 240, 1920, "", "", false},
		{"absent", 1280, 800, `"tb":5`, `"tb":1`, false},
		{"stale", 1280, 800, "", "", false},
		{"unknown source", 1280, 800, `"tot":[1,3]`, `"tot":[null,3]`, false},
		{"no readings", 1280, 800, `[1,0,null,null,null,null,null],[1,2,null,null,null,null,null]`, `[null,null,null,null,null,null,null],[null,null,null,null,null,null,null]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keyedLampPeer(t, 1)
			const entity = "screen.energy_today"
			s, events := energyFixture(t, true, entity, `{}`, `{}`)
			s.grid = gridForSize(tc.w, tc.h)
			if !OpenPanel(0, entity, rev1) {
				t.Fatal("missing panel")
			}
			PanelNav(0, entity, rev1, cardEnergy(t, s).Key("week"))
			if tc.name == "stale" {
				s.recv.feed.until = time.Now().Add(-time.Minute)
			}
			body := strings.Replace(usageReport, tc.from, tc.to, 1)
			s.recv.Receive(packet(5, rev1, fmt.Sprintf(`"op":"energy","view":%d,%s`, cardEnergy(t, s).Scope, body)))
			if cardEnergy(t, s).Loading || (len(*events) == 3) != tc.request {
				t.Fatalf("queries = %d", len(*events))
			}
		})
	}
}

func TestEnergyOverviewScope(t *testing.T) {
	for _, tc := range []string{"explicit tab", "expired", "revoked", "stale feed", "refresh", "solar"} {
		t.Run(tc, func(t *testing.T) {
			keyedLampPeer(t, 1)
			entity, body := "screen.energy_today", usageReport
			if tc == "solar" {
				entity = "screen.solar_today"
				body = strings.NewReplacer(`"usage"`, `"solar"`, `"grid"`, `"return"`, `"u":4`, `"u":6`, `"tot":[1,3]`, `"tot":[1,5]`, `[1,2,`, `[1,4,`).Replace(body)
			}
			s, events := energyFixture(t, true, entity, `{}`, `{}`)
			s.grid = gridFor(true, false)
			if !OpenPanel(0, entity, rev1) {
				t.Fatal("missing panel")
			}
			nav := func(k string) { PanelNav(0, entity, rev1, cardEnergy(t, s).Key(k)) }
			nav("week")
			s.recv.Receive(packet(5, rev1, fmt.Sprintf(`"op":"energy","view":%d,%s`, cardEnergy(t, s).Scope, body)))
			if len(*events) != 3 {
				t.Fatal("missing equipment question")
			}
			side := (*events)[2].Data["view"]
			switch tc {
			case "explicit tab":
				nav("devices")
			case "expired":
				s.panel.energy.asked = time.Now().Add(-energyWait)
			case "stale feed":
				s.recv.feed.until = time.Now().Add(-time.Second)
			case "revoked":
				s.recv.managerEnabled(false)
				if s.View(time.Now()).Panel != nil || len(*events) != 3 {
					t.Fatal("equipment survived lost permission")
				}
				return
			case "refresh":
				a := s.panel.energy
				a.recent[0].at = time.Now().Add(-energyFresh)
				s.stepEnergy(0, entity, rev1, 0, a.Scope, "tick")
			}
			s.recv.Receive(packet(6, rev1, fmt.Sprintf(`"op":"energy","view":%s,%s`, side, trackedReport)))
			h := cardEnergy(t, s)
			if tc == "solar" {
				if h.What != "solar" || h.Equipment == nil || h.Equipment.Tracked != 3 || *h.Report.Total != 6 {
					t.Fatal("mixed household usage into generation")
				}
				nav("usage")
				s.recv.Receive(packet(7, rev1, fmt.Sprintf(`"op":"energy","view":%d,%s`, cardEnergy(t, s).Scope, usageReport)))
				if len(*events) != 4 || cardEnergy(t, s).Equipment == nil {
					t.Fatal("same-window cache not reused")
				}
				return
			}
			if h.Equipment != nil {
				t.Fatal("stale or unsolicited report")
			}
			if tc == "explicit tab" && (h.What != "devices" || !h.Loading || len(*events) != 4) {
				t.Fatal("late reply stole Devices tab")
			}
			if tc == "refresh" {
				s.recv.Receive(packet(7, rev1, fmt.Sprintf(`"op":"energy","view":%d,%s`, h.Scope, usageReport)))
				if cardEnergy(t, s).Loading || len(*events) != 4 {
					t.Fatal("background refresh issued another read")
				}
			}
		})
	}
}

func TestEnergyOverviewNullTotals(t *testing.T) {
	raw := "{\"view\":2," + strings.Replace(usageReport, "[1,3]", "[null,0]", 1) + "}"
	d := decodeEnergy([]byte(raw), energyQuery{what: "usage", span: "week"}, 2)
	if d == nil || d.SourceTotal(0) != nil || d.SourceTotal(1) == nil || *d.SourceTotal(1) != 0 {
		t.Fatal("missing and explicit zero combined")
	}
}
