//go:build !dot && !spot

package display

import (
	"image"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Keep manager choices out of dashboard's Music Assistant and slider
// paths. A volume drag previews locally and sends one bounded release.
func (d *Display) playerOutput(m *mediaSheet, z mediaZone, at image.Point) {
	if z.scope == 0 || m.sourceScope != 0 || m.options {
		return
	}
	scope, page := uint64(0), 0
	if m.outputScope == 0 {
		if z.kind != mediaPartOutputs {
			return
		}
		scope = z.scope
	} else {
		if m.outputScope != z.scope || m.outputID() != z.id {
			return
		}
		var action tessera.SpeakerAction
		level := 0
		switch z.kind {
		case mediaPartDone:
		case mediaPartOutputPage:
			if z.index < 0 || z.index >= 16 || abs(z.index-m.outputPage) != 1 {
				return
			}
			scope, page = z.scope, z.index
		case mediaPartOutputJoin:
			action = tessera.SpeakerJoin
		case mediaPartOutputLeave:
			action = tessera.SpeakerLeave
		case mediaPartOutputPick:
			action = tessera.SpeakerPick
		case mediaPartOutputVolume:
			action, level = tessera.SpeakerVolume, z.position(at.X)
		default:
			return
		}
		if action != 0 && !tessera.SpeakerControl(z.player.tile-1, m.entity, z.player.rev, z.scope, z.index, action, level) {
			return
		}
	}
	d.editMedia(func(n *mediaSheet) {
		if n.opened == m.opened && n.sourceScope == 0 && !n.options && n.outputScope == m.outputScope && n.outputPage == m.outputPage {
			n.outputScope, n.outputPage = scope, page
		}
	})
	d.wake()
}
