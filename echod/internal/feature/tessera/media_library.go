package tessera

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

// The manager owns the media catalogue, play destination and opaque item
// numbers. A player gets a browser only for the lifetime of one opening.
// No URLs, service arguments, titles or item numbers are saved to disk.
type Browser struct {
	r           *Receiver
	tile        int
	entity, rev string
	grant, link uint64
	stack       []BrowsePage // guarded by r.mu
	until       time.Time
}

type BrowsePage struct {
	ID                        uint32
	Title                     string
	Items                     []BrowseItem
	First, Page, Pages, Count int
	Loading, Failed           bool
	folder                    int
	tail                      int // slots per local view when entering the previous packet
}

type BrowseItem struct {
	Title, Icon           string
	Play, Expand, Playing bool
	Pictured              bool // presentation hint only, no image or fetch permission
	token                 int
}

type BrowseAction uint8

const (
	BrowseRoot BrowseAction = iota
	BrowseBack
	BrowseRetry
	BrowseChoose
	BrowseInside
	BrowseStep
)

const (
	browseTimeout = 12 * time.Second
	browseDepth   = 12
	browseLimit   = 48
)

// PlayerBrowser binds a player to one live, unambiguous manager session.
// The manager explicitly marks browsable players in each tile update.
func PlayerBrowser(tile int, entity, rev string) *Browser {
	s := current.Load()
	if s == nil || domain(entity) != "media_player" {
		return nil
	}
	r := s.recv
	r.mu.Lock()
	defer r.mu.Unlock()
	b := &Browser{r: r, tile: tile, entity: entity, rev: rev, link: r.managerLink(), grant: r.managerGrant(time.Now())}
	if !b.valid() {
		return nil
	}
	return b
}

func (b *Browser) valid() bool {
	r := b.r
	s := current.Load()
	if s == nil || s.recv != r || b.link == 0 || r.managerLink() != b.link || b.grant == 0 || b.grant != r.managerGrant(time.Now()) {
		return false
	}
	l := r.active
	if l == nil || l.Rev != b.rev || b.tile < 0 || b.tile >= len(l.Tiles) {
		return false
	}
	t := l.Tiles[b.tile]
	if t.I != b.tile || t.Entity != b.entity || !t.linked || t.Slot == nil || *t.Slot < 0 || t.In != nil || t.Bar != 0 || t.State == "unavailable" || t.State == "unknown" {
		return false
	}
	// The manager can browse on behalf of a followed speaker only
	// while it also identifies the current output choices.
	if t.following && (t.outputs == nil || len(t.outputs.rows) == 0) {
		return false
	}
	o := tileOptions(t)
	var x struct{ LB int }
	return o.Display != "favorite" && o.Display != "watch" && !o.isPress(t) && plan(t, o).active() && json.Unmarshal(t.X, &x) == nil && x.LB == 1
}

// View is a snapshot for one frame. An expired link drops the whole
// back stack so the same player name never revives an old selection.
func (b *Browser) View() (*BrowsePage, bool) {
	if b == nil {
		return nil, false
	}
	b.r.mu.Lock()
	defer b.r.mu.Unlock()
	if !b.valid() {
		b.clear()
		return nil, false
	}
	if len(b.stack) == 0 {
		return nil, true
	}
	p := b.stack[len(b.stack)-1]
	p.Items = slices.Clone(p.Items)
	return &p, true
}

func (b *Browser) clear() {
	if b.r.browse == b {
		b.r.browse = nil
	}
	b.stack = nil
	b.grant = 0
}

func (r *Receiver) nextBrowse() uint32 {
	r.browseView++
	if r.browseView == 0 {
		r.browseView++
	}
	return r.browseView
}

// Move accepts the view ID shown under the finger, never an item token.
// BrowseStep carries the number of visible cells to advance or retreat.
// A tap on a playable folder plays it. A hold opens it to show its tracks.
func (b *Browser) Move(view uint32, action BrowseAction, index int) {
	if b == nil {
		return
	}
	r := b.r
	r.mu.Lock()
	event := b.move(view, action, index)
	grant := b.grant
	r.mu.Unlock()
	if s := current.Load(); event.Name != "" && s != nil && s.recv == r {
		s.emitManager(grant, event)
	}
}

