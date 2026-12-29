//go:build !dot && !spot

package display

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Requests are addressed to a single display. HA chooses the page. No voice
// text, model name, room guess, history or tool data enters the arbiter.
type displayRequest struct {
	Mode     string `json:"mode"`
	Page     string `json:"page"`
	ID       string `json:"context_id"`
	Duration int    `json:"duration"`
	Priority int    `json:"priority"`
	Restore  string `json:"restore"`
	Wake     bool   `json:"wake"`
	Voice    string `json:"voice_behavior"`
	Request  string `json:"request_id"`
}

type displayResult struct {
	Status  string `json:"status"`
	ID      string `json:"context_id,omitempty"`
	Request string `json:"request_id,omitempty"`
}

type displayEntry struct {
	displayRequest
	seq                    uint64
	mode                   config.DashboardMode
	index                  int
	pageID, rev            string
	queued, started, until time.Time
}

// At most eight entries. The last entry wins ties. A deadline starts at
// Present, and continues under a higher priority view. An unshown request
// also has a queue lifetime, so an old request cannot surprise a user later.
const maxContexts = 8
const maxQueue = 3 * time.Minute

type displayContexts struct {
	// Never hold Display.mu while changing a renderer. Serialize that small
	// handoff with a manual gesture or a screen going to sleep.
	switchMu                    sync.Mutex
	entries                     []displayEntry
	epoch, seq, active, visible uint64
	restore                     string
	stay                        displayEntry
	manualUntil                 time.Time
	cooldown                    *time.Duration
	last                        displayResult
	frame                       displayFrame
}

func (c *displayContexts) find(seq uint64) *displayEntry {
	for i := range c.entries {
		if c.entries[i].seq == seq {
			return &c.entries[i]
		}
	}
	return nil
}

func (c *displayContexts) winner() *displayEntry {
	var best *displayEntry
	for i := range c.entries {
		if best == nil || c.entries[i].Priority >= best.Priority {
			best = &c.entries[i]
		}
	}
	return best
}

func (c *displayContexts) reset(status string) {
	if c.active != 0 || len(c.entries) > 0 {
		c.last = displayResult{Status: status}
	}
	c.entries, c.active, c.visible, c.restore = nil, 0, 0, ""
	c.stay = displayEntry{}
}

func (c *displayContexts) remove(i int, status string) {
	e := c.entries[i]
	if c.active == e.seq {
		c.restore = e.Restore
		c.stay = e
		if e.started.IsZero() {
			c.restore = "previous"
		}
	}
	c.last = displayResult{Status: status, ID: e.ID, Request: e.Request}
	c.entries = slices.Delete(c.entries, i, i+1)
}

func (c *displayContexts) prune(now time.Time) {
	for i := len(c.entries) - 1; i >= 0; i-- {
		e := &c.entries[i]
		if !e.until.IsZero() && !now.Before(e.until) || e.started.IsZero() && now.Sub(e.queued) >= maxQueue {
			c.remove(i, "expired")
		}
	}
}

func contextKey(key string) bool {
	if key == "" || len(key) > 64 {
		return false
	}
	for _, c := range key {
		if c < 'a' || c > 'z' {
			if (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' && c != '-' && c != '.' {
				return false
			}
		}
	}
	return true
}

func validContext(in displayRequest) bool {
	if !contextKey(in.ID) || in.Request != "" && !contextKey(in.Request) || in.Priority < 0 || in.Priority > 100 || in.Duration < 0 || in.Duration > 86400 ||
		len(in.Page) > 255 || !utf8.ValidString(in.Page) || strings.IndexFunc(in.Page, unicode.IsControl) >= 0 {
		return false
	}
	switch in.Restore {
	case "previous", "clock", "stay", "home", "default":
	default:
		return false
	}
	return in.Voice == "deferred" || in.Voice == "companion"
}

