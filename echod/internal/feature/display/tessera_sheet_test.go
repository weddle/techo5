//go:build !dot && !spot

package display

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraRetireManualSheets(t *testing.T) {
	for _, entity := range []string{house1, "vacuum.robot"} {
		for _, step := range []string{"frame", "tap", "disabled"} {
			t.Run(entity+"/"+step, func(t *testing.T) {
				d, _ := wakeRig(t, true)
				d.on = true
				calls := tessCalls(t)
				l := vacuumLayout()
				if entity == house1 {
					l = alarmLayout(map[string]string{house1: "disarmed", shed1: "disarmed", gate1: "disarmed"}, nil)
				}
				tessera.Preview(l, 4, 2)
				draw := func() {
					s := scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera}
					d.tessScene(&s)
					d.tessSheetViews(&s)
					d.r.draw(s)
				}
				draw()
				zones, _ := d.r.dash()
				for _, z := range zones {
					if z.entity == entity && z.ctl == "" {
						d.tessTap((z.r.Min.X+z.r.Max.X)/2, (z.r.Min.Y+z.r.Max.Y)/2)
						break
					}
				}
				draw()
				a := d.dashAlarm
				var x, y int
				if entity == house1 {
					if a == nil || a.opened == nil {
						t.Fatal("missing keypad")
					}
					defer d.alarmDrop()
					d.alarmKey(a, d.alarmViewNow(), "1", time.Now())
					if d.alarmViewNow().digits != 1 {
						t.Fatal("no input to clear")
					}
				} else {
					if d.dashVacuum == nil || d.dashVacuum.opened == nil {
						t.Fatal("missing robot controls")
					}
					for _, z := range d.r.vacuumZones {
						if z.kind == vacuumPartRun {
							x, y = (z.r.Min.X+z.r.Max.X)/2, (z.r.Min.Y+z.r.Max.Y)/2
							break
						}
					}
					if x == 0 || y == 0 {
						t.Fatal("missing run key")
					}
				}
				// Keep the entity but replace its tile. Also cover a change
				// before the next frame, with a finger already down.
				if step == "disabled" {
					l.Tiles[0].O = []byte(`{"tap":"none"}`)
				} else {
					l.Rev = "1123456789abcdef"
				}
				tessera.Preview(l, 4, 2)
				if step == "frame" {
					draw()
				} else {
					d.tessTap(x, y)
				}
				if d.dashAlarm != nil || d.dashVacuum != nil || len(calls()) != 0 {
					t.Fatal("a previous tile's controls survived")
				}
				if a != nil {
					a.mu.Lock()
					defer a.mu.Unlock()
					if a.code != "" || a.action != "" || a.idle != nil {
						t.Fatal("retired keypad retained input or timer")
					}
				}
			})
		}
	}
}

func TestTesseraKeypadUsesSelectedTile(t *testing.T) {
	d, _ := wakeRig(t, true)
	d.on = true
	l := alarmLayout(map[string]string{house1: "disarmed", shed1: "disarmed", gate1: "disarmed"}, nil)
	l.Tiles[0].O = []byte(`{"send_after":"4"}`)
	l.Tiles[1].Entity = house1
	l.Tiles[1].Slot = new(int)
	*l.Tiles[1].Slot = 1
	l.Tiles[1].O = []byte(`{"send_after":"off"}`)
	tessera.Preview(l, 4, 2)
	if !d.tessSheet(&dashTile{entity: house1, tess: 2, tessRev: l.Rev}) {
		t.Fatal("missing duplicate keypad")
	}
	defer d.alarmDrop()
	if v := d.alarmViewNow(); v == nil || v.now.SendAfter != 0 {
		t.Fatal("borrowed automatic submission from the wrong keypad")
	}
}
