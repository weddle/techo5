package tessera

import (
	"testing"
	"time"
)

func TestTesseraLabelPagingWire(t *testing.T) {
	for _, tc := range []struct {
		entity, state, options string
		name, value            bool
	}{
		{"switch.entry", "off", `{}`, true, true},
		{"switch.entry", "off", `{"name_scroll":"off"}`, false, true},
		{"switch.entry", "off", `{"sub_scroll":"off"}`, true, false},
		{"switch.entry", "off", `{"sub_scroll":"off","name_scroll":"off"}`, false, false},
		{"switch.entry", "off", `{"sub_scroll":"on","name_scroll":"on"}`, true, true},
		{"switch.entry", "off", `{"sub_scroll":false,"name_scroll":["on"]}`, false, false},
		{"switch.entry", "unavailable", `{"sub":"text:old"}`, false, false},
		{"switch.entry", "off", `{"tap":"action","act":{"s":"switch.turn_off"}}`, false, false},
		{"light.entry", "off", `{"bk":"0","bt":"e"}`, false, false},
		{"lock.front", "locked", `{}`, false, false},
		{"screen.button", "ok", `{}`, false, false},
		{"input_button.door", "ok", `{}`, false, false},
		{"scene.lights", "ok", `{}`, false, false},
		{"calendar.office", "on", `{}`, false, false},
		{"person.office", "home", `{}`, false, false},
		{"text.masked", "synthetic", `{}`, false, false},
	} {
		s := screenOf(t, [5]string{tc.entity, tc.state, `{}`, tc.options, ""})
		p := s.View(time.Now()).Pages[0].Tiles[0]
		if p.Labels != (LabelPaging{Name: tc.name, Value: tc.value}) {
			t.Errorf("%s %s wrong paging policy", tc.entity, tc.options)
		}
		if tc.entity == "switch.entry" && tc.state == "off" && !p.Taps {
			t.Error("display preference disabled a switch")
		}
		if p.Gone && p.Value == "old" || tc.entity == "text.masked" && p.Value == "synthetic" {
			t.Error("unavailable or protected value exposed")
		}
	}
}