func (d *Display) displayRequest(in displayRequest, now time.Time) displayResult {
	if in.Restore == "" {
		in.Restore = "previous"
	}
	if in.Voice == "" {
		in.Voice = "deferred"
	}
	if in.ID == "" {
		in.ID = "default"
	}
	in.Page = strings.TrimSpace(in.Page)
	if !validContext(in) {
		return displayResult{Status: "unsupported"}
	}
	f := dashboard.Get()
	epoch := f.ViewEpoch()
	mode := f.ContextMode(in.Mode)
	e := displayEntry{displayRequest: in, mode: mode, queued: now}
	var v tessera.View
	switch mode {
	case config.DashboardOff:
		return displayResult{Status: "renderer_unavailable", ID: in.ID, Request: in.Request}
	case config.DashboardTessera:
		var on bool
		v, on = tessera.Pages()
		if !on || len(v.Pages) == 0 {
			return displayResult{Status: "layout_not_ready", ID: in.ID, Request: in.Request}
		}
	default:
		// These are HA view paths, never external addresses or raw URLs.
		if in.Page != "" && (strings.ContainsAny(in.Page, ":?#\\") || strings.HasPrefix(in.Page, "//") || slices.Contains(strings.Split(in.Page, "/"), "..")) {
			return displayResult{Status: "unsupported", ID: in.ID, Request: in.Request}
		}
	}
	d.mu.Lock()
	c := &d.contexts
	wake := false
	defer func() {
		d.mu.Unlock()
		if wake {
			d.askedAtNight(now)
		}
		d.wake()
	}()
	result := func(s string) displayResult {
		c.last = displayResult{Status: s, ID: e.ID, Request: e.Request}
		return c.last
	}
	if !d.on && !(in.Wake && d.nightDark && nightNow(now)) {
		return result("screen_off")
	}
	if f.ViewEpoch() != epoch {
		return result("superseded")
	}
	if c.epoch != epoch {
		c.reset("superseded")
		c.epoch = epoch
	}
	if now.Before(c.manualUntil) && in.Priority < 80 {
		return result("suppressed_by_user")
	}
	c.prune(now)
	if mode == config.DashboardTessera {
		d.tessSyncLocked(v)
		target := d.tessPage
		if a := c.find(c.visible); a != nil && a.mode == mode {
			if i := a.resolve(v); i >= 0 {
				target = i
			}
		}
		if in.Page != "" {
			target, _ = d.pageReferenceLocked(v, target, in.Page)
			if strings.EqualFold(in.Page, "@back") && c.visible != 0 {
				target = d.tessPage
			}
		}
		if target < 0 || target >= len(v.Pages) {
			title := in.Page
			if strings.HasPrefix(strings.ToLower(title), "title:") {
				title = strings.TrimSpace(title[6:])
			}
			hits := 0
			for _, p := range v.Pages {
				if title != "" && strings.EqualFold(strings.TrimSpace(p.Title), title) {
					hits++
				}
			}
			if hits > 1 {
				return result("ambiguous_page")
			}
			return result("page_not_found")
		}
		e.index, e.pageID, e.rev = target, v.Pages[target].ID, v.Rev
		e.Page = "" // no retained title, and never a path for the other renderers
	}
	if i := slices.IndexFunc(c.entries, func(o displayEntry) bool { return o.ID == e.ID }); i >= 0 {
		c.remove(i, "superseded")
	} else if len(c.entries) >= maxContexts {
		low := 0
		for j := range c.entries {
			if c.entries[j].Priority < c.entries[low].Priority {
				low = j
			}
		}
		if c.entries[low].Priority >= e.Priority {
			return result("suppressed_by_priority")
		}
		c.remove(low, "superseded")
	}
	c.seq++
	e.seq = c.seq
	if e.Request == "" {
		e.Request = strconv.FormatUint(e.seq, 10)
	}
	c.entries = append(c.entries, e)
	if c.winner().seq != e.seq {
		return result("queued")
	}
	wake = e.Wake
	if d.view.Phase != "" && d.view.Phase != "idle" && in.Voice == "deferred" {
		return result("deferred")
	}
	return result("queued")
}

