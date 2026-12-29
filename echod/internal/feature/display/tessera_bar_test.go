//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Direct renderer tests have no device status overlay.
func (r *paint) tesseraPage(v tessera.View, on bool, page int, adj dashAdjusting, now time.Time) {
	r.tesseraLayout(v, on, page, adj, now, image.Rectangle{})
}

func TestTesseraStaleHeader(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		p := tessera.PageView{Title: "An unusually long room title that must give way to status", HomeControl: true, Icon: "home"}
		v := tessera.View{Rev: "demo", Columns: 4, Rows: 3, Pages: []tessera.PageView{{}, p}}
		for _, s := range []scene{{}, {addonListening: true}, {linkDown: linkNoHome, addonListening: true}} {
			pill := r.headerPillAt(s)
			for _, stale := range []bool{false, true, false} {
				v.FeedStale = stale
				s.dashMode, s.tessOn, s.tessPage, s.tessera = config.DashboardTessera, true, 1, v
				s.now = time.Now()
				r.dashboardPage(s)
				zones, _ := r.dash()
				home, warning := false, false
				for i, z := range zones {
					if z.ctl == "page-home" {
						home = true
					}
					if z.ctl != "bar-info" || z.r.Overlaps(pill) {
						continue
					}
					warning = true
					if z.tess != 0 || z.adjust != nil || z.r.Empty() || !z.r.In(r.dst.Bounds()) {
						t.Fatalf("%v bad notice %+v", sz, z)
					}
					for j, q := range zones {
						if i != j && z.r.Overlaps(q.r) {
							t.Fatalf("%v notice %v collides with %q %v", sz, z.r, q.ctl, q.r)
						}
					}
				}
				if !home || warning != stale {
					t.Errorf("%v pill %v stale=%v, notice=%v home=%v", sz, pill, stale, warning, home)
				}
			}
		}
	}
}

func TestTesseraStaleHeaderFitsBesideNetworkStatus(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	pill := image.Rect(260, 3, 540, 28)
	v := tessera.View{Columns: 4, Rows: 3, FeedStale: true, Pages: []tessera.PageView{{BarSet: true}}}
	draw := func(title string) []byte {
		v.Pages[0].Title = title
		r.tesseraLayout(v, true, 0, dashAdjusting{}, time.Now(), pill)
		return pixels(r.dst, image.Rect(pill.Max.X, 0, r.w, r.s(tessBarH)))
	}
	if bytes.Equal(draw(""), draw("Kitchen")) {
		t.Fatal("title lost beside the stale and network indicators")
	}
}

func TestTesseraHeaderCards(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	at := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
	for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		for _, title := range []string{"", "Study"} {
			items := []tessera.BarItem{
				{Kind: "text", Icon: "lightbulb", Color: "FFB300", Link: &tessera.BarLink{Page: 1, Tile: 0, Entity: "light.desk", Detail: true}},
				{Kind: "text", Text: "21 °C", Link: &tessera.BarLink{Page: 1, Tile: 1, Entity: "sensor.roof"}},
				{Kind: "clock"},
			}
			p := tessera.PageView{Title: title, HomeControl: true, BarSet: true, Bar: items}
			v := tessera.View{Rev: "demo", Columns: 4, Rows: 2, Pages: []tessera.PageView{{}, p}}
			r.tesseraPage(v, true, 1, dashAdjusting{}, at)
			keys, _ := r.dash()
			links := 0
			for i, k := range keys {
				if k.tessBar == nil {
					continue
				}
				links++
				if !k.r.In(r.dst.Bounds()) || k.r.Empty() || k.ctl != "bar-card" || k.tessRev != v.Rev {
					t.Errorf("%v invalid header geometry %+v", sz, k)
				}
				for j, q := range keys {
					if i != j && k.r.Overlaps(q.r) {
						t.Errorf("%v header %v overlaps %v", sz, k.r, q.r)
					}
				}
				before := k
				other := *k.tessBar
				before.tessBar = &other
				if !before.sameTessZone(&k) {
					t.Fatal("redraw invalidated the same link")
				}
				other.Page++
				if before.sameTessZone(&k) {
					t.Fatal("gesture switched to another page")
				}
			}
			if sz.X >= 800 && links != 2 {
				t.Errorf("%v expected two links, found %d", sz, links)
			}
			v.Panel = &tessera.Panel{Reading: &items[1], Tile: tessera.Placed{I: 1, Entity: "sensor.roof", Name: "Roof", Value: "21 °C", Icon: "thermometer"}}
			r.tesseraPage(v, true, 1, dashAdjusting{}, at)
			keys, _ = r.dash()
			if len(keys) != 1 || keys[0].ctl != "panel-close" || !keys[0].r.In(r.dst.Bounds()) {
				t.Fatalf("%v readout gained an action or lost Back", sz)
			}
		}
	}
}

