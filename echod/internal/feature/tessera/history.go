package tessera

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const historyTimeout = 8 * time.Second

// History is one detail panel's transient recorder reply. Nothing goes
// into the layout, its saved copy, or the sensor's independent tile graph.
type History struct {
	Hours             int
	Loading, TimedOut bool `json:"-"`
	Start, End, Off   int64
	XT                []int64
	Kind, Unit        string
	Values            []*float64 // exactly 24 bucket means, nil where the recorder has no data
	Dom, Hi, Lo       []float64
	Dec               int
	Ticks             []HistoryTick  `json:"-"`
	States            []HistoryState `json:"-"`
	Seg               [][]int        // slot, state (-1 for a gap), start, end, seconds
	Words             [][]string
	Began, Active     int
}

type HistoryTick struct {
	Value float64
	Label string
}

type HistoryState struct {
	Name    string
	RGB     uint32
	Seconds int
}

func historyDomain(d string) bool {
	switch d {
	case "sensor", "binary_sensor", "number", "input_number", "switch", "input_boolean", "person":
		return true
	}
	return false
}

func historyAllowed(t Tile, o options) bool {
	if t.grant == 0 || !historyDomain(domain(t.Entity)) || t.energyRoot() == "device" || t.State == "unavailable" || o.isPress(t) || !validTileEntity(t.Entity) {
		return false
	}
	switch o.Tap {
	case "", "auto", "detail":
		return true
	case "toggle":
		return canToggle(domain(t.Entity))
	}
	return false
}

// History carries readings only. Reuse the exact direct power operation
// already offered on the tile. A compact tile or Watch can have a body
// toggle without any inline key. Bind the displayed direction to its ID.
func (p Placed) historyPower(t Tile, o options) *ControlKey {
	if !t.linked || t.Slot == nil || *t.Slot < 0 || t.In != nil || t.Bar != 0 || strings.HasSuffix(t.Entity, ".all") ||
		(t.State != "on" && t.State != "off") || o.Ask || o.Guard != "" || len(o.Act) != 0 || !historyAllowed(t, o) {
		return nil
	}
	if keys := p.Keys["toggle"]; !p.NoInline && len(keys) > 0 {
		if len(keys) != 1 || keys[0].Disabled || keys[0].service == "" || keys[0].next == "" {
			return nil
		}
		key := keys[0]
		key.ID = "history-power-" + key.next
		return &key
	}
	if p.TapService != domain(t.Entity)+".toggle" {
		return nil
	}
	next, _ := tapOutcome(t.Entity, t.State)
	return &ControlKey{ID: "history-toggle-" + next, service: p.TapService, next: next}
}