func (e *displayEntry) resolve(v tessera.View) int {
	if e.pageID != "" {
		return tessFind(v, e.pageID, true)
	}
	if v.Rev != e.rev || e.index >= len(v.Pages) {
		return -1
	}
	return e.index
}

func (d *Display) dismissContexts(id string, all bool) displayResult {
	if !all && !contextKey(id) {
		return displayResult{Status: "unsupported"}
	}
	d.mu.Lock()
	defer func() { d.mu.Unlock(); d.wake() }()
	c := &d.contexts
	count := 0
	for i := len(c.entries) - 1; i >= 0; i-- {
		if all || id == c.entries[i].ID {
			c.remove(i, "dismissed")
			count++
		}
	}
	if all {
		c.restore = "previous"
		c.last = displayResult{Status: "dismissed"}
	} else if count == 0 {
		c.last = displayResult{Status: "not_found", ID: id}
	}
	return c.last
}

// stopContexts is used for manual navigation, sleep and explicit dashboard
// actions. A finger gets the page it saw. The next automation must wait.
func (d *Display) stopContexts(manual bool, now time.Time) {
	d.endContexts(manual, now, false)
}

// Validate a physical dashboard gesture under the same locks as the
// handoff, before it can take over a different temporary page.
func (d *Display) endContexts(manual bool, now time.Time, touch bool) bool {
	f := dashboard.Get()
	d.contexts.switchMu.Lock()
	defer d.contexts.switchMu.Unlock()
	d.mu.Lock()
	if touch && !d.tessContactOKLocked() {
		d.mu.Unlock()
		return false
	}
	c := &d.contexts
	epoch, show := c.epoch, c.active != 0
	restore := "previous"
	if !d.on {
		c.frame = displayFrame{}
	}
	if manual {
		hold := 30 * time.Second
		if c.cooldown != nil {
			hold = *c.cooldown
		}
		c.manualUntil = now.Add(hold)
		if e := c.find(c.visible); e != nil && e.seq == c.active {
			d.dash, d.dashHeld, d.dashTouched = true, false, now
			if e.mode == config.DashboardTessera {
				d.tessPage, d.tessID, d.tessRev = e.index, e.pageID, e.rev
				// This same page now belongs to the user, including
				// the rest of a swipe which started on it.
				d.tessShown.context, d.tessFinger.context = 0, 0
			}
			restore = "stay"
		}
	}
	c.reset("superseded")
	d.mu.Unlock()
	if show {
		f.UseContext(epoch, config.DashboardOff, "", restore)
	}
	return true
}

