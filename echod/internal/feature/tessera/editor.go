package tessera

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

// Editor is the screen's private working copy. Typing never updates an
// entity or enters the saved layout. Only an explicit, valid save sends.
type Editor struct {
	Value          string `json:"-"`
	Cursor         int    // UTF-8 byte boundary
	Shifted, Valid bool
	Symbols, Signs bool // Signs is the second symbols page.
	Renaming       bool `json:"-"`
	Sent           bool `json:"-"` // a local submission, never a manager acknowledgement
	suggestions    []string
}

// EditorMarks is the non-ASCII row on the signs page. Only the displayed
// marks may be entered directly, without a letter's accent strip.
const EditorMarks = "€£¥°·…"

type editSource struct {
	inline uint64 // an in-tile shortcut
	grant  uint64 // grant on the focused task card
	menu   bool   // reveal local actions only
	hold   *byte
}

type textRules struct {
	min, max   int
	todo, tick bool
	source     *byte // plain helper only. Tasks already match a manager grant.
}

// A fresh transfer can replace a lost source between two frames without
// changing the entity, revision, session or original text. Include the
// uninterrupted source in the rules checked on both redraw and keypress.
func (q textRules) onFeed(f readingFeed) textRules {
	if f.lost {
		return textRules{}
	}
	if q.max > 0 {
		q.source = f.lifetime
	}
	return q
}

type draft struct {
	Editor
	hold              *byte // opaque stamp, valid only for this draft
	selected          bool  // title came from the current suggestion list
	original, session string
	rules             textRules
}

func canInput(t Tile, o options) bool {
	return t.linked && t.Slot != nil && *t.Slot >= 0 && t.In == nil && t.Bar == 0 && o.Display != "watch" && plan(t, o).detail && t.State != "unknown" && validTileEntity(t.Entity)
}

func editableText(t Tile, o options) textRules {
	if !canInput(t, o) {
		return textRules{}
	}
	var a struct {
		Mode     string
		Min, Max *int
	}
	d := domain(t.Entity)
	if (d != "text" && d != "input_text") || json.Unmarshal(t.A, &a) != nil || a.Mode != "text" || !literalText(t.State) {
		return textRules{}
	}
	rules := textRules{max: 255}
	if d == "input_text" {
		rules.max = 100
	}
	if a.Max != nil {
		rules.max = *a.Max
	}
	if a.Min != nil {
		rules.min = *a.Min
	}
	if rules.min < 0 || rules.max < rules.min || rules.max > 255 || utf8.RuneCountInString(t.State) > rules.max {
		return textRules{}
	}
	return rules
}

// The manager sets bit 1 for Add and bit 2 for Tick. Rename has its
// own entry point. Removal is confined to a separate confirmation.
func (doc *Document) todoInput() textRules {
	if doc == nil || doc.Waiting || doc.Failed {
		return textRules{}
	}
	rules := textRules{todo: true, tick: doc.todoFlags&2 != 0}
	if doc.todoFlags&1 != 0 {
		rules.min, rules.max = 1, taskTitleBytes
	}
	return rules
}

func (d *draft) fits(p Placed) bool {
	if d.rules != p.input {
		return false
	}
	// A task list's state is a count. Acknowledging the last entry
	// must not erase the next one.
	if d.Renaming {
		return d.rules == taskTitleRules() // panelRef.sameTask validated the original row
	}
	if d.rules.todo {
		return p.Face != nil && p.Face.Document != nil && d.acceptSuggestions(p.Face.Document.suggestions)
	}
	return d.original == p.State
}

