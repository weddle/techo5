package tessera

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// RunCard keeps the manager's last-triggered time, not the time the
// user touched the screen. A touch need not have reached Home Assistant.
type RunCard struct {
	Last    int64
	Running bool `json:"run"`
}

func (p *Placed) runData(t Tile) {
	var r RunCard
	if json.Unmarshal(t.X, &r) != nil {
		r = RunCard{}
	}
	p.Run = &r
	if p.Passive {
		return
	}
	// The key identifies what was shown on finger-down. If a script ends
	// mid-press, run:stop disappears and the release cannot restart it.
	switch domain(t.Entity) {
	case "script":
		if t.State == "on" {
			p.addKey("run-card", "run:stop", "stop", "script.turn_off", "", true)
		} else {
			p.addKey("run-card", "run:start", "", "script.turn_on", "", false)
		}
	case "automation":
		p.addKey("run-card", "run:trigger", "", "automation.trigger", "", false)
		if t.State == "on" {
			p.addKey("run-card", "run:disable", "power", "automation.turn_off", "off", true)
		} else {
			p.addKey("run-card", "run:enable", "power", "automation.turn_on", "on", false)
		}
	case "scene":
		p.addKey("run-card", "run:activate", "", "scene.turn_on", "", false)
	case "button", "input_button":
		p.addKey("run-card", "run:press", "", domain(t.Entity)+".press", "", false)
	}
}

func (p *Placed) showRunStatus(o options, lang string, now time.Time) {
	switch domain(p.Entity) {
	case "automation":
		if o.Tap != "run" {
			return
		}
		if p.Run.Running {
			p.Value = locale.Text(lang, "ui_running")
			return
		}
		if p.State == "off" {
			return
		}
	case "script":
		if p.State == "on" {
			p.Value = locale.Text(lang, "ui_running")
			return
		}
		if p.State != "off" {
			p.Value = "—"
			return
		}
	}
	p.Value = p.LastRun(now, lang)
}

// LastRun respects the dashboard's clock preference and local calendar days.
// Yesterday can be 23 or 25 hours ago, and can be in another year.
func (p Placed) LastRun(now time.Time, lang string) string {
	if p.Run == nil || p.Run.Last <= 0 || p.Run.Last > 1<<32-1 {
		return locale.Text(lang, "tessera_never_run")
	}
	at := time.Unix(p.Run.Last, 0).In(now.Location())
	format := "3:04 PM"
	if p.Clock24h {
		format = "15:04"
	}
	label := at.Format(format)
	switch at.Format(time.DateOnly) {
	case now.Format(time.DateOnly):
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		label = locale.Text(lang, "ui_missed_yesterday") + " " + label
	default:
		label = locale.ShortMonthDay(at, lang)
	}
	return fmt.Sprintf(locale.Text(lang, "tessera_last_run"), label)
}
