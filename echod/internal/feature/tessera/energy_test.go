//go:build !dot && !spot

package tessera

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const houseFlow = `{"h":7,"p":[50,100,0,0,70,80],"d":[{"e":"sensor.desk","n":"Desk","w":42}]}`

func energyFixture(t *testing.T, enabled bool, entity, options, extra string) (*Screen, *[]component.Event) {
	t.Helper()
	r := lampReceiver(t)
	r.managerEnabled(enabled)
	hello(t, r)
	for n, msg := range []string{
		`"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":1`,
		`"op":"page","p":0,"title":"Home"`,
		fmt.Sprintf(`"op":"tile","i":0,"slot":0,"entity":%q,"name":"Power","state":"ok","a":{},"o":%s,"x":%s`, entity, options, extra),
		`"op":"commit"`,
	} {
		a := r.Receive(packet(n+1, rev1, msg))
		if n < 3 && a.Status != StatusLoading || n == 3 && a.Status != StatusSynced {
			t.Fatalf("energy packet %d: %s", n+1, a.Status)
		}
	}
	var fired []component.Event
	t.Cleanup(component.Fire.Listen(func(e component.Event) { fired = append(fired, e) }))
	return current.Load(), &fired
}

func cardEnergy(t *testing.T, s *Screen) *EnergyView {
	t.Helper()
	p := s.View(time.Now()).Panel
	if p == nil || p.Energy == nil || p.History != nil {
		t.Fatal("missing energy card")
	}
	return p.Energy
}

func TestEnergyRoleAndConsent(t *testing.T) {
	const entity = "screen.energy"
	noMotion := calls(t)
	for _, tc := range []struct {
		enabled bool
		opt     string
		peer    int
	}{
		{false, `{}`, 1}, {true, `{}`, 0}, {true, `{}`, 2}, {true, `{"tap":"none"}`, 1}, {true, `{"display":"watch"}`, 1}, {true, `{"tap":"action"}`, 1},
	} {
		t.Run(fmt.Sprintf("%t/%d/%s", tc.enabled, tc.peer, tc.opt), func(t *testing.T) {
			for i := range tc.peer {
				keyedLampPeer(t, byte(i+1))
			}
			s, got := energyFixture(t, tc.enabled, entity, tc.opt, houseFlow)
			p := s.View(time.Now()).Pages[0].Tiles[0]
			if p.Face.Power == nil || p.EnergyLink() != 0 || OpenPanel(0, entity, rev1) || OpenEnergy(0, entity, rev1, 1, "solar") || len(*got) > 0 {
				t.Fatal("unexpected live link")
			}
		})
	}
	keyedLampPeer(t, 1)
	s, got := energyFixture(t, true, entity, `{}`, houseFlow)
	grant := s.View(time.Now()).Pages[0].Tiles[0].EnergyLink()
	if grant == 0 || OpenEnergy(0, entity, rev1, grant+1, "solar") || OpenEnergy(0, entity, rev1, grant, "device:sensor.wrong") || OpenEnergy(0, entity, rev1, grant, "device:light.desk") {
		t.Fatal("bad source/grant")
	}
	for n, target := range []string{"solar", "storage", "devices", "device:sensor.desk", ""} {
		if !OpenEnergy(0, entity, rev1, grant, target) {
			t.Fatalf("missing %s", target)
		}
		what, id, _ := strings.Cut(target, ":")
		if what == "" {
			what = "usage"
		}
		e := (*got)[n]
		if e.Name != "esphome.screen_energy" || e.Data["id"] != id || e.Data["what"] != what || e.Data["rev"] != rev1 || e.Data["session"] != session || e.Data["inbox"] != "text.synthetic_tile_settings" || e.Data["span"] != "day" || e.Data["back"] != "0" || e.Data["page"] != "0" || e.Data["per"] != "4" {
			t.Fatal("request identity")
		}
		PanelNav(0, entity, rev1, cardEnergy(t, s).Key("back"))
	}
	before := len(*got)
	stale := s.recv.Layout()
	s.recv.Restore(stale)
	if OpenPanel(0, entity, rev1) || len(*got) != before || len(noMotion()) > 0 {
		t.Fatal("restored layout opened or direct action")
	}
}

