//go:build !dot && !spot

package display

import (
	"image"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
)

func TestTessDockPullFlickAndReversal(t *testing.T) {
	t0 := time.Unix(1, 0)
	for _, c := range []struct {
		name                 string
		from, to, move, wait int
		open, want           bool
	}{
		{"short pull", 0, -48, 190, 160, false, false},
		{"one quarter", 0, -50, 210, 0, false, false},
		{"past one quarter", 0, -51, 210, 0, false, true},
		{"quick up", 0, -24, 25, 3, false, true},
		{"pause stops flick", 0, -24, 25, 150, false, false},
		{"reversed", -100, -76, 23, 0, false, false},
		{"opening bounce", 0, -8, 10, 0, false, false},
		{"short push", 0, 120, 220, 0, true, true},
		{"most of drawer below edge", 0, 153, 290, 0, true, false},
		{"quick down", 0, 24, 30, 0, true, false},
		{"diagonal reversal", 170, 130, 30, 0, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := tessDockMotion{last: t0, sample: c.from}
			end := t0.Add(time.Duration(c.move) * time.Millisecond)
			m.move(image.Pt(0, c.to), end)
			if got := m.settle(c.to, 200, c.open, end.Add(time.Duration(c.wait)*time.Millisecond)); got != c.want {
				t.Errorf("settled open = %v, want %v", got, c.want)
			}
		})
	}
}

func TestTessDockPullPreview(t *testing.T) {
	d := dockRig(t, namedTessLayout())
	start := image.Pt(d.r.w/2, d.r.h-2)
	drag := func(dy int) {
		d.dashGesture(touch.Gesture{Kind: touch.Drag, X: start.X, Y: start.Y + dy, Moved: true})
	}
	d.dashGesture(touch.Gesture{Kind: touch.Hold, X: start.X, Y: start.Y, Moved: true})
	drag(-22)
	s := evalDashScene(d)
	if d.tessDock.group != 0 || s.tessDock == 0 || s.tessDockOffset <= 0 {
		t.Fatal("pull committed early or did not preview")
	}
	d.r.draw(s)
	keys, _ := d.r.dash()
	for _, k := range keys {
		if k.ctl != "dock-close" {
			t.Errorf("partly open chooser exposed %s", k.ctl)
		}
	}
	drag(-36)
	b := evalDashScene(d)
	if b.tessDockOffset != s.tessDockOffset-14 || b.tessPage != s.tessPage {
		t.Fatal("drawer did not track contact")
	}
	drag(0)
	d.dashGesture(touch.Gesture{Kind: touch.Release, X: start.X, Y: start.Y})
	if s := evalDashScene(d); s.tessDock != 0 || s.tessDockOffset != 0 {
		t.Fatal("canceled pull retained a preview")
	}
}

func TestTessDockPartialClipping(t *testing.T) {
	dockRig(t, namedTessLayout())
	v, _ := tessera.Current()
	for len(v.Pages) < 17 {
		v.Pages = append(v.Pages, v.Pages[0])
	}
	for _, size := range []image.Point{{240, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {240, 1920}, {1920, 240}} {
		bounds := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(bounds))
		l := dockLayout(size.X, size.Y, len(tessPageChoices(v, true)))
		for _, offset := range []int{1, l.height / 2, l.height, size.Y - l.box.Min.Y - 1} {
			r.tessDockDraw(v, 0, 0, offset)
			keys, _ := r.dash()
			if len(keys) != 1 || keys[0].ctl != "dock-close" || keys[0].r != bounds {
				t.Fatalf("unsafe pull at %v +%d", size, offset)
			}
		}
	}
}
