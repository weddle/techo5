package tessera

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestTesseraSelectAndRemoteUseCurrentOptions(t *testing.T) {
	got := calls(t)
	now := time.Now()
	s := screenOf(t,
		[5]string{"input_select.room", "office", `{"options":["office","kitchen"]}`, `{"controls":"stepper"}`, `{"ol":["Office","Kitchen"]}`},
		[5]string{"remote.tv", "on", `{"supported_features":4,"activity_list":["TV","Music"],"current_activity":"TV"}`, `{}`, `{"keys":["UP","DOWN","LEFT","RIGHT","CENTER","BACK","HOME","","VOLUME_UP","VOLUME_DOWN","MUTE"]}`},
	)
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	v := s.View(now)
	if p := v.Pages[0].Tiles[0]; p.Value != "Office" || len(p.Choices) != 2 || p.Choices[1] != (Choice{"kitchen", "Kitchen"}) {
		t.Fatal("select option labels lost")
	}
	if !s.Tap(0, "input_select.room", now) || !s.Tap(1, "remote.tv", now) || len(got()) != 0 {
		t.Error("opening a picker or remote must not send a command")
	}
	s.Control(0, "input_select.room", "choice:Kitchen", now)
	s.Control(0, "input_select.room", "choice:kitchen", now)
	s.Control(1, "remote.tv", "command:UP", now)
	if p := s.View(now).Pages[0].Tiles[0]; p.Value != "Kitchen" {
		t.Error("pending option did not use its label")
	}
	s.recv.with(func(l *Layout) { l.Tiles[0].A = json.RawMessage(`{"options":["office","bath"]}`) })
	s.Control(0, "input_select.room", "choice:kitchen", now)
	if len(got()) != 1 || got()[0].Service != "input_select.select_option" || got()[0].Data["option"] != "kitchen" {
		t.Fatalf("bad choice calls: %+v", got())
	}
	if OpenPanel(1, "remote.tv", "old") || !OpenPanel(1, "remote.tv", v.Rev) {
		t.Fatal("remote panel did not check its revision")
	}
	panel := s.View(now).Panel
	if panel == nil || len(panel.Tile.Commands) != 10 || panel.Tile.Commands[7].Position != 8 {
		t.Fatal("remote keypad changed positions around a blank")
	}
	s.Control(0, "input_select.room", "choice:bath", now)
	s.Control(1, "remote.tv", "activity:Other", now)
	s.Control(1, "remote.tv", "activity:Music", now)
	s.Control(1, "remote.tv", "command:NOT_A_KEY", now)
	s.Control(1, "remote.tv", "command:VOLUME_DOWN", now)
	s.recv.with(func(l *Layout) { l.Tiles[1].X = nil })
	s.Control(1, "remote.tv", "command:VOLUME_DOWN", now)
	s.Control(1, "remote.tv", "activity:Music", now)
	if c := got(); len(c) != 3 || c[2].Service != "remote.turn_on" || c[2].Data["activity"] != "Music" || c[1].Service != "remote.send_command" || c[1].Data["command"] != "VOLUME_DOWN" {
		t.Errorf("bad remote calls: %+v", c)
	}
	s.recv.with(func(l *Layout) { l.Rev = "changed" })
	if s.View(now).Panel != nil || PanelOpen() {
		t.Error("stale panel survived a revision change")
	}
}

func TestTesseraSetpointsAndModes(t *testing.T) {
	got := calls(t)
	now := time.Now()
	s := screenOf(t,
		[5]string{"number.gain", "0.2", `{"min":-1,"max":0.4,"step":0.1,"unit_of_measurement":"dB"}`, `{"controls":"stepper"}`, ""},
		[5]string{"humidifier.office", "on", `{"humidity":40,"min_humidity":30,"max_humidity":80,"target_humidity_step":5,"mode":"eco","available_modes":["auto","eco"],"supported_features":1}`, `{"controls":"setpoint_mode"}`, ""},
		[5]string{"water_heater.tank", "eco", `{"temperature":50,"min_temp":30,"max_temp":65,"target_temp_step":1,"supported_features":3,"operation_list":["eco","gas"]}`, `{"controls":"setpoint_mode"}`, ""},
	)
	for i := 0; i < 3; i++ {
		s.Control(0, "number.gain", "up", now)
	}
	s.adjust(0, "number.gain", "value", math.NaN(), now)
	s.adjust(0, "number.gain", "value", math.Inf(1), now)
	s.Control(1, "humidifier.office", "down", now)
	s.Control(1, "humidifier.office", "mode:bad", now)
	s.Control(1, "humidifier.office", "mode:auto", now)
	s.Control(2, "water_heater.tank", "up", now)
	s.Control(2, "water_heater.tank", "mode:gas", now)
	c := got()
	if len(c) != 6 {
		t.Fatalf("got %d calls, want six: %+v", len(c), c)
	}
	if c[0].Templates["value"] != "{{ 0.3 }}" || c[1].Templates["value"] != "{{ 0.4 }}" {
		t.Errorf("number step drifted or overflowed: %+v", c[:2])
	}
	if c[2].Service != "humidifier.set_humidity" || c[2].Templates["humidity"] != "{{ 35 }}" || c[3].Service != "humidifier.set_mode" || c[3].Data["mode"] != "auto" {
		t.Errorf("humidity: %+v", c[2:4])
	}
	if c[4].Service != "water_heater.set_temperature" || c[4].Templates["temperature"] != "{{ 51 }}" || c[5].Service != "water_heater.set_operation_mode" || c[5].Data["operation_mode"] != "gas" {
		t.Errorf("water heater: %+v", c[4:])
	}
}

