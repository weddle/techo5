//go:build !dot && !spot

package tessera

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func instrumentFixture(t *testing.T, id, state, a, o string, enabled bool) *Screen {
	t.Helper()
	r := lampReceiver(t)
	r.takes(capabilities(gridFor(true, false)))
	r.managerEnabled(enabled)
	hello(t, r)
	for i, body := range []string{
		`"op":"begin","pages":1,"tiles":1,"inbox":"text.synthetic_tile_settings"`,
		`"op":"page","p":0,"sections":[[0,0,4,1,"","","",4]]`,
		fmt.Sprintf(`"op":"tile","i":0,"slot":0,"entity":%q,"state":%q,"name":"Demo","a":%s,"o":%s`, id, state, a, o),
		`"op":"commit"`,
	} {
		resp := r.Receive(packet(i+1, rev1, body))
		if i < 3 && resp.Status != StatusLoading || i == 3 && resp.Status != StatusSynced {
			t.Fatalf("instrument packet %d: %v", i, resp.Status)
		}
	}
	return current.Load()
}

const (
	lampAttributes   = `{"brightness":102,"supported_color_modes":["brightness"]}`
	warmAttributes   = `{"temperature":68,"target_temp_step":0.5,"min_temp":55,"max_temp":80,"hvac_modes":["heat","off"],"supported_features":1}`
	playerAttributes = `{"volume_level":0.3,"supported_features":5}`
	blindAttributes  = `{"device_class":"blind","current_position":60,"supported_features":12}`
)

func instrument(t *testing.T, s *Screen) *Instrument {
	t.Helper()
	c := s.View(time.Now()).Pages[0].Tiles[0].Instrument
	if c == nil || c.Scope == 0 {
		t.Fatal("no live instrument")
	}
	return c
}

func TestConsoleDisabledRemainsAReading(t *testing.T) {
	keyedLampPeer(t, 1)
	got := calls(t)
	s := instrumentFixture(t, "light.desk", "on", lampAttributes, `{}`, false)
	p := s.View(time.Now()).Pages[0].Tiles[0]
	if p.Instrument != nil || p.Value == "" || ConsoleControl(0, p.Entity, rev1, 1, "off", 0) || len(got()) != 0 {
		t.Fatal("disabled console should have a reading without a direct command")
	}
}

func TestConsoleAuthorizedAction(t *testing.T) {
	keyedLampPeer(t, 1)
	for _, tc := range []struct{ id, state, attrs, key, service, field, template string }{
		{"light.desk", "on", lampAttributes, "off", "light.turn_off", "", ""},
		{"light.desk", "on", lampAttributes, "brightness", "light.turn_on", "brightness_pct", "{{ 71 }}"},
		{"light.desk", "off", `{"supported_color_modes":["onoff"]}`, "on", "light.turn_on", "", ""},
		{"climate.heat", "heat", warmAttributes, "temperature", "climate.set_temperature", "temperature", "{{ 71 }}"},
		{"media_player.demo", "playing", playerAttributes, "volume", "media_player.volume_set", "volume_level", "{{ 0.71 }}"},
		{"media_player.demo", "playing", playerAttributes, "pause", "media_player.media_pause", "", ""},
		{"media_player.demo", "paused", `{"supported_features":16384}`, "play", "media_player.media_play", "", ""},
		{"cover.demo", "open", blindAttributes, "position", "cover.set_cover_position", "position", "{{ 71 }}"},
		{"cover.demo", "opening", blindAttributes, "stop", "cover.stop_cover", "", ""},
		{"vacuum.demo", "docked", `{"supported_features":8192}`, "start", "vacuum.start", "", ""},
		{"vacuum.demo", "cleaning", `{"supported_features":4}`, "pause", "vacuum.pause", "", ""},
		{"vacuum.demo", "returning", `{"supported_features":8}`, "stop", "vacuum.stop", "", ""},
	} {
		t.Run(tc.id+"/"+tc.key, func(t *testing.T) {
			s := instrumentFixture(t, tc.id, tc.state, tc.attrs, `{}`, true)
			c := instrument(t, s)
			got := calls(t)
			if ConsoleControl(0, tc.id, rev1, c.Scope, "unrelated", 71) || !ConsoleControl(0, tc.id, rev1, c.Scope, tc.key, 71) || len(got()) != 1 {
				t.Fatalf("dispatch %+v", c)
			}
			sent := got()[0]
			if !sent.Secret || sent.Reply == nil || sent.Service != tc.service || sent.Data["entity_id"] != tc.id || sent.Templates[tc.field] != tc.template {
				t.Fatal("command or destination mismatch")
			}
		})
	}
}

