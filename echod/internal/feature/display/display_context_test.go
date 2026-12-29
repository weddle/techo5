//go:build !dot && !spot

package display

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraUsesDisplayConnection(t *testing.T) {
	connected := tessera.Get().HomeConnected
	t.Cleanup(setLinkLooks(func() bool { return true }, nil, nil))
	if connected == nil || !connected() {
		t.Fatal("the receiver missed the display's Home Assistant connection")
	}
	t.Cleanup(setLinkLooks(func() bool { return false }, nil, nil))
	if connected() {
		t.Fatal("the receiver missed a disconnect")
	}
}

func contextRig(t *testing.T) (*Display, *dashboard.Feature) {
	t.Helper()
	d, f := dashModeRig(t)
	d.on = true
	if err := config.Set().Dashboard().Mode(config.DashboardTessera); err != nil {
		t.Fatal(err)
	}
	tessera.Preview(namedTessLayout(), 4, 2)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	return d, f
}

// A frame becomes visible only after a real draw followed by a successful
// Present. No audio, network or hardware is needed for this transition.
func contextFrame(d *Display, s scene) scene {
	d.dashScene(&s, s.showSheet)
	if s.showDash {
		d.r.draw(s)
	}
	d.contextPresented(&s, s.now)
	return s
}

func TestDisplayContextVoice(t *testing.T) {
	for _, behavior := range []string{"deferred", "companion"} {
		t.Run(behavior, func(t *testing.T) {
			d, _ := contextRig(t)
			now := time.Now()
			at := func(seconds int) time.Time { return now.Add(time.Duration(seconds) * time.Second) }
			d.view.Phase = "listening"
			r := d.displayRequest(displayRequest{Page: "Comfort", Duration: 4, Voice: behavior}, now)
			if r.Request == "" || behavior == "deferred" && r.Status != "deferred" || behavior == "companion" && r.Status != "queued" {
				t.Fatal(r)
			}
			for i, phase := range []string{"listening", "thinking", "replying", "listening"} {
				d.view.Phase = phase
				s := contextFrame(d, scene{now: at(i), phase: phase, heard: "private", reply: "response"})
				if d.view.Phase != phase {
					t.Fatal("changed the voice state")
				}
				if behavior == "deferred" {
					if s.showDash || s.phase != phase || s.heard != "private" {
						t.Fatal("interrupted the turn")
					}
				} else if lit, _ := cueOver(s); !s.showDash || s.tessPage != 1 || !lit || s.cue != phase || s.heard != "" || s.reply != "" {
					t.Fatalf("missing companion or leaked speech, phase=%q page=%d cue=%q", phase, s.tessPage, s.cue)
				}
			}
			d.view.Phase = "idle"
			frame := contextFrame(d, scene{now: at(4), phase: "idle"})
			if behavior == "deferred" {
				if !frame.showDash || frame.tessPage != 1 || d.displayState(at(4)).Remaining != 4 {
					t.Fatal("voice used the display duration")
				}
				frame = contextFrame(d, scene{now: at(8), phase: "idle"})
			}
			if frame.showDash || d.displayState(at(8)).Last.Status != "expired" {
				t.Fatal("page did not expire")
			}
		})
	}
}