func TestTesseraControlRowsRespectFeaturesAndGuards(t *testing.T) {
	got := calls(t)
	now := time.Now()
	s := screenOf(t,
		[5]string{"cover.slats", "open", `{"current_position":50,"current_tilt_position":0,"supported_features":132}`, `{"controls":"position_tilt"}`, ""},
		[5]string{"cover.garage", "closed", `{"current_position":0,"current_tilt_position":0,"device_class":"garage"}`, `{"controls":"buttons_tilt"}`, ""},
		[5]string{"timer.tea", "idle", `{}`, `{"controls":"buttons"}`, ""},
		[5]string{"vacuum.floor", "cleaning", `{"supported_features":20}`, `{"controls":"buttons"}`, ""},
		[5]string{"media_player.room", "playing", `{"volume_level":0.4,"supported_features":4}`, `{"controls":"volume_playback"}`, ""},
		[5]string{"cover.awning", "open", `{"supported_features":80}`, `{"controls":"buttons_tilt"}`, ""},
	)
	s.adjust(0, "cover.slats", "tilt", 42, now)
	if p := s.View(now).Pages[0].Tiles[0]; p.Tilt == nil || p.Tilt.Value != 42 || p.Level.Value != 50 {
		t.Fatal("tilt changed position")
	}
	s.adjust(0, "cover.slats", "position", 60, now)
	s.adjust(1, "cover.garage", "tilt", 42, now)
	s.adjust(1, "cover.garage", "position", 60, now)
	s.Control(1, "cover.garage", "open", now)
	if len(got()) != 2 || !s.View(now).Pages[0].Tiles[1].Confirm {
		t.Fatal("a garage control bypassed confirmation")
	}
	s.Control(1, "cover.garage", "open", now.Add(time.Second))
	s.Control(2, "timer.tea", "cancel", now)
	s.Control(2, "timer.tea", "start", now)
	s.Control(2, "timer.tea", "pause", now)
	s.Control(2, "timer.tea", "cancel", now)
	s.Control(3, "vacuum.floor", "pause", now)
	s.Control(3, "vacuum.floor", "stop", now)
	s.Control(3, "vacuum.floor", "dock", now)
	s.adjust(4, "media_player.room", "volume", 65, now)
	s.Control(5, "cover.awning", "open", now)
	s.Control(5, "cover.awning", "tilt-close", now)
	s.Control(5, "cover.awning", "tilt-stop", now)
	want := []string{"cover.set_cover_tilt_position", "cover.set_cover_position", "cover.open_cover", "timer.start", "timer.pause", "timer.cancel", "vacuum.pause", "vacuum.return_to_base", "media_player.volume_set", "cover.stop_cover_tilt"}
	c := got()
	if len(c) != len(want) {
		t.Fatalf("got %d calls, want %d: %+v", len(c), len(want), c)
	}
	for i, service := range want {
		if c[i].Service != service {
			t.Errorf("call %d = %s, want %s", i, c[i].Service, service)
		}
	}
	if c[0].Templates["tilt_position"] != "{{ 42 }}" || c[1].Templates["position"] != "{{ 60 }}" || c[8].Templates["volume_level"] != "{{ 0.65 }}" {
		t.Error("slider targeted the wrong property")
	}
}

func TestTesseraPanelDismissForgetsConfirmation(t *testing.T) {
	now := time.Now()
	got := calls(t)
	s := screenOf(t, [5]string{"cover.entry", "closed", `{"device_class":"gate"}`, `{"controls":"buttons"}`, ""})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	s.Control(0, "cover.entry", "open", now)
	if !OpenPanel(0, "cover.entry", rev1) {
		t.Fatal("no gate panel")
	}
	s.Control(0, "cover.entry", "open", now.Add(time.Second))
	PanelNav(0, "cover.entry", rev1, "panel-close")
	s.Control(0, "cover.entry", "open", now.Add(2*time.Second))
	if len(got()) != 0 {
		t.Fatal("gate inherited its confirmation across panel navigation")
	}
	a := attrs(json.RawMessage("null"))
	if a == nil {
		t.Fatal("null attributes must still allow native sheet metadata")
	}
}