func TestConsoleRejectAmbiguous(t *testing.T) {
	keyedLampPeer(t, 1)
	got := calls(t)
	for _, tc := range []struct{ id, state, attrs, opt string }{
		{"light.desk", "on", lampAttributes, `{"display":"watch"}`},
		{"light.desk", "on", lampAttributes, `{"guard":"lock_only"}`},
		{"light.desk", "unknown", lampAttributes, `{}`},
		{"light.desk", "on", `{"supported_color_modes":["future"]}`, `{}`},
		{"climate.heat", "heat", `{"temperature":65,"min_temp":55,"max_temp":80,"target_temp_step":0,"supported_features":1,"hvac_modes":["heat"]}`, `{}`},
		{"climate.heat", "heat", `{"temperature":65,"min_temp":55,"max_temp":80,"target_temp_step":1,"supported_features":3,"hvac_modes":["heat"]}`, `{}`},
		{"media_player.demo", "playing", playerAttributes, `{"display":"favorite"}`},
		{"media_player.demo", "playing", `{"volume_level":1.1,"supported_features":4}`, `{}`},
		{"media_player.demo", "playing", `{"volume_level":"unknown","supported_features":4}`, `{}`},
		{"cover.demo", "open", `{"device_class":"blind","supported_features":4}`, `{}`},
		{"cover.demo", "open", `{"device_class":"blind","current_position":-1,"supported_features":4}`, `{}`},
		{"switch.demo", "off", `{}`, `{}`},
		{"cover.demo", "open", `{"current_position":60,"supported_features":255}`, `{}`},
		{"cover.demo", "closed", `{"device_class":"garage","current_position":0,"supported_features":255}`, `{}`},
		{"cover.demo", "open", `{"device_class":"blind","current_position":42}`, `{}`},
		{"light.desk", "on", `{"brightness":120}`, `{}`},
		{"light.desk", "on", lampAttributes, `{"tap":"none"}`},
		{"light.desk", "on", lampAttributes, `{"tap":"action","act":{"s":"light.toggle"}}`},
		{"light.desk", "on", lampAttributes, `{"inline":"none"}`},
		{"light.desk", "on", lampAttributes, `{"ask":true}`},
		{"climate.heat", "off", warmAttributes, `{}`},
		{"climate.heat", "heat", `{"temperature":65,"supported_features":1}`, `{}`},
		{"media_player.demo", "idle", `{"volume_level":0.5}`, `{}`},
		{"lock.demo", "locked", `{}`, `{"guard":"lock_only"}`},
		{"lock.demo", "locked", `{}`, `{}`},
		{"lock.demo", "unlocked", `{}`, `{}`},
		{"lock.demo", "jammed", `{}`, `{}`},
		{"vacuum.demo", "docked", `{"supported_features":1}`, `{}`},
		{"vacuum.demo", "unavailable", `{"supported_features":8192}`, `{}`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			s := instrumentFixture(t, tc.id, tc.state, tc.attrs, tc.opt, true)
			if c := s.View(time.Now()).Pages[0].Tiles[0].Instrument; c != nil {
				t.Errorf("unexpected %+v", c)
			}
		})
	}
	if len(got()) != 0 {
		t.Fatal("unintended action")
	}
}

func TestConsoleHasNoLockCommands(t *testing.T) {
	keyedLampPeer(t, 1)
	got := calls(t)
	for _, state := range []string{"locked", "unlocked", "jammed"} {
		s := instrumentFixture(t, "lock.demo", state, `{}`, `{}`, true)
		s.recv.with(func(l *Layout) {
			mark := l.Tiles[0].instrument
			if mark == nil || l.forDisk().Tiles[0].instrument != nil {
				t.Fatal("gesture scope missing or stored")
			}
		})
		raw, _, _, _ := s.tile(0, "lock.demo", time.Now())
		for _, key := range []string{"lock", "unlock", "confirm", "details", "toggle"} {
			if ConsoleControl(0, "lock.demo", rev1, raw.instrument.scope, key, 0) {
				t.Fatal("console must never operate a lock", key)
			}
		}
	}
	if len(got()) != 0 {
		t.Fatal("lock command from console")
	}
}

func TestConsoleRevalidatesRelease(t *testing.T) {
	for _, kind := range []string{"reconnect", "second peer", "permission", "state", "partial", "gesture", "lease", "revision", "panel"} {
		t.Run(kind, func(t *testing.T) {
			leave := keyedLampPeer(t, 1)
			s := instrumentFixture(t, "light.desk", "on", lampAttributes, `{}`, true)
			c := instrument(t, s)
			run := func(v float64) bool { return ConsoleControl(0, "light.desk", rev1, c.Scope, "brightness", v) }
			got := calls(t)
			if run(math.NaN()) || run(math.Inf(1)) || run(-1) || run(101) || run(40) {
				t.Fatal("invalid or unchanged level")
			}
			switch kind {
			case "reconnect":
				leave()
				keyedLampPeer(t, 1)
			case "second peer":
				keyedLampPeer(t, 2)
			case "permission":
				s.recv.managerEnabled(false)
			case "state":
				s.recv.Receive(packet(5, rev1, `"op":"state","i":0,"entity":"light.desk","state":"on","a":`+lampAttributes))
			case "partial":
				s.recv.Receive(packet(5, rev1, `"op":"state","i":0,"state":"on"`))
			case "gesture":
				c.Scope++
			case "lease":
				s.recv.mu.Lock()
				s.recv.manager.seen = time.Now().Add(-managerGrace)
				s.recv.mu.Unlock()
			case "revision":
				hello(t, s.recv)
			case "panel":
				if !OpenPanel(0, "light.desk", rev1) {
					t.Fatal("did not open panel")
				}
			}
			if run(62) || len(got()) != 0 {
				t.Fatal("stale control submitted a command")
			}
		})
	}
}
