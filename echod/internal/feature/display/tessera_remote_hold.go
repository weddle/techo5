//go:build !dot && !spot

package display

import (
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The touch service has already waited out its normal long-press delay.
// Repeat a few single steps, bounded even if a lift is lost. Always check
// the current screen and key before a step. No repeat is queued with HA.
var remoteAfter = func(tick func()) func() {
	timer := time.AfterFunc(240*time.Millisecond, tick)
	return func() { timer.Stop() }
}

func (d *Display) tessRemoteHold(t *dashTile) bool {
	if !t.tessPanel || tesseraDomain(t.entity) != "remote" {
		return false
	}
	send := tessera.HoldRemote(t.tess-1, t.entity, t.tessRev, t.ctl)
	if send == nil {
		return false
	}
	var lock sync.Mutex
	var stop func()
	remaining := 5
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
		same := d.press.set && d.press.down && d.press.seq == press.seq && p == press.page && p.dash && p.dashSheet && p.phase == "idle" &&
			d.on && d.dashShowing && d.dashHolds && !d.sheet && !d.drawer && !p.ring && !p.call && !p.pin && !p.alert &&
			dr.down && dr.held && !dr.moved && !dr.scrolling && dr.tile == t
		d.mu.Unlock()
		if !same || time.Since(press.since) >= pressMax || !t.sameTessZone(d.tileAt(press.at.X, press.at.Y)) || !t.tessCurrent() || !send() {
			return
		}
		remaining--
		if remaining > 0 {
			stop = remoteAfter(tick)
		}
	}
	tick()
	return true
}
