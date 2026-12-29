package tessera

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

// Editor is the screen's private working copy. Typing never updates an
// entity or enters the saved layout. Only an explicit, valid save sends.
type Editor struct {
	Value                   string `json:"-"`
	Cursor                  int    // UTF-8 byte boundary
	Shifted, Symbols, Valid bool
}

type textRules struct {
	min, max int
}

type draft struct {
	Editor
	original, session string
	rules             textRules
}

func editableText(t Tile, o options) textRules {
	if !t.linked || t.Slot == nil || *t.Slot < 0 || t.In != nil || t.Bar != 0 ||
		o.Display == "watch" || !plan(t, o).detail || t.State == "unknown" || !validTileEntity(t.Entity) {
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

func (d *draft) key(key string) {
	switch key {
	case "edit:shift":
		d.Shifted = !d.Shifted
	case "edit:sym":
		d.Symbols = !d.Symbols
		d.Shifted = false
	case "edit:left", "edit:del":
		_, size := utf8.DecodeLastRuneInString(d.Value[:d.Cursor])
		if key == "edit:del" {
			d.Value = d.Value[:d.Cursor-size] + d.Value[d.Cursor:]
		}
		d.Cursor -= size
	case "edit:right":
		_, size := utf8.DecodeRuneInString(d.Value[d.Cursor:])
		d.Cursor += size
	default:
		ch, ok := strings.CutPrefix(key, "edit:key:")
		if !ok || len(ch) != 1 || (ch[0] < ' ' || ch[0] > '~') && ch != "\n" || utf8.RuneCountInString(d.Value) >= d.rules.max {
			return
		}
		d.Value = d.Value[:d.Cursor] + ch + d.Value[d.Cursor:]
		d.Cursor += len(ch)
		d.Shifted = false
	}
	d.Valid = d.Value != d.original && utf8.RuneCountInString(d.Value) >= d.rules.min && literalText(d.Value)
}

// Edit accepts only the current panel's controls. Recheck the committed
// target and the original value on every key including Save. A newer state,
// changed permissions or a new sender session invalidates the draft.
func Edit(i int, entity, rev, key string) {
	s := current.Load()
	if s == nil {
		return
	}
	var call component.Call
	s.recv.with(func(l *Layout) {
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.panel
		if p == nil || p.index != i || p.entity != entity || p.rev != rev {
			return
		}
		if key == "edit:cancel" {
			p.draft = nil
			return
		}
		r := s.recv
		if l == nil || l.Rev != rev || i < 0 || i >= len(l.Tiles) || r.pending != nil || r.status != StatusSynced || r.session == "" || l.refresh {
			p.draft = nil
			return
		}
		t := l.Tiles[i]
		t.grant = r.managerGrant(time.Now())
		rules := editableText(t, tileOptions(t))
		if t.I != i || t.Entity != entity || rules.max == 0 {
			p.draft = nil
			return
		}
		d := p.draft
		if d == nil {
			if key == "edit:start" {
				p.draft = &draft{Editor: Editor{Value: t.State, Cursor: len(t.State)}, original: t.State, session: r.session, rules: rules}
			}
			return
		}
		if d.session != r.session || d.original != t.State || d.rules != rules {
			p.draft = nil
			return
		}
		if key != "edit:save" {
			d.key(key)
			return
		}
		if !d.Valid {
			return
		}
		call = component.Call{Service: domain(entity) + ".set_value", Secret: true, Data: map[string]string{"entity_id": entity, "value": d.Value}}
		p.draft = nil
	})
	if call.Service != "" {
		component.CallService.Emit(call)
	}
	Changed.Emit(struct{}{})
}
