//go:build !dot && !spot

package display

import (
	"image"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraAlarmRejectsMalformedFeatures(t *testing.T) {
	d, _ := wakeRig(t, true)
	d.on = true
	defer d.alarmDrop()
	l := alarmLayout(map[string]string{house1: "disarmed"}, nil)
	l.Tiles[0].O = []byte(`{"send_after":4.5}`)
	for _, mask := range []string{`null`, `-1`, `1.5`, `"1"`, `true`, `65`, `4294967297`} {
		l.Tiles[0].A = []byte(`{"supported_features":` + mask + `,"code_format":"number","techo5_code_saved":true,"techo5_send_after":8}`)
		tessera.Preview(l, 4, 2)
		if !d.tessSheet(&dashTile{entity: house1, tess: 1, tessRev: l.Rev}) {
			t.Fatal("missing panel")
		}
		v := d.alarmViewNow()
		if v == nil || len(v.buttons) != 0 || v.slots != 0 || v.now.CodeFormat != "number" {
			t.Fatal("invalid mode mask or untrusted keypad metadata accepted")
		}
	}
}

func TestTesseraAlarmInputBelongsToOperation(t *testing.T) {
	d, _ := wakeRig(t, true)
	d.on = true
	defer d.alarmDrop()
	l := alarmLayout(map[string]string{house1: "disarmed"}, nil)
	show := func() { tessera.Preview(l, 4, 2) }
	show()
	if !d.tessSheet(&dashTile{entity: house1, tess: 1, tessRev: l.Rev}) {
		t.Fatal("missing panel")
	}
	s := up(d)
	choose := func(i int) {
		t.Helper()
		v := d.alarmViewNow()
		if v == nil || len(v.buttons) <= i || !v.buttons[i].coded {
			t.Fatal("missing choice")
		}
		d.alarmButton(s, v, v.buttons[i], alarmClock())
	}
	key := func() {
		t.Helper()
		v := d.alarmViewNow()
		if v == nil || !v.keypad {
			t.Fatal("missing keypad")
		}
		d.alarmKey(s, v, alarmKeys[0], alarmClock())
	}
	check := func(n int) {
		t.Helper()
		v := d.alarmViewNow()
		if v == nil || v.digits != n || len(codeOf(s)) != n {
			t.Fatal("wrong draft lifetime")
		}
	}
	key() // typing before choosing a mode still works
	choose(0)
	check(1)
	choose(0)
	check(1)
	choose(1)
	check(0)
	key()
	l.Tiles[0].State = "armed_home"
	show()
	check(0) // former Arm away must not carry to automatic Disarm
	key()
	l.Tiles[0].O = []byte(`{"send_after":"6"}`)
	show()
	check(0)
	key()
	l.Tiles[0].X = []byte(`{"dc":1}`)
	show()
	check(0)
	l.Tiles[0].X = nil
	l.Tiles[0].State = "disarmed"
	l.Tiles[0].A = []byte(`{"supported_features":1,"code_format":"number"}`)
	show()
	key() // sole coded mode chosen automatically
	check(1)
	l.Tiles[0].A = []byte(`{"supported_features":2,"code_format":"number"}`)
	show()
	check(0)
}

func TestTesseraAlarmDiscardPreviousFrameKey(t *testing.T) {
	d, _ := wakeRig(t, true)
	l := alarmLayout(map[string]string{house1: "pending"}, nil)
	tessera.Preview(l, 4, 2)
	d.alarmWakeCheck()
	s := up(d)
	if s == nil || !s.auto {
		t.Fatal("no automatic keypad")
	}
	defer d.alarmDrop()
	tapAlarm(t, d, d.r, alarmPartKey, 0)
	v := d.alarmViewNow()
	if v == nil || v.digits != 1 {
		t.Fatal("missing draft")
	}
	var pt image.Point
	d.r.zmu.Lock()
	for _, z := range d.r.alarmZones {
		if z.kind == alarmPartKey && z.index == 0 {
			pt = z.r.Min.Add(z.r.Max).Div(2)
		}
	}
	d.r.zmu.Unlock()
	if pt == (image.Point{}) {
		t.Fatal("no rendered key")
	}
	l.Tiles[0].State = "triggered"
	tessera.Preview(l, 4, 2)
	if v := d.alarmViewNow(); v == nil || v.digits != 1 {
		t.Fatal("same Disarm operation lost input")
	}
	l.Tiles[0].O = []byte(`{"send_after":6}`)
	tessera.Preview(l, 4, 2)
	d.alarmTap(pt.X, pt.Y)
	if v := d.alarmViewNow(); v == nil || v.digits != 0 || v.slots != 6 {
		t.Fatal("old frame key reached changed keypad")
	}
}