// Called once on each eligible display pass. Never changes a voice.State,
// the microphone, audio, or any persisted dashboard or turn-screen setting.
func (d *Display) contextScene(s *scene, blocked bool) bool {
	f := dashboard.Get()
	voice := s.phase != "idle" && s.phase != "" || s.cue != ""
	// A portrait Panel uses a different surface for a voice cue. Check
	// before taking mu, since the overlay checks take the same lock.
	noTallCue := voice && d.dashPutBy(&scene{cue: "listening"}, true)
	d.contexts.switchMu.Lock()
	defer d.contexts.switchMu.Unlock()
	d.mu.Lock()
	c := &d.contexts
	if c.active == 0 && len(c.entries) == 0 {
		d.mu.Unlock()
		return false
	}
	if c.epoch != f.ViewEpoch() {
		c.reset("superseded")
		d.mu.Unlock()
		return false
	}
	c.prune(s.now)
	epoch := c.epoch
	e := c.winner()
	for e != nil && e.mode == config.DashboardTessera {
		v, on := tessera.Pages()
		if on {
			if index := e.resolve(v); index >= 0 {
				e.index, e.rev = index, v.Rev
				break
			}
		}
		i := slices.IndexFunc(c.entries, func(x displayEntry) bool { return x.seq == e.seq })
		c.remove(i, "page_not_found")
		c.restore = "previous"
		e = c.winner()
	}
	if e == nil {
		restore, old := c.restore, c.active
		c.active, c.visible, c.restore = 0, 0, ""
		if old != 0 {
			switch restore {
			case "home":
				if v, on := tessera.Pages(); on && len(v.Pages) > 0 {
					d.tessSyncLocked(v)
					if c.stay.mode == config.DashboardTessera && d.tessOpenLocked(v, v.Home, false) {
						d.dash, d.dashHeld, d.dashTouched = true, false, s.now
						restore = "stay"
					}
				}
			case "clock":
				d.dash, d.dashHeld, d.dashAwayUntil = false, false, s.now.Add(dashAway)
			case "default":
				d.dash, d.dashHeld, d.dashAwayUntil = false, false, time.Time{}
			case "stay":
				d.dash, d.dashHeld, d.dashTouched = true, false, s.now
				if v, on := tessera.Pages(); on && c.stay.mode == config.DashboardTessera {
					d.tessOpenLocked(v, c.stay.resolve(v), false)
				}
			}
		}
		c.stay = displayEntry{}
		d.mu.Unlock()
		if old != 0 {
			f.UseContext(epoch, config.DashboardOff, "", restore)
			tessera.CancelPending()
		}
		return false
	}
	if blocked || !d.on || voice && e.Voice != "companion" ||
		noTallCue && e.mode != config.DashboardDrawn || s.redClock && !e.Wake {
		d.mu.Unlock()
		return false
	}
	changed := c.active != e.seq
	if changed {
		c.active, c.visible, c.restore = e.seq, 0, ""
	}
	req := *e
	d.mu.Unlock()
	if changed {
		if !f.UseContext(epoch, req.mode, req.Page, "") {
			return false
		}
		tessera.CancelPending()
	}
	if voice && s.phase != "idle" {
		s.cue, s.phase, s.heard, s.reply = cueFailed(s.phase, s.heard, s.reply, s.failed, false)
		s.turnOver = false
	}
	s.contextSeq = req.seq
	if req.Wake && s.redClock {
		s.redClock = false
	}
	return true
}

// Only a successful, unobstructed presentation starts the lifetime.
// Stale frames from a replaced request cannot acknowledge its replacement.
func (d *Display) contextPresented(s *scene, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := &d.contexts
	d.tessPresentedLocked(s)
	c.visible, c.frame = 0, displayFrame{}
	if !d.on || !s.showDash || !d.r.drewDashboard {
		return
	}
	c.frame = displayFrame{Renderer: s.dashMode, Visible: true}
	if s.dashMode == config.DashboardTessera && s.tessOn && s.tessPage >= 0 && s.tessPage < len(s.tessera.Pages) {
		c.frame.PageID, c.frame.Index = s.tessera.Pages[s.tessPage].ID, s.tessPage+1
	}
	if s.contextSeq == 0 || c.active != s.contextSeq {
		return
	}
	e := c.find(s.contextSeq)
	if e == nil || e.mode != s.dashMode || c.epoch != dashboard.Get().ViewEpoch() {
		return
	}
	switch e.mode {
	case config.DashboardStreamed:
		if !s.dash.Ready || !s.dash.Lost.IsZero() {
			return
		}
	case config.DashboardDrawn:
		if len(s.drawn.Sections) == 0 && len(s.drawn.Rooms) == 0 {
			return
		}
	case config.DashboardTessera:
		if !s.tessOn || c.frame.Index == 0 || e.resolve(s.tessera) != s.tessPage {
			return
		}
	}
	c.visible = e.seq
	if e.started.IsZero() {
		e.started = now
		if e.Duration > 0 {
			e.until = now.Add(time.Duration(e.Duration) * time.Second)
		}
		c.last = displayResult{Status: "displayed", ID: e.ID, Request: e.Request}
	}
}