func (d *draft) key(key string, accent bool) {
	switch key {
	case "edit:shift":
		if !d.Symbols {
			d.Shifted = !d.Shifted
		}
	case "edit:sym":
		d.Symbols, d.Signs = !d.Symbols, false
	case "edit:signs":
		if d.Symbols {
			d.Signs = !d.Signs
		}
	case "edit:left", "edit:del":
		_, size := utf8.DecodeLastRuneInString(d.Value[:d.Cursor])
		if key == "edit:del" {
			d.Value = d.Value[:d.Cursor-size] + d.Value[d.Cursor:]
			if d.Value == "" && !d.Symbols {
				d.Shifted = true
			}
		}
		d.Cursor -= size
	case "edit:right":
		_, size := utf8.DecodeRuneInString(d.Value[d.Cursor:])
		d.Cursor += size
	default:
		ch, ok := strings.CutPrefix(key, "edit:key:")
		if !ok || utf8.RuneCountInString(d.Value) >= d.rules.max {
			return
		}
		if !utf8.ValidString(ch) || utf8.RuneCountInString(ch) != 1 {
			return
		}
		ordinary := len(ch) == 1 && (ch[0] >= ' ' && ch[0] <= '~' || ch == "\n" && !d.rules.todo)
		localized := ch == "İ" && d.Shifted && !d.Symbols
		if !ordinary && !localized && !accent && !(d.Signs && strings.Contains(EditorMarks, ch)) {
			return
		}
		d.Value = d.Value[:d.Cursor] + ch + d.Value[d.Cursor:]
		d.Sent = false
		d.Cursor += len(ch)
		d.Shifted = false
	}
	d.Valid = d.Value != d.original && utf8.RuneCountInString(d.Value) >= d.rules.min && literalText(d.Value)
	if d.rules.todo {
		d.Valid = strings.TrimSpace(d.Value) != "" && len(d.Value) <= d.rules.max && literalText(d.Value)
		if d.Renaming {
			d.Valid = d.Valid && d.Value != d.original && strings.Join(strings.Fields(d.Value), " ") == d.Value && !strings.HasSuffix(d.Value, "…")
		}
	}
}

// Edit accepts only the current panel's controls. Recheck the committed
// target and the original value on every key including Save. A newer state,
// changed permissions or a new sender session invalidates the draft.
func Edit(i int, entity, rev, key string) { edit(i, entity, rev, key, editSource{}) }

// EditTask also matches the grant on the frame. A late tap from another
// manager must not hit a list reopened at the same tile and revision.
func EditTask(i int, entity, rev, key string, grant uint64) {
	if grant != 0 && domain(entity) == "todo" {
		edit(i, entity, rev, key, editSource{grant: grant})
	}
}

// TaskAccess returns only the capabilities of the committed to-do tile.
func (p Placed) TaskAccess() (grant uint64, add, tick bool) {
	if p.linkGrant != 0 && domain(p.Entity) == "todo" && p.Face != nil {
		rules := p.Face.Document.todoInput()
		return p.linkGrant, rules.max > 0, rules.tick
	}
	return 0, false, false
}

// Task is an explicit, in-tile check or Add shortcut. Never accept text or
// a save through this path; those require a focused panel.
func Task(i int, entity, rev, key string, grant uint64) {
	if grant != 0 && domain(entity) == "todo" && (key == "edit:start" || strings.HasPrefix(key, "edit:tick:") || strings.HasPrefix(key, "edit:untick:")) {
		edit(i, entity, rev, key, editSource{inline: grant})
	}
}

// HoldBackspace can erase only in the current working copy. The callback
// retains no text. Another key, a new draft or an ineligible field ends it.
func HoldBackspace(i int, entity, rev string) func() bool {
	s := current.Load()
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.panel
	if p == nil || p.index != i || p.entity != entity || p.rev != rev || p.draft == nil || p.draft.Cursor == 0 {
		return nil
	}
	stamp := new(byte)
	p.draft.hold = stamp
	return func() bool { return edit(i, entity, rev, "edit:del", editSource{hold: stamp}) }
}