func (b *Browser) move(view uint32, action BrowseAction, index int) component.Event {
	var none component.Event
	r := b.r
	if !b.valid() {
		b.clear()
		return none
	}
	n := len(b.stack)
	var p *BrowsePage
	if n > 0 {
		p = &b.stack[n-1]
		if p.ID != view {
			return none
		}
	} else if view != 0 || action != BrowseRoot {
		return none
	}
	data := map[string]string{"inbox": r.active.Begin.Inbox, "entity": b.entity, "session": r.session, "rev": b.rev}
	var folder, page, tail int
	var title string
	switch action {
	case BrowseRoot:
		if n != 0 {
			return none
		}
	case BrowseBack:
		if r.browse == b {
			r.browse = nil
		}
		b.stack[n-1] = BrowsePage{}
		b.stack = b.stack[:n-1]
		if n > 1 {
			b.stack[n-2].ID = r.nextBrowse()
		}
		return none
	case BrowseRetry:
		if !p.Failed {
			return none
		}
		folder, page, title, tail = p.folder, p.Page, p.Title, p.tail
		b.stack = b.stack[:n-1]
	case BrowseStep:
		if p.Loading || p.Failed || index == 0 || index > browseLimit || index < -browseLimit {
			return none
		}
		next := p.First + index
		if next < 0 && p.First > 0 {
			next = 0 // after a change to a wider grid
		}
		if next >= 0 && next < len(p.Items) {
			p.First, p.ID = next, r.nextBrowse()
			return none
		}
		folder, page, title = p.folder, p.Page, p.Title
		if next < 0 {
			page--
			tail = -index
		} else {
			page++
		}
		if page < 0 || page >= p.Pages {
			return none
		}
		b.stack = b.stack[:n-1]
	case BrowseChoose, BrowseInside:
		if p.Loading || p.Failed || index < 0 || index >= len(p.Items) {
			return none
		}
		item := p.Items[index]
		if action == BrowseChoose && item.Play {
			data["item"] = strconv.Itoa(item.token)
			// No local optimistic "playing" indicator. HA still has to
			// accept the request and may need to wake a speaker first.
			b.stack = nil
			return component.Event{Name: "esphome.screen_play", Data: data}
		}
		if !item.Expand || n >= browseDepth {
			return none
		}
		folder, title = item.token, item.Title
	default:
		return none
	}
	if r.browse != nil && r.browse != b {
		r.browse.clear()
	}
	id := r.nextBrowse()
	b.stack = append(b.stack, BrowsePage{ID: id, Title: title, Page: page, folder: folder, tail: tail, Loading: true})
	r.browse = b
	b.until = time.Now().Add(browseTimeout)
	data["folder"], data["page"], data["view"] = strconv.Itoa(folder), strconv.Itoa(page), strconv.FormatUint(uint64(id), 10)
	time.AfterFunc(browseTimeout, func() { r.expireBrowse(id) })
	return component.Event{Name: "esphome.screen_browse", Data: data}
}

func (r *Receiver) expireBrowse(id uint32) {
	r.mu.Lock()
	b := r.browse
	stale := b != nil && len(b.stack) > 0 && b.stack[len(b.stack)-1].ID == id
	if stale {
		p := &b.stack[len(b.stack)-1]
		p.Loading, p.Failed = false, true
		p.ID = r.nextBrowse()
		r.browse = nil
	}
	r.mu.Unlock()
	if stale {
		Changed.Emit(struct{}{})
	}
}

// A malformed or unrelated reply can't replace a newer result, extend
// the timeout or interrupt the manager's layout transfer.
func (r *Receiver) browseReply(raw []byte) bool {
	b := r.browse
	if b == nil || !b.valid() || len(b.stack) == 0 || time.Now().After(b.until) {
		return false
	}
	p := &b.stack[len(b.stack)-1]
	var msg struct {
		View    uint32
		E, T    string
		F, I    *int
		N, C, X int
		K       [][]json.RawMessage
	}
	if json.Unmarshal(raw, &msg) != nil || msg.View != p.ID || msg.E != b.entity || msg.F == nil || *msg.F != p.folder || msg.I == nil || *msg.I != p.Page ||
		msg.N < 1 || msg.N > browseLimit || p.Page >= msg.N || msg.C < 0 || msg.C > browseLimit || msg.K == nil || len(msg.K) > msg.C || msg.X < 0 || msg.X > 1 || !browseText(msg.T) {
		return false
	}
	if msg.X == 0 && (msg.N > max(1, msg.C) || msg.C > 0 && len(msg.K) == 0 || msg.N == 1 && len(msg.K) != msg.C) {
		return false
	}
	items := make([]BrowseItem, len(msg.K))
	for i, row := range msg.K {
		var flags int
		e := &items[i]
		if len(row) != 4 || json.Unmarshal(row[0], &e.token) != nil || e.token <= 0 || int64(e.token) > 2147483647 ||
			json.Unmarshal(row[1], &e.Title) != nil || !browseText(e.Title) || strings.TrimSpace(e.Title) == "" ||
			json.Unmarshal(row[2], &flags) != nil || flags < 0 || flags > 15 || json.Unmarshal(row[3], &e.Icon) != nil || len(e.Icon) > 12 || !browseText(e.Icon) {
			return false
		}
		e.Icon, _ = iconName(row[3])
		e.Play, e.Expand, e.Playing = flags&1 != 0, flags&2 != 0, flags&8 != 0
		e.Pictured = flags&4 != 0
	}
	p.Items, p.Count, p.Pages = items, msg.C, msg.N
	// A finger held on the loading page is not a tap on a newly
	// arrived track. Use a new identity as soon as the actions change.
	p.ID = r.nextBrowse()
	p.Loading, p.Failed = false, msg.X == 1
	if msg.T != "" {
		p.Title = msg.T
	}
	if p.Failed {
		p.Items = nil
	} else if p.tail > 0 && len(items) != 0 {
		// The manager pages by bytes. A packet may occupy several
		// local views. Back up by one local view, not a whole packet.
		p.First = (len(items) - 1) / p.tail * p.tail
	}
	r.browse = nil
	return true
}

func browseText(s string) bool {
	return len(s) <= 192 && strings.IndexFunc(s, unicode.IsControl) < 0
}
