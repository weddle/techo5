//go:build !dot && !spot

package display

import (
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Publish the frame actually presented, not a guess based on the configured
// dashboard. The countdown is returned on request only, never every second
// to the recorder. No tile states, user speech or dashboard URLs.
type displayFrame struct {
	Renderer config.DashboardMode `json:"renderer"`
	Visible  bool                 `json:"dashboard_visible"`
	PageID   string               `json:"page_id,omitempty"`
	Index    int                  `json:"index,omitempty"`
}

type displayStatus struct {
	displayFrame
	ID        string        `json:"context_id,omitempty"`
	Request   string        `json:"request_id,omitempty"`
	Priority  int           `json:"priority"`
	Remaining int           `json:"remaining,omitempty"`
	Manual    bool          `json:"manual_override"`
	Pending   int           `json:"pending"`
	Last      displayResult `json:"last"`
}

func (d *Display) displayState(now time.Time) displayStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := &d.contexts
	out := displayStatus{displayFrame: c.frame, Manual: now.Before(c.manualUntil), Pending: len(c.entries), Last: c.last}
	if !out.Visible {
		out.Renderer = dashboard.Get().ActiveMode()
	}
	if e := c.find(c.visible); e != nil {
		out.ID, out.Request, out.Priority = e.ID, e.Request, e.Priority
		out.Pending--
		if !e.until.IsZero() {
			out.Remaining = max(0, int((e.until.Sub(now)+time.Second-1)/time.Second))
		}
	}
	return out
}

type displayPage struct {
	Index    int    `json:"index"`
	ID       string `json:"id,omitempty"`
	Title    string `json:"title"`
	Home     bool   `json:"home"`
	Excluded bool   `json:"excluded,omitempty"`
}

type displayPages struct {
	Status   string               `json:"status"`
	Renderer config.DashboardMode `json:"renderer"`
	Rev      string               `json:"revision,omitempty"`
	Home     string               `json:"home,omitempty"`
	Pages    []displayPage        `json:"pages"`
}

// Only the metadata of the layout in force. The pending transfer and all
// tile data stay private, even if the manager is partway through an edit.
func listDisplayPages() displayPages {
	v, on := tessera.Pages()
	out := displayPages{Status: "layout_not_ready", Renderer: config.DashboardTessera, Pages: []displayPage{}}
	if !on || len(v.Pages) == 0 {
		return out
	}
	out.Status, out.Rev = "ok", v.Rev
	for i, p := range v.Pages {
		out.Pages = append(out.Pages, displayPage{i + 1, p.ID, p.Title, i == v.Home, p.Excluded})
		if i == v.Home {
			out.Home = p.ID
		}
	}
	return out
}

func (d *Display) setManualHold(seconds int) displayResult {
	if seconds < 0 || seconds > 3600 {
		return displayResult{Status: "unsupported"}
	}
	hold := time.Duration(seconds) * time.Second
	d.mu.Lock()
	d.contexts.cooldown = &hold
	if hold == 0 {
		d.contexts.manualUntil = time.Time{}
	}
	d.mu.Unlock()
	return displayResult{Status: "ok"}
}

// ESPHome arguments are all required. The short show_page action is still
// available, and every advanced call receives a device-local request ID.
func (d *Display) contextActions() []*esphome.Action {
	return []*esphome.Action{
		{Name: "display_context", Answers: true, Args: []esphome.Arg{
			{Name: "mode", Type: esphome.ArgString}, {Name: "page", Type: esphome.ArgString},
			{Name: "context_id", Type: esphome.ArgString}, {Name: "duration", Type: esphome.ArgInt},
			{Name: "priority", Type: esphome.ArgInt}, {Name: "restore", Type: esphome.ArgString},
			{Name: "wake", Type: esphome.ArgBool}, {Name: "voice_behavior", Type: esphome.ArgString},
		}, Run: func(c esphome.Call) (any, error) {
			return d.displayRequest(displayRequest{Mode: c.String("mode"), Page: c.String("page"), ID: c.String("context_id"),
				Duration: c.Int("duration"), Priority: c.Int("priority"), Restore: c.String("restore"),
				Wake: c.Bool("wake"), Voice: c.String("voice_behavior")}, time.Now()), nil
		}},
		{Name: "display_dismiss", Answers: true, Args: []esphome.Arg{{Name: "context_id", Type: esphome.ArgString}},
			Run: func(c esphome.Call) (any, error) { return d.dismissContexts(c.String("context_id"), false), nil }},
		{Name: "display_clear", Answers: true, Run: func(esphome.Call) (any, error) { return d.dismissContexts("", true), nil }},
		{Name: "display_home", Run: func(esphome.Call) (any, error) {
			f := dashboard.Get()
			if f.ActiveMode() == config.DashboardTessera {
				return nil, f.Show("@home", string(config.DashboardTessera))
			}
			return nil, f.Show("", "")
		}},
		{Name: "display_state", Answers: true, Run: func(esphome.Call) (any, error) { return d.displayState(time.Now()), nil }},
		{Name: "display_pages", Answers: true, Run: func(esphome.Call) (any, error) { return listDisplayPages(), nil }},
		{Name: "display_manual_hold", Answers: true, Args: []esphome.Arg{{Name: "seconds", Type: esphome.ArgInt}},
			Run: func(c esphome.Call) (any, error) { return d.setManualHold(c.Int("seconds")), nil }},
	}
}