func TestEnergyDeviceAndDates(t *testing.T) {
	keyedLampPeer(t, 1)
	const entity = "sensor.desk"
	s, got := energyFixture(t, true, entity, `{}`, `{"eh":1}`)
	if !s.Tap(0, entity, time.Now()) || !OpenPanel(0, entity, rev1) || len(*got) != 1 || (*got)[0].Name != "esphome.screen_energy" || (*got)[0].Data["id"] != entity {
		t.Fatal("marked sensor")
	}
	next := func(key string) { PanelNav(0, entity, rev1, cardEnergy(t, s).Key(key)) }
	next("usage")
	next("later")
	next("solar")
	next("row:0")
	PanelNav(0, entity, rev1, "panel-history-24")
	if len(*got) != 1 {
		t.Fatal("sensor requested the house or a second protocol")
	}
	next("week")
	next("earlier")
	next("later")
	if len(*got) != 4 || (*got)[2].Data["back"] != "1" {
		t.Fatal("date controls")
	}
	for n, v := range []int{3, 4} {
		a := s.recv.Receive(packet(n+5, rev1, fmt.Sprintf(`"op":"energy","what":"device","id":"sensor.desk","span":"week","back":0,"view":%d,"t0":1798502400,"o":3600,"n":7,"now":4,"tb":7,"u":6,"k":["c1"],"s":[[null,0,1,2,3,null,null]],"tot":[6]`, v)))
		if a.Status != StatusSynced || cardEnergy(t, s).Loading != (v == 3) {
			t.Fatal("stale or missing energy report")
		}
	}
	h := cardEnergy(t, s)
	if h.Tab("usage") || h.Tab("solar") || h.Report.Series[0][0] != nil || *h.Report.Series[0][1] != 0 {
		t.Fatal("wrong privileges or missing sample")
	}
	next("devices")
	if len(*got) != 4 {
		t.Fatal("device escaped to house")
	}
	a := s.recv.Receive(packet(7, rev1, `"op":"state","i":0,"entity":"sensor.desk","state":"2","a":{}`))
	if a.Status != StatusSynced || s.View(time.Now()).Panel != nil || !OpenPanel(0, entity, rev1) || (*got)[4].Name != "esphome.screen_history" {
		t.Fatal("stale marker or ordinary history lost")
	}
}

func TestEnergyInspectGroupsAndReturn(t *testing.T) {
	keyedLampPeer(t, 1)
	const entity = "screen.energy_today"
	s, got := energyFixture(t, true, entity, `{}`, `{}`)
	if !OpenPanel(0, entity, rev1) {
		t.Fatal("missing panel")
	}
	next := func(key string) { PanelNav(0, entity, rev1, cardEnergy(t, s).Key(key)) }
	next("week")
	reply := func(seq int, content string) {
		a := s.recv.Receive(packet(seq, rev1, fmt.Sprintf(`"op":"energy","span":"week","back":0,"view":%d,"t0":1798502400,"o":0,"n":7,"now":4,"tb":7,"u":5,%s`, cardEnergy(t, s).Scope, content)))
		if a.Status != StatusSynced || cardEnergy(t, s).Loading {
			t.Fatal("missing reply")
		}
	}
	reply(5, `"what":"usage","k":["grid"],"s":[[1,1,1,1,1,null,null]],"tot":[5]`)
	next("devices")
	reply(6, `"what":"devices","pg":0,"pages":2,"per":4,"max":2,"t":3,"x":2,"d":[{"e":"sensor.branch","n":"Workspace","v":2,"c":6,"in":1}]`)
	row := cardEnergy(t, s).Key("row:0")
	next("next")
	if (*got)[3].Data["page"] != "1" {
		t.Fatal("device paging")
	}
	PanelNav(0, entity, rev1, row)
	next("usage")
	next("devices")
	if len(*got) != 4 || cardEnergy(t, s).Report.Page != 0 {
		t.Fatal("cache or stale row")
	}
	next("row:0")
	if (*got)[4].Data["id"] != "sensor.branch" || (*got)[4].Data["what"] != "devices" {
		t.Fatal("missing branch")
	}
	reply(7, `"what":"devices","id":"sensor.branch","pg":0,"pages":1,"per":4,"max":2,"t":2,"x":0,"d":[{"e":"meter:computer","n":"Desk","v":2,"c":2}]`)
	next("row:0")
	if (*got)[5].Data["id"] != "meter:computer" || (*got)[5].Data["what"] != "device" {
		t.Fatal("missing child")
	}
	next("back")
	next("back")
	if len(*got) != 6 || cardEnergy(t, s).Report.Rows[0].Name != "Workspace" {
		t.Fatal("incorrect back history")
	}
	// Let a refresh finish while a previous report is still on screen.
	s.mu.Lock()
	for i := range s.panel.energy.recent {
		s.panel.energy.recent[i].at = time.Now().Add(-energyFresh)
	}
	scope := s.panel.energy.Scope
	s.mu.Unlock()
	s.stepEnergy(0, entity, rev1, 0, scope, "tick")
	stale := cardEnergy(t, s).Key("row:0")
	reply(8, `"what":"devices","pg":0,"pages":1,"per":4,"max":2,"t":2,"x":0,"d":[{"e":"sensor.new","n":"New","v":2,"c":2}]`)
	PanelNav(0, entity, rev1, stale)
	if len(*got) != 7 || cardEnergy(t, s).Report.Rows[0].Name != "New" {
		t.Fatal("stale refresh hit")
	}
	saved, _ := json.Marshal(s.recv.Layout())
	if strings.Contains(string(saved), "sensor.branch") || strings.Contains(string(saved), "computer") {
		t.Fatal("panel leaked into layout")
	}
	next("back")
	if PanelOpen() {
		t.Fatal("did not close")
	}
}

