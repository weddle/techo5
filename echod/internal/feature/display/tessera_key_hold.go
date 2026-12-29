//go:build !dot && !spot

package display

import (
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

type repeatAfter func(func()) func()

func repeatEvery(interval time.Duration) repeatAfter {
	return func(tick func()) func() {
		timer := time.AfterFunc(interval, tick)
		return func() { timer.Stop() }
	}
}

var remoteAfter = repeatEvery(240 * time.Millisecond)
var eraseAfter = repeatEvery(120 * time.Millisecond)

func (d *Display) tessRepeatHold(t *dashTile) bool {
	if !t.tessPanel {
		return false
	}
	switch {
	case t.ctl == "edit:del":
		// A hold on Save, Add or any other editor target never repeats.
		return d.repeatTessKey(t, tessera.HoldBackspace(t.tess-1, t.entity, t.tessRev), 24, eraseAfter)
	case tesseraDomain(t.entity) == "remote":
		return d.repeatTessKey(t, tessera.HoldRemote(t.tess-1, t.entity, t.tessRev, t.ctl), 5, remoteAfter)
	}
	return false
}

// The touch service has already waited out its normal long-press delay.
// Repeat a few single steps, bounded even if a lift is lost. Always check
// the current screen and key before a step. No repeat is queued with HA.
func (d *Display) repeatTessKey(t *dashTile, step func() bool, remaining int, after repeatAfter) bool {
	if step == nil {
		return false
	}
	var lock sync.Mutex
	var stop func()
	d.mu.Lock()
	if d.dashDrag.tile != t || d.dashDrag.releaseKey != nil {
		d.mu.Unlock()
		return true
	}
	press := d.press
	d.dashDrag.releaseKey = func() {
		lock.Lock()
		defer lock.Unlock()
		remaining = 0
		if stop != nil {
			stop()
		}
	}
	d.mu.Unlock()
	var tick func()
	tick = func() {
		lock.Lock()
		defer lock.Unlock()
		if remaining == 0 || d.colorOpen() || d.panelActive() || d.pressRefused(press.at, press.page) {
			return
		}
		d.mu.Lock()
		dr := d.dashDrag
		p := d.pageShown
		same := d.tessContactOKLocked() && d.press.set && d.press.down && d.press.seq == press.seq && p == press.page && p.dash && p.dashSheet && p.phase == "idle" &&
			d.on && d.dashShowing && d.dashHolds && !d.sheet && !d.drawer && !p.ring && !p.call && !p.pin && !p.alert &&
			!p.pairing && !p.ask && !p.videoAsk && !p.camera && !p.saver && !d.appsPop &&
			dr.down && dr.held && !dr.moved && !dr.scrolling && dr.tile == t
		d.mu.Unlock()
		if !same || time.Since(press.since) >= pressMax || !t.sameTessZone(d.tileAt(press.at.X, press.at.Y)) || !t.tessCurrent() || !step() {
			return
		}
		remaining--
		if remaining > 0 {
			stop = after(tick)
		}
	}
	tick()
	return true
}
