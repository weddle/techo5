package tessera

import (
	"testing"
	"time"
)

func TestTesseraLampCommands(t *testing.T) {
	now := time.Now()
	got := calls(t)
	const a = `{"brightness":204,"supported_color_modes":["color_temp","rgb"],"hs_color":[210,65],"min_color_temp_kelvin":2200,"max_color_temp_kelvin":6100}`
	s := screenOf(t, [5]string{"light.test", "on", a, `{"presets":[{"b":25}]}`, ""},
		[5]string{"light.test", "on", a, `{"presets":[{"b":80}]}`, ""},
		[5]string{"light.test", "on", a, `{"tap":"none"}`, ""},
		[5]string{"light.test", "off", `{"supported_color_modes":["onoff"]}`, `{}`, ""})
	ref := LampRef{Index: 1, Entity: "light.test", Rev: rev1}
	for j, op := range []struct {
		kind     string
		v        int
		key, val string
	}{
		{"hue", 146, "hs_color", "{{ [146,65] }}"},
		{"saturation", 78, "hs_color", "{{ [146,78] }}"},
		{"white", 3000, "color_temp_kelvin", "{{ 3000 }}"},
		{"hue", 25, "hs_color", "{{ [25,100] }}"},
		{"brightness", 32, "brightness_pct", "{{ 32 }}"},
		{"preset:0", 0, "brightness_pct", "{{ 80 }}"},
	} {
		if !ref.adjust(s, op.kind, op.v, now) {
			t.Fatalf("skipped %+v", op)
		}
		c := got()
		if len(c) != j+1 || !c[j].Secret || c[j].Service != "light.turn_on" || c[j].Data["entity_id"] != ref.Entity || len(c[j].Templates) != 1 || c[j].Templates[op.key] != op.val {
			t.Fatalf("wrong call %+v for %+v", c, op)
		}
	}
	if !ref.adjust(s, "brightness", 0, now) || got()[6].Service != "light.turn_off" {
		t.Fatal("zero did not switch off")
	}
	for _, x := range []struct {
		kind string
		v    int
	}{{"brightness", 101}, {"white", 6101}, {"white", 2199}, {"hue", 361}, {"saturation", -1}, {"preset:1", 0}, {"arbitrary", 0}} {
		if ref.adjust(s, x.kind, x.v, now) {
			t.Errorf("accepted %+v", x)
		}
	}
	for _, wrong := range []LampRef{{Index: 1, Entity: ref.Entity, Rev: "old"}, {Index: 2, Entity: ref.Entity, Rev: rev1}, {Index: 3, Entity: ref.Entity, Rev: rev1}, {Index: 1, Entity: "light.other", Rev: rev1}} {
		if wrong.adjust(s, "hue", 220, now) || wrong.adjust(s, "brightness", 66, now) {
			t.Error("stale, passive or unsupported action")
		}
	}
	if len(got()) != 7 {
		t.Errorf("extra calls %+v", got())
	}
}