func TestTesseraPassiveHeaderDoesNotStartAssist(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	starts, previous := 0, tessAssist
	tessAssist = func() { starts++ }
	t.Cleanup(func() { tessAssist = previous })
	for _, title := range []string{"Home", ""} {
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
		d := &Display{r: r, poke: make(chan struct{}, 1)}
		items := []tessera.BarItem{
			{Kind: "text", Text: "Washer done", Icon: "washing-machine"},
			{Kind: "ago", At: time.Now().Add(-5 * time.Minute)},
			{Kind: "clock"},
		}
		p := tessera.PageView{Title: title, BarSet: true, Bar: items}
		v := tessera.View{Rev: "demo", Columns: 4, Rows: 2, Pages: []tessera.PageView{p}}
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
		zones, _ := r.dash()
		count := 0
		before := starts
		for _, z := range zones {
			if z.ctl != "bar-info" {
				continue
			}
			if z.tess != 0 || z.tessBar != nil || z.adjust != nil || z.r.Empty() {
				t.Errorf("passive header acquired a control or lost its bounds")
			}
			pt := z.r.Min.Add(z.r.Max).Div(2)
			d.tessTap(pt.X, pt.Y)
			count++
		}
		if starts != before || count != 2 {
			t.Fatalf("title %q has %d passive fields and started Assist %d times", title, count, starts-before)
		}
		d.tessTap(640, 370)
		if starts != before+1 {
			t.Fatal("an empty cell no longer starts Assist")
		}
	}
}

func TestTesseraBarMoments(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	now := time.Date(2026, 9, 16, 14, 07, 0, 0, time.UTC)
	for _, c := range []struct {
		offset time.Duration
		want   string
	}{
		{time.Second, "in 1 min"}, {50 * time.Minute, "in 50 min"}, {time.Hour, "in 1 h"}, {24 * time.Hour, "Tomorrow"}, {48 * time.Hour, "in 2 days"},
		{0, "just now"}, {-300 * time.Second, "5 min ago"}, {-7200 * time.Second, "2 h ago"}, {-24 * time.Hour, "Yesterday"}, {-48 * time.Hour, "2 d ago"},
	} {
		if got := barText(tessera.BarItem{Kind: "ago", At: now.Add(c.offset)}, now); got != c.want {
			t.Errorf("offset %v got %q want %q", c.offset, got, c.want)
		}
	}
	if barText(tessera.BarItem{Kind: "ago"}, now) != "—" || barText(tessera.BarItem{Kind: "clock"}, time.Time{}) != "--:--" {
		t.Fatal("missing time turned into a real reading")
	}
}

func TestTesseraBarDialAndIcon(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	now := time.Date(2026, 9, 16, 14, 7, 0, 0, time.UTC)
	for _, size := range []image.Point{{240, 320}, {480, 480}, {960, 480}, {1280, 800}, {1920, 1080}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		pal := r.tessPalette()
		right, base := r.w-10, r.tessBarHeight()/2
		frame := func(it tessera.BarItem, at time.Time) (int, []byte) {
			clear(r.dst.Pix)
			w := r.barItem(it, right, base, pal, at, false)
			if w != r.barItem(it, right, base, pal, at, true) {
				t.Fatal("measured width differs from painted width")
			}
			return w, pixels(r.dst, image.Rect(right-w, 0, right, r.tessBarHeight()))
		}
		dial := tessera.BarItem{Kind: "analog"}
		w, a := frame(dial, now)
		_, b := frame(dial, now.Add(40*time.Second))
		_, c := frame(dial, now.Add(15*time.Minute))
		_, h := frame(dial, now.Add(4*time.Hour))
		if w < 8 || w >= 2*base || !bytes.Equal(a, b) || bytes.Equal(a, c) || bytes.Equal(a, h) {
			t.Fatalf("%v incorrect dial at width %d", size, w)
		}
		mark := tessera.BarItem{Kind: "text", Icon: "lightbulb", Color: "050608"}
		icon, pix := frame(mark, now)
		if icon != w || bytes.Equal(pix, make([]byte, len(pix))) {
			t.Fatalf("%v icon disappeared or used a trailing gap", size)
		}
		mark.Text = "21.4 °C"
		if both, _ := frame(mark, now); both <= w {
			t.Fatal("missing adjacent text")
		}
	}
}

