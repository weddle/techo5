//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraCalendarCard(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	calls := tessCalls(t)
	l := tessOneControl("calendar.demo", "off", "{}", `{"start_view":"week","week_start":"monday","week_numbers":true,"hours":[8,18],"size":"square"}`, `{"cal":{"d":[2026,12,29,1],"r":[-1,14],"c":[[4352464,"One"],[16039242,"Two"]],"e":[[900,960,0,0,"Event with a very long title for narrow displays","Room"],[925,927,0,1,"Overlap"],[975,1030,4,1,"Private"],[1440,2880,1,0,"All day"],[1490,1510,0,1,"Morning"]],"m":3}}`)
	for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {800, 1280}} {
		tessera.Preview(l, 4, 3)
		d := &Display{r: newRenderer(image.NewRGBA(image.Rectangle{Max: sz})), poke: make(chan struct{}, 1)}
		d.tessTapZone(&dashTile{tess: 1, tessRev: l.Rev, entity: l.Tiles[0].Entity})
		now := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
		draw := func() ([]dashTile, *tessera.Panel) {
			t.Helper()
			v, _ := tessera.Current()
			if v.Panel == nil {
				t.Fatalf("%v missing panel", sz)
			}
			d.r.tesseraPage(v, true, 0, dashAdjusting{}, now)
			keys, _ := d.r.dash()
			for j, k := range keys {
				if !k.tessPanel || k.tessRev != l.Rev || !strings.HasPrefix(k.ctl, "panel-") || min(k.r.Dx(), k.r.Dy()) < 24 || !k.r.In(d.r.dst.Bounds()) {
					t.Errorf("%v invalid %s target %q at %v", sz, v.Panel.Mode, k.ctl, k.r)
				}
				for _, other := range keys[:j] {
					if k.r.Overlaps(other.r) {
						t.Errorf("%v %s and %s overlap", sz, k.ctl, other.ctl)
					}
				}
			}
			return keys, v.Panel
		}
		tap := func(prefix string) {
			t.Helper()
			keys, p := draw()
			for _, k := range keys {
				if strings.HasPrefix(k.ctl, prefix) {
					pt := k.r.Min.Add(k.r.Max).Div(2)
					d.tessTap(pt.X, pt.Y)
					return
				}
			}
			t.Fatalf("%v missing %q in %s", sz, prefix, p.Mode)
		}
		if _, p := draw(); p.Mode != "week" {
			t.Fatal("wrong initial view")
		}
		tap("panel-cal-date:0")
		if _, p := draw(); p.Mode != "day" || p.Calendar.Day != 0 {
			t.Fatal("did not select day")
		}
		tap("panel-cal-item:")
		if _, p := draw(); p.Calendar.Event == "" {
			t.Fatal("event did not open")
		}
		tap("panel-cal-back")
		tap("panel-cal-menu")
		tap("panel-cal-source:1")
		tap("panel-cal-month")
		if _, p := draw(); p.Calendar.Hidden != 2 || p.Mode != "month" {
			t.Fatal("source filter lost")
		}
		tap("panel-cal-menu")
		tap("panel-cal-up_next")
		tap("panel-close")
		if tessera.PanelOpen() {
			t.Fatal("close did not dismiss calendar")
		}
	}
	if len(calls()) != 0 {
		t.Fatal("calendar browsing emitted a service")
	}
}