func TestEnergyExpiryAndInvalidation(t *testing.T) {
	leave := keyedLampPeer(t, 1)
	const entity = "screen.solar_today"
	s, got := energyFixture(t, true, entity, `{}`, `{}`)
	if !OpenPanel(0, entity, rev1) || (*got)[0].Data["what"] != "solar" {
		t.Fatal("solar tile")
	}
	tick := func() {
		s.mu.Lock()
		s.panel.energy.asked = time.Now().Add(-energyWait)
		view := s.panel.energy.Scope
		s.mu.Unlock()
		s.stepEnergy(0, entity, rev1, 0, view, "tick")
	}
	tick()
	tick()
	if len(*got) != 2 || !cardEnergy(t, s).TimedOut {
		t.Fatal("one bounded retry")
	}
	PanelNav(0, entity, rev1, cardEnergy(t, s).Key("retry"))
	if len(*got) != 3 || !cardEnergy(t, s).Loading {
		t.Fatal("manual retry")
	}
	old := cardEnergy(t, s).Key("week")
	leave()
	keyedLampPeer(t, 1)
	PanelNav(0, entity, rev1, old)
	if s.View(time.Now()).Panel != nil || OpenPanel(0, entity, rev1) || len(*got) != 3 {
		t.Fatal("reconnected peer inherited live report")
	}
}

func TestEnergyMalformedData(t *testing.T) {
	const good = `{"op":"energy","what":"storage","span":"week","view":2,"t0":1798502400,"o":0,"n":7,"now":3,"tb":7,"u":6,"k":["battery","charge"],"s":[[0,1,2,3,null,null,null],[1,1,1,1,null,null,null]],"tot":[6,4],"sp":[3,1,5,1],"sc":[20,50,40,70,null,null,null],"bt":[["Loft",40,8]]}`
	for _, bad := range []string{"", "n\":3", "u\":-1", "tb\":8", "now\":8", "t0\":-2", "view\":5", "k\":[\"gas\"]", "tot\":[1]", "s\":[[1],[2]]", "sc\":[120]", "bt\":[[1]]", "sp\":[]", "id\":\"unrequested\""} {
		raw := good
		if bad != "" {
			raw = strings.TrimSuffix(raw, "}") + `,"` + bad + "}"
		}
		if (decodeEnergy([]byte(raw), energyQuery{what: "storage", span: "week"}, 2) != nil) != (bad == "") {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestEnergyRecorderBucketCounts(t *testing.T) {
	for _, span := range []string{"day", "month"} {
		for _, count := range []int{22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32} {
			series := make([]*float64, count)
			series[0], series[count-1] = new(0.), new(3.)
			buckets, err := json.Marshal(series)
			if err != nil {
				t.Fatal(err)
			}
			raw := fmt.Sprintf(`{"what":"usage","span":%q,"view":2,"t0":1798502400,"n":%d,"now":%d,"u":3,"k":["grid"],"s":[%s],"tot":[3]}`, span, count, count-1, buckets)
			report := decodeEnergy([]byte(raw), energyQuery{what: "usage", span: span}, 2)
			want := span == "day" && count >= 23 && count <= 25 || span == "month" && count >= 28 && count <= 31
			if (report != nil) != want {
				t.Fatalf("%s: %d reported buckets, want valid=%t", span, count, want)
			}
			if want && (report.Series[0][0] == nil || *report.Series[0][0] != 0 || report.Series[0][1] != nil || report.Series[0][count-1] == nil || *report.Series[0][count-1] != 3) {
				t.Fatalf("%s: lost a sample or a gap at %d buckets", span, count)
			}
		}
	}
}