func TestTesseraBarContrast(t *testing.T) {
	light, dark := color.RGBA{248, 242, 236, 255}, color.RGBA{5, 6, 8, 255}
	for _, pal := range []dashPal{{text: light, bg: dark}, {text: dark, bg: light}} {
		for _, hue := range []color.RGBA{dark, light, {0, 0, 255, 255}, {255, 193, 7, 255}, {128, 128, 128, 255}} {
			for _, large := range []bool{false, true} {
				want := 4.5
				if large {
					want = 3
				}
				got := barAccent(hue, pal, large)
				if colorContrast(got, pal.bg) < want || colorContrast(hue, pal.bg) >= want && got != hue {
					t.Fatalf("bar hue %v on %v became %v for contrast %g", hue, pal.bg, got, want)
				}
			}
		}
	}
}

func TestTesseraSmallHeader(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	layout := tessOneControl("switch.fountain", "off", "{}", `{"controls":"toggle"}`, "{}")
	tile := tessera.Place(layout, 2, 2).Pages[0].Tiles[0]
	at := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
	for _, size := range []image.Point{{240, 240}, {240, 960}, {480, 800}, {1920, 240}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		for _, detail := range []bool{false, true} {
			p := tessera.PageView{HomeControl: true, Title: "Study", BarSet: true, Excluded: detail, Tiles: []tessera.Placed{tile}}
			v := tessera.View{Rev: "demo", Columns: 2, Rows: 2, Pages: []tessera.PageView{p, p}}
			v.Navigation.HideButtons = detail
			var bounds image.Rectangle
			for _, mode := range []string{"empty", "icon", "digit", "passive"} {
				page := 1
				var item tessera.BarItem
				switch mode {
				case "empty":
					page = 0
				case "icon":
					item = tessera.BarItem{Kind: "text", Icon: "thermometer"}
				case "digit", "passive":
					item = tessera.BarItem{Kind: "text", Text: "7"}
				}
				active := mode == "icon" || mode == "digit"
				if active {
					item.Link = &tessera.BarLink{Page: 1, Tile: 1, Entity: "sensor.roof"}
				}
				if mode != "empty" {
					v.Pages[page].Bar = []tessera.BarItem{item, {Kind: "clock"}}
				}
				r.tesseraPage(v, true, page, dashAdjusting{}, at)
				keys, _ := r.dash()
				body := keys[len(keys)-1].r
				if bounds.Empty() {
					bounds = body
				}
				if bounds != body {
					t.Errorf("%v %s: tile moved from %v to %v", size, mode, bounds, body)
				}
				seen := map[string]bool{}
				for i, k := range keys {
					seen[k.ctl] = true
					if k.ctl == "power" {
						if !k.r.In(body) || min(k.r.Dx(), k.r.Dy()) < tessMinKey {
							t.Errorf("%v %s: tile lost its power key %v", size, mode, k.r)
						}
						continue
					}
					if k.ctl != "bar-card" && k.ctl != "bar-info" && k.ctl != "page-home" && k.ctl != "page-back" {
						continue
					}
					if k.ctl != "bar-info" && min(k.r.Dx(), k.r.Dy()) < tessMinKey || k.r.Max.Y > body.Min.Y {
						t.Errorf("%v %s: %s area %v above %v", size, mode, k.ctl, k.r, body)
					}
					if k.ctl == "bar-info" && (k.tessBar != nil || k.tess != 0) {
						t.Fatal("unlinked reading gained a target")
					}
					for j, other := range keys {
						if i != j && k.r.Overlaps(other.r) {
							t.Errorf("%v %s: %s overlaps %s", size, mode, k.ctl, other.ctl)
						}
					}
				}
				if !seen["power"] || seen["bar-card"] != active || seen["bar-info"] != (mode == "passive") ||
					seen["page-home"] != (!detail && page == 1) || seen["page-back"] != detail {
					t.Errorf("%v %s detail=%t: controls %v", size, mode, detail, seen)
				}
			}
		}
	}
}