func TestDisplayContextPriorityAndRestoration(t *testing.T) {
	d, f := contextRig(t)
	if err := f.Show("Home", "tessera"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	at := func(seconds int) time.Time { return now.Add(time.Duration(seconds) * time.Second) }
	show := func(id, page string, p, duration, sec int) displayResult {
		return d.displayRequest(displayRequest{ID: id, Page: page, Priority: p, Duration: duration}, at(sec))
	}
	frame := func(sec, want int) {
		t.Helper()
		s := contextFrame(d, scene{now: at(sec), phase: "idle"})
		if !s.showDash || s.tessPage != want {
			t.Fatalf("frame %d: want page %d, got %d (%v)", sec, want, s.tessPage, d.displayState(at(sec)))
		}
	}
	show("music", "Comfort", 20, 10, 0)
	frame(0, 1)
	show("urgent", "Detail", 90, 3, 1)
	if q := show("other", "@home", 10, 1, 1); q.Status != "queued" {
		t.Fatal(q)
	}
	frame(1, 2)
	frame(4, 1)
	if d.displayState(at(4)).Remaining != 6 {
		t.Fatal("restarted interrupted context")
	}
	frame(10, 0)
	frame(11, 0)
	if len(d.contexts.entries) != 0 || f.ActiveMode() != config.DashboardTessera || d.tessPage != 0 {
		t.Fatal("previous view not restored")
	}
	r := show("activity", "Comfort", 20, 0, 12)
	frame(12, 1)
	old := scene{now: at(13), phase: "idle"}
	d.dashScene(&old, false)
	newer := show("activity", "Detail", 20, 0, 13)
	d.r.draw(old)
	d.contextPresented(&old, at(13))
	if r.Request == newer.Request || len(d.contexts.entries) != 1 || d.displayState(at(13)).ID != "" {
		t.Fatal("stale frame accepted")
	}
	frame(13, 2)
	if d.dismissContexts("activity", false).Status != "dismissed" {
		t.Fatal("dismiss failed")
	}
	frame(14, 0)
}

func TestDisplayContextMaskedOrFailedFrame(t *testing.T) {
	d, _ := contextRig(t)
	now := time.Now()
	req := displayRequest{Page: "Comfort", Duration: 3}
	d.displayRequest(req, now)
	for _, s := range []scene{{showCamera: true}, {showWeather: true}, {showCalendar: true}, {showSheet: true}, {showDrawer: true}, {showAlert: true}, {redClock: true}, {showCast: true}, {showVolume: true}} {
		s.now, s.phase = now, "idle"
		contextFrame(d, s)
		if d.displayState(now).ID != "" {
			t.Fatal("covered page acknowledged")
		}
	}
	s := scene{now: now, phase: "idle"}
	d.dashScene(&s, false)
	d.r.draw(s)
	// The device failed to present. Skip the acknowledgment.
	if d.displayState(now).Remaining != 0 {
		t.Fatal("countdown started before Present")
	}
	now = now.Add(time.Minute)
	contextFrame(d, scene{now: now, phase: "idle"})
	if d.displayState(now).Remaining != 3 {
		t.Fatal("lifetime did not begin at first presentation")
	}
	d.stopContexts(true, now)
	if d.tessPage != 1 || d.displayRequest(req, now).Status != "suppressed_by_user" {
		t.Fatal("manual takeover lost")
	}
	req.Priority = 80
	if d.displayRequest(req, now).Status != "queued" {
		t.Fatal("explicit request refused")
	}
	d.on = false
	d.stopContexts(false, now)
	req.Wake = true
	if d.displayRequest(req, now).Status != "screen_off" || d.displayState(now).Visible {
		t.Fatal("manual screen-off bypassed")
	}
}

func TestDisplayContextLayoutAndRenderer(t *testing.T) {
	d, f := contextRig(t)
	now := time.Now()
	if err := config.Set().Dashboard().Mode(config.DashboardDrawn); err != nil {
		t.Fatal(err)
	}
	if err := f.Show("level/room", "drawn"); err != nil {
		t.Fatal(err)
	}
	req := displayRequest{Mode: "tessera", Page: "Comfort", ID: "climate"}
	d.displayRequest(req, now)
	l := namedTessLayout()
	l.Rev = "9876543210abcdef"
	l.Pages[1].ID, l.Pages[2].ID = l.Pages[2].ID, l.Pages[1].ID
	l.Pages[2].Title = "Air"
	tessera.Preview(l, 4, 2)
	s := contextFrame(d, scene{now: now, phase: "idle"})
	if !s.showDash || s.tessPage != 2 || f.Mode() != config.DashboardDrawn {
		t.Fatal("lost ID or changed stored renderer")
	}
	l.Rev = "aabbccdd12345678"
	l.Pages[2].ID = "1234123412341234"
	tessera.Preview(l, 4, 2)
	if d.contextScene(&s, false) || f.ActiveMode() != config.DashboardDrawn || f.ActivePath() != "level/room" || d.displayState(now).Last.Status != "page_not_found" {
		t.Fatal("did not restore previous path")
	}
	if d.displayRequest(req, now).Status != "queued" {
		t.Fatal("request after refresh")
	}
	if err := f.Show("Home", "tessera"); err != nil {
		t.Fatal(err)
	}
	if len(d.contexts.entries) != 0 {
		t.Fatal("explicit navigation lost")
	}
	tessera.Preview(nil, 0, 0)
	if d.displayRequest(req, now).Status != "layout_not_ready" {
		t.Fatal("missing layout accepted")
	}
	if (&Display{}).displayState(now).ID != "" {
		t.Fatal("temporary data survived a restart")
	}
}

func TestDisplayContextLimitsAndActions(t *testing.T) {
	d, _ := contextRig(t)
	now := time.Now()
	for _, bad := range []displayRequest{{Page: "missing"}, {Page: "index:0"}, {Priority: 101}, {Priority: -1}, {Duration: -1}, {Restore: "unexpected"}, {Voice: "always"}, {ID: "words with spaces"}, {Mode: "bogus"}, {Mode: "drawn", Page: "https://example.invalid"}} {
		if r := d.displayRequest(bad, now); r.Status == "queued" || len(d.contexts.entries) > 0 {
			t.Fatal(bad, r)
		}
	}
	l := namedTessLayout()
	l.Pages[2].Title = "COMFORT"
	tessera.Preview(l, 4, 2)
	if r := d.displayRequest(displayRequest{Page: "Comfort"}, now); r.Status != "ambiguous_page" {
		t.Fatal(r)
	}
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			d.displayRequest(displayRequest{Page: "@home", ID: string(rune('A' + i%26)), Priority: 40}, now)
		})
	}
	wg.Wait()
	if len(d.contexts.entries) != maxContexts || d.displayRequest(displayRequest{ID: "lower", Priority: 20}, now).Status != "suppressed_by_priority" {
		t.Fatal("queue bounds")
	}
	d.contextScene(&scene{now: now.Add(maxQueue)}, true)
	if len(d.contexts.entries) > 0 {
		t.Fatal("stale queued request")
	}
	invoke := func(name string, args map[string]any) any {
		t.Helper()
		c, err := esphome.NewCall(args)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range d.Actions() {
			if a.Name == name {
				if !a.Answers || len(a.Args) != len(args) {
					t.Fatal(name)
				}
				out, err := a.Run(c)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
		}
		t.Fatal(name)
		return nil
	}
	pages, _ := json.Marshal(invoke("display_pages", nil))
	if strings.Contains(string(pages), "light.kitchen") || !strings.Contains(string(pages), "Comfort") {
		t.Fatal("wrong page metadata")
	}
	res := invoke("display_context", map[string]any{"mode": "tessera", "page": "index:2", "context_id": "climate", "duration": 30, "priority": 60, "restore": "previous", "wake": false, "voice_behavior": "companion"}).(displayResult)
	if res.Status != "queued" || invoke("display_state", nil).(displayStatus).Pending != 1 {
		t.Fatal(res)
	}
	if invoke("display_clear", nil).(displayResult).Status != "dismissed" || len(d.contexts.entries) != 0 {
		t.Fatal("clear")
	}
}

