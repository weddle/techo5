package tessera

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTesseraConfiguredTaps(t *testing.T) {
	now := time.Now()
	got := calls(t)
	s := screenOf(t,
		[5]string{"automation.hall", "on", `{}`, `{"tap":"run"}`, ""},
		[5]string{"light.desk", "off", `{}`, `{"tap":"action","act":{"s":"light.turn_off"}}`, ""},
		[5]string{"remote.tv", "on", `{}`, `{"tap":"action","act":{"s":"remote.send_command","d":[["command","play"],["device","tv"]]}}`, ""},
		[5]string{"light.desk", "off", `{}`, `{"tap":"action","act":{"s":"light.turn_on","t":[["brightness_pct","{{ \"30\" | from_json }}"],["rgb_color","{{ \"[1,2,3]\" | from_json }}"]]}}`, ""},
		[5]string{"cover.blind", "open", `{"device_class":"blind"}`, `{"tap":"toggle"}`, ""},
		[5]string{"fan.ceiling", "on", `{"percentage":35}`, `{"tap":"detail"}`, ""},
	)
	for i, p := range s.View(now).Pages[0].Tiles {
		if !p.Taps || s.Tap(i, p.Entity, now) != (i == 5) {
			t.Errorf("tile %d did not use its configured action", i)
		}
	}
	c := got()
	if len(c) != 5 {
		t.Fatalf("got %d calls", len(c))
	}
	for i, want := range []string{"automation.trigger", "light.turn_off", "remote.send_command", "light.turn_on", "cover.toggle"} {
		if c[i].Service != want || c[i].Data["entity_id"] != s.View(now).Pages[0].Tiles[i].Entity {
			t.Errorf("tile %d called %q for %q", i, c[i].Service, c[i].Data["entity_id"])
		}
	}
	if !c[2].Secret || c[2].Data["command"] != "play" || c[2].Data["device"] != "tv" {
		t.Error("lost remote command")
	}
	if !c[3].Secret || c[3].Templates["brightness_pct"] != `{{ "30" | from_json }}` || c[3].Templates["rgb_color"] != `{{ "[1,2,3]" | from_json }}` {
		t.Error("typed fields changed")
	}
	if s.View(now).Pages[0].Tiles[1].On {
		t.Error("turning an off light off predicted on")
	}
}

func TestTesseraExplicitRequestsFailClosed(t *testing.T) {
	now := time.Now()
	got := calls(t)
	for _, opt := range []string{
		`{"tap":"none","inline":"slider","controls":"brightness"}`,
		`{"tap":"action"}`, `{"tap":["action"]}`, `{"tap":"run"}`, `{"tap":"plugin:test.command"}`,
		`{"bt":"e","bk":"0"}`, `{"tap":"other"}`,
		`{"tap":"action","act":{"s":"switch.toggle"}}`,
		`{"tap":"action","act":{"s":"light.turn_off","d":[["entity_id","light.other"]]}}`,
		`{"tap":"action","act":{"s":"light.turn_on","d":[["effect","{{ 1+1 }}"]]}}`,
		`{"tap":"action","act":{"s":"light.turn_on","t":[["brightness","{{ 5 * 5 }}"]]}}`,
		`{"tap":"action","act":{"s":"light.turn_on","d":[["brightness","100"],["brightness","200"]]}}`,
		`{"tap":"action","act":{"s":"light.turn_on","t":[["brightness","{{ \"{}\" | from_json }}"]]}}`,
		`{"tap":"action","act":{"s":"light.turn_on","target":"light.other"}}`,
	} {
		s := screenOf(t, [5]string{"light.desk", "on", `{"brightness":100}`, opt, ""})
		if p := s.View(now).Pages[0].Tiles[0]; !p.Passive || p.Taps || p.Level != nil || len(p.Controls) > 0 {
			t.Errorf("active tile for %s", opt)
		}
		s.Tap(0, "light.desk", now)
		s.SetLevel(0, "light.desk", 60, now)
	}
	s := screenOf(t,
		[5]string{"lock.front", "locked", `{}`, `{"guard":"lock_only","tap":"action","act":{"s":"lock.unlock"}}`, ""},
		[5]string{"media_player.tv", "playing", `{}`, `{"display":"favorite"}`, ""},
		[5]string{"cover.entry", "closed", `{"device_class":"gate","current_position":0}`, `{"controls":"position"}`, ""},
		[5]string{"light.back", "unavailable", `{"brightness":255}`, `{}`, ""},
		[5]string{"light.a,light.b", "on", `{}`, `{"tap":"action","act":{"s":"light.turn_off"}}`, ""},
		[5]string{"fan.off", "on", `{"percentage":40}`, `{"inline":"none"}`, ""},
	)
	for i, p := range s.View(now).Pages[0].Tiles {
		if i != 2 && i != 5 {
			s.Tap(i, p.Entity, now)
			s.Tap(i, p.Entity, now)
		}
		s.SetLevel(i, p.Entity, 70, now)
	}
	if n := len(got()); n != 0 {
		t.Fatalf("%d unintended calls", n)
	}
}

func TestTesseraConfirmationScope(t *testing.T) {
	now := time.Now()
	got := calls(t)
	s := screenOf(t, [5]string{"lock.front", "locked", `{}`, `{}`, ""})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	now = now.Add(time.Second)
	s.Tap(0, "lock.front", now)
	l := s.recv.Layout()
	l.Rev = "123456789abcdef0"
	s.recv.Restore(l)
	now = now.Add(time.Second)
	s.Tap(0, "lock.front", now)
	l.Tiles[0].Entity = "lock.back"
	s.recv.Restore(l)
	now = now.Add(time.Second)
	s.Tap(0, "lock.back", now)
	l.Tiles[0].O = json.RawMessage(`{"guard":"confirm"}`)
	s.recv.Restore(l)
	now = now.Add(time.Second)
	s.Tap(0, "lock.back", now)
	CancelPending()
	now = now.Add(time.Second)
	s.Tap(0, "lock.back", now)
	if len(got()) != 0 {
		t.Fatal("confirmation crossed layout, entity, options or navigation")
	}
	now = now.Add(time.Second)
	s.Tap(0, "lock.back", now)
	if c := got(); len(c) != 1 || c[0].Service != "lock.unlock" || c[0].Data["entity_id"] != "lock.back" {
		t.Fatal("same lock did not unlock on second tap")
	}
}
