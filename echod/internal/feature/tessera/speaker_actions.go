package tessera

import (
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

// SpeakerControl accepts a row number and an operation, never an entity or
// label from a secondary player. Resolve the row under the receiver lock
// and emit only through the original layout's live manager grant.
func SpeakerControl(i int, entity, rev string, scope uint64, index int, action SpeakerAction, level int) bool {
	s := current.Load()
	if s == nil || scope == 0 || index < 0 || PanelOpen() {
		return false
	}
	var grant uint64
	var event component.Event
	s.recv.with(func(l *Layout) {
		if l == nil || l.Rev != rev || i < 0 || i >= len(l.Tiles) {
			return
		}
		t := l.Tiles[i]
		if t.I != i || t.Entity != entity || t.playerFrame != scope {
			return
		}
		t.grant = s.recv.managerGrant(time.Now())
		menu := t.speakerMenu(tileOptions(t))
		if menu == nil || index >= len(menu.Rows) {
			return
		}
		row := menu.Rows[index]
		data := map[string]string{"entity": entity, "speaker": row.Name, "inbox": l.Begin.Inbox, "session": s.recv.session, "rev": rev}
		switch action {
		case SpeakerVolume:
			if !row.Active || row.Level < 0 || level < 0 || level > 100 || level == row.Level {
				return
			}
			data["op"], data["volume"] = "volume", strconv.Itoa(level)
		case SpeakerPick, SpeakerJoin, SpeakerLeave:
			if action != row.Change || level != 0 {
				return
			}
			data["op"] = [...]string{SpeakerPick: "pick", SpeakerJoin: "join", SpeakerLeave: "leave"}[action]
		default:
			return
		}
		grant = t.grant
		event = component.Event{Name: "esphome.screen_speaker", Data: data}
	})
	return grant != 0 && !PanelOpen() && s.emitManager(grant, event)
}