// Called under the receiver lock just before reserving the direct request.
// An older panel, cached state or a history response cannot supply a grant.
func (s *Screen) historyPowerLive(i int, t *Tile, rev string, grant uint64) bool {
	now := time.Now()
	if !t.linked || grant != s.recv.managerGrant(now) || s.recv.feedStale(now) || current.Load() != s {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.panel
	return p != nil && p.history != nil && p.index == i && p.entity == t.Entity && p.rev == rev && p.grant == grant
}

// History requests use the same opt-in manager connection as screen
// buttons. The screen's view number belongs to a single open panel and
// range. Even an answer for the same entity can be for an earlier view.
func (s *Screen) requestHistory(i int, entity, rev string, hours int) {
	if hours != 1 && hours != 24 && hours != 168 {
		return
	}
	var event component.Event
	var grant uint64
	var view uint32
	s.recv.with(func(l *Layout) {
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.panel
		r := s.recv
		now := time.Now()
		if p == nil || p.energy != nil || p.grant == 0 || p.index != i || p.entity != entity || p.rev != rev || r.managerGrant(now) != p.grant ||
			l == nil || l.Rev != rev || i < 0 || i >= len(l.Tiles) {
			return
		}
		t := l.Tiles[i]
		t.grant = p.grant
		if t.I != i || t.Entity != entity || t.Slot == nil || *t.Slot < 0 || t.In != nil || t.Bar != 0 || !historyAllowed(t, tileOptions(t)) {
			return
		}
		if p.history != nil && p.history.Hours == hours && !p.history.TimedOut {
			return
		}
		r.historyView++
		if r.historyView == 0 {
			r.historyView++
		}
		view, grant = r.historyView, p.grant
		p.view, p.asked = view, now
		p.history = &History{Hours: hours, Loading: true}
		event = component.Event{Name: "esphome.screen_history", Data: map[string]string{
			"inbox": l.Begin.Inbox, "entity": entity, "hours": strconv.Itoa(hours), "session": r.session, "rev": rev,
			"view": strconv.FormatUint(uint64(view), 10),
		}}
	})
	if event.Name == "" || !s.emitManager(grant, event) {
		return
	}
	time.AfterFunc(historyTimeout, func() {
		s.mu.Lock()
		stale := s.panel != nil && s.panel.view == view && s.panel.history.Loading
		s.mu.Unlock()
		if stale {
			Changed.Emit(struct{}{})
		}
	})
	Changed.Emit(struct{}{})
}

// The receiver already checked the packet size, version, lease, sequence
// and active revision. A mismatched auxiliary answer is acknowledged and
// ignored: it must not restart the manager's layout transaction.
func (s *Screen) receiveHistory(raw []byte, grant uint64) bool {
	if grant == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.panel
	if p == nil || p.history == nil || !p.history.Loading || p.grant != grant || time.Since(p.asked) >= historyTimeout {
		return false
	}
	var id struct {
		Entity, Rev string
		Hours       int
		View        uint32
	}
	if json.Unmarshal(raw, &id) != nil || id.Entity != p.entity || id.Rev != p.rev || id.Hours != p.history.Hours || id.View != p.view {
		return false
	}
	h := decodeHistory(raw)
	if h == nil {
		return false
	}
	p.history = h
	return true
}

// Tessera 0.4.x history_card.py sends at most 24 numeric buckets or
// 96 timeline runs and six legend entries. Validate indexes and numeric
// ranges before the renderer handles either kind.
func decodeHistory(raw []byte) *History {
	var msg struct {
		History
		Slots      int
		States, YT [][]json.RawMessage
	}
	if len(raw) > MaxMessage || json.Unmarshal(raw, &msg) != nil {
		return nil
	}
	h := &msg.History
	if h.Hours != 1 && h.Hours != 24 && h.Hours != 168 || h.Start <= 0 || h.End-h.Start != int64(h.Hours)*3600 || h.Off < -86400 || h.Off > 86400 || len(h.XT) > 8 {
		return nil
	}
	last := h.Start
	for _, at := range h.XT {
		if at <= last || at >= h.End {
			return nil
		}
		last = at
	}
	switch h.Kind {
	case "line":
		if len(h.Values) != 24 || len(msg.YT) > 10 || h.Dec < 0 || h.Dec > 12 || len(h.Unit) > 48 || len(h.Seg) > 0 {
			return nil
		}
		for _, v := range h.Values {
			if v != nil && (math.Abs(*v) > 1e30 || len(h.Dom) != 2) {
				return nil
			}
		}
		for _, point := range [][]float64{h.Hi, h.Lo} {
			if len(point) != 0 && (len(point) != 2 || math.Abs(point[0]) > 1e30 || point[1] < float64(h.Start) || point[1] > float64(h.End)) {
				return nil
			}
		}
		if len(h.Dom) > 0 && (len(h.Dom) != 2 || h.Dom[0] > h.Dom[1] || math.Abs(h.Dom[0]) > 1e30 || math.Abs(h.Dom[1]) > 1e30) {
			return nil
		}
		if len(h.Dom) == 2 && h.Dom[0] == h.Dom[1] {
			// Stock rounds axis limits to six decimals. A tiny range can
			// collapse to one point; only accept a matching flat series.
			center := h.Dom[0]
			for _, v := range h.Values {
				if v != nil && *v != center {
					return nil
				}
			}
			span := max(1, math.Abs(center)*.01)
			h.Dom = []float64{center - span, center + span}
			msg.YT = nil
		}
		for _, row := range msg.YT {
			var tick HistoryTick
			if len(row) != 2 || json.Unmarshal(row[0], &tick.Value) != nil || json.Unmarshal(row[1], &tick.Label) != nil || len(tick.Label) > 64 || math.Abs(tick.Value) > 1e30 {
				return nil
			}
			h.Ticks = append(h.Ticks, tick)
		}
	case "timeline":
		if msg.Slots != 96 || len(h.Seg) == 0 || len(h.Seg) > 96 || len(msg.States) > 6 || len(h.Words) > 10 || len(h.Values) > 0 || h.Began < 0 || h.Active < -1 || h.Active >= len(msg.States) {
			return nil
		}
		for _, row := range msg.States {
			var st HistoryState
			var hex string
			if len(row) != 3 || json.Unmarshal(row[0], &st.Name) != nil || json.Unmarshal(row[1], &hex) != nil || json.Unmarshal(row[2], &st.Seconds) != nil || len(st.Name) > 96 || st.Seconds < 0 || st.Seconds > h.Hours*3600 {
				return nil
			}
			rgb, err := strconv.ParseUint(hex, 16, 24)
			if err != nil || len(hex) != 6 {
				return nil
			}
			st.RGB = uint32(rgb)
			h.States = append(h.States, st)
		}
		prev := -1
		for _, run := range h.Seg {
			if len(run) != 5 || run[0] <= prev || run[0] >= 96 || run[1] < -1 || run[1] >= len(h.States) || run[2] < 0 || run[2] > run[3] || run[3] > h.Hours*3600 || run[4] < 0 || run[4] > h.Hours*3600 {
				return nil
			}
			prev = run[0]
		}
		if h.Seg[0][0] != 0 {
			return nil
		}
		for _, word := range h.Words {
			if len(word) != 2 || len(word[1]) > 96 {
				return nil
			}
		}
	default:
		return nil
	}
	return h
}