// Only a held backspace may repeat. A true result requests one more tick.
func edit(i int, entity, rev, key string, via editSource) bool {
	inline, hold := via.inline, via.hold
	s := current.Load()
	if s == nil {
		return false
	}
	more := false
	var call component.Call
	var event component.Event
	var grant uint64
	var removal uint64
	var next *draft
	s.recv.with(func(l *Layout) {
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.panel
		if inline != 0 {
			if p != nil {
				return
			}
			p = &panelRef{index: i, entity: entity, rev: rev, grant: inline}
		}
		if p == nil || p.index != i || p.entity != entity || p.rev != rev {
			return
		}
		if via.grant != 0 && p.grant != via.grant || via.menu && (p.draft != nil || p.task != nil) {
			return
		}
		if hold != nil && (p.draft == nil || p.draft.hold != hold) {
			return
		}
		if p.draft != nil {
			p.draft.hold = nil
		}
		if key == "edit:cancel" && !via.menu {
			p.draft, p.task = nil, nil
			return
		}
		r := s.recv
		if l == nil || l.Rev != rev || i < 0 || i >= len(l.Tiles) || r.pending != nil || r.status != StatusSynced || r.session == "" || l.refresh ||
			!r.feed.until.IsZero() && !r.sourcePresent() {
			p.draft, p.task = nil, nil
			return
		}
		t := l.Tiles[i]
		t.grant = r.managerGrant(time.Now())
		o := tileOptions(t)
		if t.I != i || t.Entity != entity || !canInput(t, o) {
			p.draft, p.task = nil, nil
			return
		}
		rules := editableText(t, o).onFeed(r.feed)
		value := t.State
		var suggestions []string
		todo := func(action string) map[string]string {
			grant = t.grant
			event = component.Event{Name: "esphome.screen_todo", Data: map[string]string{
				"inbox": l.Begin.Inbox, "session": r.session, "rev": rev, "entity": entity, "i": strconv.Itoa(i), "a": action,
			}}
			return event.Data
		}
		if domain(entity) == "todo" {
			if t.grant == 0 || t.grant != p.grant || inline != 0 && o.Inline == "none" || r.feedStale(time.Now()) {
				p.draft, p.task = nil, nil
				return
			}
			doc := t.taskDocument()
			if via.menu {
				s.offerTask(p, doc, key)
				return
			}
			if !p.sameTask(doc) {
				return
			}
			if p.draft == nil && via.grant != 0 && key != "" {
				if approved, handled := s.taskRemoval(p, t, o, doc, key); handled {
					if approved != nil {
						removal = doc.taskFrame
						if approved.Completed > 0 {
							todo("clear")
						} else {
							todo("remove")["n"] = strconv.Itoa(approved.item)
						}
					}
					return
				}
			}
			if p.task != nil {
				if p.draft == nil {
					p.startRename(key, r.session)
					return
				}
				rules = taskTitleRules()
			} else {
				rules, value = doc.todoInput(), ""
				suggestions = doc.suggestions
			}
			if rules.tick && p.draft == nil && key != "" {
				for _, row := range doc.Rows {
					if key == row.TaskKey() {
						action := "tick"
						if row.Kind == "done" {
							action = "untick"
						}
						if s.startTask(t, rev, doc, row, time.Now()) {
							todo(action)["n"] = strconv.Itoa(row.item)
						}
						return
					}
				}
			}
		}
		if rules.max == 0 {
			p.draft = nil
			return
		}
		d := p.draft
		if d == nil {
			if key == "edit:start" {
				p.draft = &draft{Editor: Editor{Value: value, Cursor: len(value), Shifted: value == "", suggestions: suggestions}, original: t.State, session: r.session, rules: rules}
				s.clearConfirmationsLocked()
				s.panel = p
			}
			return
		}
		if d.session != r.session || !rules.todo && d.original != t.State || d.rules != rules || rules.todo && !d.acceptSuggestions(suggestions) {
			p.draft = nil
			return
		}
		if rules.todo && !d.Renaming && strings.HasPrefix(key, "edit:suggest:") {
			d.selectSuggestion(key)
			return
		}
		if key != "edit:save" {
			d.key(key, hold != nil)
			if key == "edit:del" && hold != nil && d.Cursor > 0 {
				d.hold, more = hold, true
			}
			return
		}
		if !d.Valid {
			return
		}
		if d.Renaming {
			if p.task != nil && p.task.Name == d.original && rules.todo {
				fields := todo("rename")
				fields["n"], fields["t"] = strconv.Itoa(p.task.item), d.Value
			}
			p.task, p.draft = nil, nil
			return
		}
		if rules.todo {
			todo("add")["t"] = strings.TrimSpace(d.Value)
			// The title has left the draft. A second tap on Add is now
			// inert, and a late key callback cannot edit the next item.
			next = &draft{Editor: Editor{Shifted: true, suggestions: suggestions}, rules: rules, session: r.session}
			p.draft = next
			return
		}
		call = component.Call{Service: domain(entity) + ".set_value", Secret: true, Data: map[string]string{"entity_id": entity, "value": d.Value}}
		p.draft = nil
	})
	if event.Name != "" {
		sent := s.emitManagerIf(grant, event, func(l *Layout) bool {
			return removal == 0 || i >= 0 && i < len(l.Tiles) && l.Tiles[i].taskFrame == removal && !s.recv.feedStale(time.Now())
		})
		if sent && next != nil {
			s.mu.Lock()
			if s.panel != nil && s.panel.draft == next && next.Value == "" {
				next.Sent = true
			}
			s.mu.Unlock()
		}
	}
	if call.Service != "" {
		component.CallService.Emit(call)
	}
	Changed.Emit(struct{}{})
	return more
}
