//go:build !dot && !spot

package tessera

import (
	"log/slog"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// Manager events can run server-defined services independently of the device's
// HA action permission. They require a separate, local opt-in. Every change
// renegotiates the wire format, including on a layout with the same revision.
func (t *Tessera) setManagerActions(on bool) {
	t.managerMu.Lock()
	defer t.managerMu.Unlock()
	was := config.Get().Tessera.ManagerActions
	if !t.enabled.Load() || on == was {
		t.managerActions.Set(was)
		return
	}
	if err := config.Set().Tessera().ManagerActions(on); err != nil {
		slog.Warn("tessera: could not save manager permission")
		t.managerActions.Set(was)
		return
	}
	t.recv.managerEnabled(on)
	t.managerActions.Set(on)
	CancelPending()
	Changed.Emit(struct{}{})
}
