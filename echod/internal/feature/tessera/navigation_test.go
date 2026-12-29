//go:build !dot && !spot

package tessera

import (
	"math"
	"testing"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// build registers a sub-device predicate. Keep test receivers from
// advertising a device after the test (including shuffled reruns).
func buildForTest(t *testing.T) *Tessera {
	t.Helper()
	old := current.Load()
	tt := build()
	t.Cleanup(func() {
		tt.enabled.Store(false)
		current.Store(old)
	})
	return tt
}

func TestTesseraFeedConnectionProbe(t *testing.T) {
	tt := buildForTest(t)
	if tt.recv.connected() {
		t.Fatal("a receiver without a display assumed a connection")
	}
	up := true
	tt.HomeConnected = func() bool { return up }
	if !tt.recv.connected() {
		t.Fatal("the receiver missed the display connection")
	}
	up = false
	if tt.recv.connected() {
		t.Fatal("the receiver kept an old connection")
	}
}

func TestTesseraPageSettings(t *testing.T) {
	useTemp(t)
	if err := config.Set().Tessera().On(true); err != nil {
		t.Fatal(err)
	}
	device := buildForTest(t)
	device.Restore(config.Get())
	defaults := map[string]bool{"Show home button": true, "Loop pages": false, "Swipe between pages": true, "Page buttons": true, "Back to page 1": false, "Back to page 1 on standby": false}
	inspect := func(changed bool) {
		t.Helper()
		count := 0
		for _, e := range device.Entities() {
			switch n := e.(type) {
			case *esphome.Switch:
				if v, ok := defaults[n.Name]; ok {
					count++
					if n.Get() != (v != changed) || n.DeviceID != component.DeviceTessera || n.Category != esphome.CategoryConfig {
						t.Errorf("unexpected navigation switch %s, value %t", n.Name, n.Get())
					}
					if !changed {
						n.OnCommand(!v)
					}
				}
			case *esphome.Number:
				count++
				if n.Name != "Back to page 1 after" || n.DeviceID != component.DeviceTessera || n.Unit != "s" || n.Min != 30 || n.Max != 3600 || n.Step != 1 {
					t.Fatal("unexpected return delay")
				}
				if !changed {
					if n.Get() != 120 {
						t.Fatal("unexpected initial delay")
					}
					n.OnCommand(45)
					for _, bad := range []float32{0, 29, 3601, 30.5, float32(math.NaN()), float32(math.Inf(1))} {
						n.OnCommand(bad)
					}
				}
				if n.Get() != 45 {
					t.Errorf("delay %v", n.Get())
				}
			}
		}
		if count != 7 {
			t.Fatalf("found %d page controls", count)
		}
	}
	inspect(false)
	want := config.TesseraNavigation{HideButtons: true, HideHome: true, NoSwipes: true, Loop: true, AutoHome: true, After: 45, HomeOnStandby: true}
	if got := config.Get().Tessera; got.Navigation != want || got.ManagerActions || !got.On || got.Grid != "" {
		t.Fatal("unexpected neighboring setting or missing navigation settings")
	}
	device = buildForTest(t)
	device.Restore(config.Get())
	inspect(true)
	if err := config.Set().Tessera().On(false); err != nil {
		t.Fatal(err)
	}
	device.Restore(config.Get())
	device.navigation.entities[0].(*esphome.Switch).OnCommand(true)
	if len(device.Entities()) != 1 || config.Get().Tessera.Navigation != want {
		t.Fatal("an inactive screen accepted a page command")
	}
}

func TestTesseraPageDelayBounds(t *testing.T) {
	for n, want := range map[int]int{-1: 120, 0: 120, 29: 120, 30: 30, 600: 600, 3600: 3600, 3601: 120} {
		if got := (config.TesseraNavigation{After: n}).HomeDelay(); got != want {
			t.Errorf("delay %d became %d, want %d", n, got, want)
		}
	}
}
