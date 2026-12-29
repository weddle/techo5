//go:build !dot && !spot

package display

import (
	"image"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

var dialogSizes = []image.Point{
	{240, 240}, {1920, 240}, {240, 1920}, {600, 600}, {480, 800},
	{800, 480}, {960, 480}, {1280, 480}, {1280, 800}, {800, 1280}, {1920, 1080},
}

func checkDialog(t *testing.T, screen, card image.Rectangle, zones []mediaZone) map[int]int {
	t.Helper()
	if card.Empty() || !card.In(screen) {
		t.Fatalf("%v outside %v", card, screen)
	}
	counts := make(map[int]int)
	for i, z := range zones {
		counts[z.kind]++
		if !z.r.In(card) || min(z.r.Dx(), z.r.Dy()) < tessMinKey {
			t.Fatalf("control %d at %v too small or outside %v on %v", z.kind, z.r, card, screen)
		}
		for _, other := range zones[:i] {
			if z.r.Overlaps(other.r) {
				t.Fatalf("controls %d at %v and %d at %v overlap on %v", z.kind, z.r, other.kind, other.r, screen)
			}
		}
	}
	return counts
}

func TestTesseraAlarmDialog(t *testing.T) {
	for _, size := range dialogSizes {
		t.Run(size.String(), func(t *testing.T) {
			r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
			for _, v := range []alarmView{
				{now: house("disarmed", "number", true), keypad: true, digits: alarmMaxCode},
				{now: house("disarmed", "number", true), keypad: true, locked: time.Minute},
				{now: house("disarmed", "", false), msg: "open", names: "Dining room window and entrance"},
				{now: house("armed_away", "number", true), keypad: true, slots: 8, sends: true},
				{now: house("triggered", "number", true), keypad: true, msg: "wrong_code"},
				{now: house("pending", "number", true), alert: true, keypad: true, left: time.Minute},
				{now: house("triggered", "", false), alert: true},
			} {
				v.buttons = alarmButtonsOf(v.now)
				r.draw(scene{phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessOn: true, dashAlarm: &v})
				counts := checkDialog(t, r.dst.Rect, r.alarmCard, r.alarmZones)
				wantKeys := 0
				if v.keypad {
					wantKeys = len(alarmKeys)
					if v.sends {
						wantKeys--
					}
					if len(r.secrets) == 0 || !r.alarmCard.In(r.secrets[len(r.secrets)-1]) {
						t.Fatal("alarm keypad outside screenshot mask")
					}
				}
				if counts[alarmPartAction] != len(v.buttons) || counts[alarmPartKey] != wantKeys || counts[alarmPartDone] != 1 {
					t.Fatalf("%s: controls %v", v.now.State, counts)
				}
				if v.alert && r.alarmCard != r.dst.Rect {
					t.Fatal("automatic alarm lost full screen")
				}
			}
		})
	}
}

func TestDrawnAlarmUsesMeasuredLayoutWhenNeeded(t *testing.T) {
	for _, size := range []image.Point{{1920, 240}, {1280, 480}, {240, 1920}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		v := &alarmView{now: house("disarmed", "number", true), keypad: true}
		v.buttons = alarmButtonsOf(v.now)
		r.draw(scene{phase: "idle", showDash: true, dashMode: config.DashboardDrawn, drawn: alarmPanels(), dashAlarm: v})
		checkDialog(t, r.dst.Rect, r.alarmCard, r.alarmZones)
	}
}
