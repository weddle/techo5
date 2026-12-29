package tessera

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"golang.org/x/text/unicode/norm"
)

const (
	lampOptionLimit   = 1024
	lampOptionPages   = 8
	lampOptionTimeout = 12 * time.Second
	lampChoiceLife    = time.Minute
)

// A light and a select can both offer choices, but have different
// actions. Keep the identity read from the live parent entirely private.
type LampPicker struct {
	timer        *time.Timer
	r            *Receiver
	ref          LampRef
	scope, grant uint64
	row          LampSetting
	page, pages  int
	more         bool
	until        time.Time
	choices      LampChoices
}

type LampChoices struct {
	ID              uint32
	Names           []string
	Loading, Failed bool
}

var lampViews atomic.Uint32

func (ref LampRef) Options(scope uint64, row int) *LampPicker {
	s := current.Load()
	if s == nil || scope == 0 || row < 0 || PanelOpen() {
		return nil
	}
	r := s.recv
	r.mu.Lock()
	t, ok := ref.settingsTile(r)
	if !ok || t.lampScope != scope {
		r.mu.Unlock()
		return nil
	}
	rows := t.lampRows
	if row >= len(rows) || rows[row].Kind == "number" {
		r.mu.Unlock()
		return nil
	}
	p := &LampPicker{r: r, ref: ref, scope: scope, grant: t.grant, row: rows[row]}
	r.clearLampPicker()
	r.lampPicker = p
	r.mu.Unlock()
	p.ask()
	return p
}

// Must hold the receiver lock. Both the helper and the entire parent
// state came from the same frame. A new opener supersedes the old one.
func (p *LampPicker) valid() bool {
	if p.r.lampPicker != p {
		return false
	}
	t, ok := p.ref.settingsTile(p.r)
	return ok && t.lampScope == p.scope && t.grant == p.grant
}

func (p *LampPicker) ask() {
	r := p.r
	r.mu.Lock()
	if !p.valid() {
		r.mu.Unlock()
		return
	}
	id := lampViews.Add(1)
	if id == 0 {
		id = lampViews.Add(1)
	}
	p.choices.ID, p.choices.Loading = id, true
	p.until = time.Now().Add(lampOptionTimeout)
	request := component.Event{Name: "esphome.screen_options", Data: map[string]string{
		"inbox": r.active.Begin.Inbox, "session": r.session, "rev": p.ref.Rev,
		"entity": p.row.entity, "page": strconv.Itoa(p.page), "view": strconv.FormatUint(uint64(id), 10),
	}}
	r.expirePicker(id, lampOptionTimeout)
	r.mu.Unlock()
	if s := current.Load(); s == nil || s.recv != r || !s.emitManager(p.grant, request) {
		p.Close()
		return
	}
}

func (r *Receiver) expirePicker(id uint32, delay time.Duration) {
	p := r.lampPicker
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(delay, func() {
		r.mu.Lock()
		expired := r.lampPicker == p && p.choices.ID == id && !time.Now().Before(p.until)
		if expired {
			r.clearLampPicker()
		}
		r.mu.Unlock()
		if s := current.Load(); expired && s != nil && s.recv == r {
			Changed.Emit(struct{}{})
		}
	})
}

// The only result accepted is the requested page under its original view.
// Never make a partial list actionable, even while awaiting a later page.
func (r *Receiver) lampReply(raw []byte) bool {
	p := r.lampPicker
	if p == nil || !p.choices.Loading || !p.valid() || !time.Now().Before(p.until) {
		return false
	}
	var msg struct {
		View uint32
		E    string
		I    *int
		N    int
		O    []string
	}
	if json.Unmarshal(raw, &msg) != nil || msg.View == 0 || msg.View != p.choices.ID || msg.E != p.row.entity || msg.I == nil || *msg.I != p.page {
		return false
	}
	fail := func() bool {
		p.choices = LampChoices{ID: msg.View, Failed: true}
		return true
	}
	if msg.N <= p.page || msg.N > lampOptionPages || p.page > 0 && p.pages != msg.N || len(msg.O) == 0 || len(msg.O)+len(p.choices.Names) > lampOptionLimit {
		return fail()
	}
	p.pages = msg.N
	p.choices.Names = append(p.choices.Names, msg.O...)
	if p.page+1 < p.pages {
		p.page++
		p.choices.ID = 0
		p.more = true
		return true
	}
	names := p.choices.Names
	if p.row.count > 0 && (p.row.count != len(names) || !slices.Contains(names, p.row.Current)) {
		return fail()
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		k := strings.ToLower(norm.NFKC.String(name))
		if !lampLabel(name, 48) || seen[k] || strings.Join(strings.Fields(name), " ") != name {
			return fail()
		}
		seen[k] = true
	}
	p.choices.ID = lampViews.Add(1)
	p.choices.Loading = false
	p.until = time.Now().Add(lampChoiceLife)
	r.expirePicker(p.choices.ID, lampChoiceLife)
	return true
}

func (p *LampPicker) Choices() LampChoices {
	if p == nil {
		return LampChoices{}
	}
	r := p.r
	r.mu.Lock()
	defer r.mu.Unlock()
	if !p.valid() || !time.Now().Before(p.until) {
		return LampChoices{Failed: true}
	}
	out := p.choices
	out.Names = nil
	if !out.Loading && !out.Failed {
		out.Names = slices.Clone(p.choices.Names)
	}
	return out
}

// All cached choices and their expiry timer belong to one opening.
func (r *Receiver) clearLampPicker() {
	if p := r.lampPicker; p != nil {
		if p.timer != nil {
			p.timer.Stop()
		}
		p.choices = LampChoices{}
		p.row = LampSetting{}
		r.lampPicker = nil
	}
}

func (p *LampPicker) Close() {
	if p == nil {
		return
	}
	p.r.mu.Lock()
	if p.r.lampPicker == p {
		p.r.clearLampPicker()
	}
	p.choices = LampChoices{}
	p.r.mu.Unlock()
}

// Confirm consumes a single completed picker. The option is resolved by
// index from its original answer, not from text sent back by the display.
func (p *LampPicker) Confirm(view uint32, index int) bool {
	if p == nil || view == 0 || index < 0 || PanelOpen() {
		return false
	}
	r := p.r
	r.mu.Lock()
	q := p.choices
	if !p.valid() || q.ID != view || q.Loading || q.Failed || index >= len(q.Names) || !time.Now().Before(p.until) {
		r.mu.Unlock()
		return false
	}
	name, row := q.Names[index], p.row
	r.clearLampPicker()
	r.mu.Unlock()
	if row.Kind == "effect" {
		return p.ref.sendSetting(p.scope, "light.turn_on", map[string]any{"entity_id": p.ref.Entity, "effect": name})
	}
	if row.Kind == "select" && name != row.Current {
		return p.ref.sendSetting(p.scope, "select.select_option", map[string]any{"entity_id": row.entity, "option": name})
	}
	return false
}