func TestDisplayContextUsesVisibleTesseraPage(t *testing.T) {
	d, f := contextRig(t)
	if err := f.Show("Home", "tessera"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	d.displayRequest(displayRequest{Page: "Comfort", ID: "demo", Duration: 10}, now)
	s := contextFrame(d, scene{now: now, phase: "idle"})
	check := func(s scene, page int) {
		t.Helper()
		if !s.tessOn || s.tessPage != page || d.tessPage != 0 || len(s.tessera.Pages[page].Tiles) != 1 || s.tessera.Pages[page].Tiles[0].I != 2 {
			t.Fatalf("context lost tile on page %d or changed the manual selection", page)
		}
	}
	check(s, 1)
	if len(s.tessera.Pages[0].Tiles) != 0 {
		t.Error("prepared the hidden manual page")
	}
	// The commit arrives after the context was resolved, before the view.
	next := scene{now: now.Add(time.Second), phase: "idle"}
	if !d.contextScene(&next, false) {
		t.Fatal("context unexpectedly ended")
	}
	l := namedTessLayout()
	l.Rev = "aaaabbbbccccdddd"
	l.Pages[1], l.Pages[2] = l.Pages[2], l.Pages[1]
	l.Pages[1].P, l.Pages[2].P = 1, 2
	l.Tiles[2].Slot = new(16)
	tessera.Preview(l, 4, 2)
	d.tessScene(&next)
	check(next, 2)
	if next.tessera.Rev != l.Rev {
		t.Fatal("stale context revision")
	}
	check(contextFrame(d, scene{now: now.Add(2 * time.Second), phase: "idle"}), 2)
	restored := contextFrame(d, scene{now: now.Add(11 * time.Second), phase: "idle"})
	if restored.tessPage != 0 || len(restored.tessera.Pages[0].Tiles) != 2 || len(restored.tessera.Pages[2].Tiles) != 0 {
		t.Fatal("manual page did not resume after expiry")
	}
}
