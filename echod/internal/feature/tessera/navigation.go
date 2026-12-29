//go:build !dot && !spot

package tessera

import (
	"log/slog"
	"sync"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// The manager recognizes the original English names on the screen
// sub-device. Only offer settings this screen actually implements.
// The configured Home can be any page, even for controls named "page 1".
type navigationControls struct {
	mu       sync.Mutex
	entities []esphome.Entity
	set      []func(config.TesseraNavigation)
}

func (t *Tessera) buildNavigation() {
	c := &t.navigation
	base := func(id, name, icon string) esphome.Base {
		return esphome.Base{ObjectID: "tessera_" + id, Name: name, Icon: "mdi:" + icon, DeviceID: component.DeviceTessera, Category: esphome.CategoryConfig}
	}
	toggle := func(id, name, icon string, invert bool, field func(*config.TesseraNavigation) *bool) {
		sw := &esphome.Switch{Base: base(id, name, icon)}
		sw.OnCommand = func(on bool) {
			t.changeNavigation(func(p *config.TesseraNavigation) { *field(p) = on != invert })
		}
		c.entities = append(c.entities, sw)
		c.set = append(c.set, func(p config.TesseraNavigation) { sw.Set(*field(&p) != invert) })
	}
	toggle("page_buttons", "Page buttons", "page-layout-footer", true, func(p *config.TesseraNavigation) *bool { return &p.HideButtons })
	toggle("show_home_button", "Show home button", "home", true, func(p *config.TesseraNavigation) *bool { return &p.HideHome })
	toggle("swipe_between_pages", "Swipe between pages", "gesture-swipe-horizontal", true, func(p *config.TesseraNavigation) *bool { return &p.NoSwipes })
	toggle("loop_pages", "Loop pages", "repeat", false, func(p *config.TesseraNavigation) *bool { return &p.Loop })
	toggle("back_to_page_1", "Back to page 1", "home-clock", false, func(p *config.TesseraNavigation) *bool { return &p.AutoHome })
	toggle("back_to_page_1_on_standby", "Back to page 1 on standby", "sleep", false, func(p *config.TesseraNavigation) *bool { return &p.HomeOnStandby })
	after := &esphome.Number{Base: base("back_to_page_1_after", "Back to page 1 after", "timer-outline"), Min: 30, Max: 3600, Step: 1, Unit: "s", Mode: esphome.NumberBox}
	after.OnCommand = func(v float32) {
		if float64(v) >= after.Min && float64(v) <= after.Max && float32(int(v)) == v {
			t.changeNavigation(func(p *config.TesseraNavigation) { p.After = int(v) })
			return
		}
		t.changeNavigation(nil)
	}
	c.entities = append(c.entities, after)
	c.set = append(c.set, func(p config.TesseraNavigation) { after.Set(float32(p.HomeDelay())) })
}

func (c *navigationControls) restore(p config.TesseraNavigation) {
	for _, set := range c.set {
		set(p)
	}
}

func (t *Tessera) changeNavigation(change func(*config.TesseraNavigation)) {
	c := &t.navigation
	c.mu.Lock()
	before := config.Get().Tessera.Navigation
	if t.enabled.Load() && change != nil {
		next := before
		change(&next)
		if next != before {
			if err := config.Set().Tessera().Navigation(change); err != nil {
				slog.Warn("tessera: could not save page settings")
			}
		}
	}
	now := config.Get().Tessera.Navigation
	c.restore(now)
	c.mu.Unlock()
	if now != before {
		Changed.Emit(struct{}{})
	}
}
