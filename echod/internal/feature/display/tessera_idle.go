//go:build !dot && !spot

package display

import (
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Auto-home only changes the Tessera page. The native dashboard's own
// Return after setting still decides when to leave the dashboard entirely.
func (d *Display) tessIdleHomeLocked(v tessera.View, s *scene) bool {
	if !v.Navigation.AutoHome || s.contextSeq != 0 || d.dashTouched.IsZero() || d.dashDrag.down || d.dashEdge != edgeNone ||
		s.now.Sub(d.dashTouched) < time.Duration(v.Navigation.HomeDelay())*time.Second {
		return false
	}
	return d.tessReturnHomeLocked(v)
}

// Only the Tessera page owns these sheets here. A triggered alarm keeps
// priority and is not dismissed as an ordinary card.
func (d *Display) tessReturnHomeLocked(v tessera.View) bool {
	if d.dashAlarm != nil || len(v.Pages) == 0 {
		return false
	}
	if d.tessPage == v.Home && d.tessDock.group == 0 && v.Panel == nil &&
		d.dashColor == nil && d.dashMedia == nil && d.dashClimate == nil && d.dashFan == nil &&
		d.dashLibrary == nil && d.dashVacuum == nil {
		return false
	}
	if !d.tessOpenLocked(v, v.Home, false) {
		return false
	}
	d.dashColor, d.dashMedia, d.dashClimate, d.dashFan, d.dashLibrary, d.dashVacuum = nil, nil, nil, nil, nil, nil
	return true
}

func (d *Display) tessStandbyHome() {
	if !config.Get().Tessera.Navigation.HomeOnStandby || dashboard.Get().ActiveMode() != config.DashboardTessera {
		return
	}
	v, on := tessera.Pages()
	if !on {
		return
	}
	d.mu.Lock()
	d.tessSyncLocked(v)
	d.tessReturnHomeLocked(v)
	d.mu.Unlock()
}
