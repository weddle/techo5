//go:build !dot && !spot

package display

import (
	"hash/crc32"
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

func TestTesseraWordClockWrap(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config.json"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 480)))
	p := r.palette(dashboard.Theme{})
	minutes := locale.SaidTime{Count: "twenty-five", Link: "to", Hour: "three"}
	for _, first := range []bool{true, false} {
		minutes.HourFirst = first
		if !r.tessSaidTime(image.Rect(0, 0, 96, 170), minutes, p) {
			t.Fatal("a tall narrow card has room for the full minute phrase on multiple lines")
		}
	}
	if r.tessSaidTime(image.Rect(0, 0, 50, 30), minutes, p) {
		t.Fatal("use digits when even the smallest complete words cannot fit")
	}
}

func TestTesseraClockLibrary(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config.json"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 480)))
	p := r.palette(dashboard.Theme{})
	at := time.Date(2026, time.July, 23, 14, 37, 31, 0, time.UTC)
	for _, b := range []image.Rectangle{image.Rect(28, 28, 132, 109), image.Rect(16, 16, 152, 388), image.Rect(16, 16, 758, 124)} {
		seen := map[uint32]string{}
		for _, style := range strings.Fields("analog digital dial flip stack corner ring fan sun words lcd wander onedot pride") {
			f := &tessera.Face{Kind: "screen.clock", Style: style, Rise: "06:02", Set: "19:30"}
			paint := func(now time.Time) uint32 {
				clear(r.dst.Pix)
				r.tessClock(b, tessera.Placed{Face: f}, p, p.card, now)
				hash := crc32.ChecksumIEEE(r.dst.Pix)
				for y := b.Min.Y - 4; y < b.Max.Y+4; y++ {
					for x := b.Min.X - 4; x < b.Max.X+4; x++ {
						if !image.Pt(x, y).In(b) && r.dst.RGBAAt(x, y).A != 0 {
							t.Fatalf("%s drew past %v at %d,%d", style, b, x, y)
						}
					}
				}
				return hash
			}
			h := paint(at)
			if was, ok := seen[h]; ok {
				t.Errorf("%s and %s rendered the same on %v", style, was, b)
			}
			seen[h] = style
			if strings.Contains(" analog dial fan onedot pride stack lcd ", " "+style+" ") {
				f.Seconds = true
				if paint(at) == paint(at.Add(17*time.Second)) {
					t.Errorf("no seconds on %s at %v", style, b)
				}
			}
		}
	}
}

func TestTesseraSunTimes(t *testing.T) {
	if _, _, ok := tessDaylight(&tessera.Face{Rise: "bad", Set: "12:00"}); ok {
		t.Fatal("invalid daylight")
	}
	if !tessIsDay(20, 1380, 300) || tessIsDay(300, 1380, 300) || tessIsDay(400, 450, 1100) {
		t.Fatal("daylight across midnight")
	}
}

func TestTesseraClockLocalFormat(t *testing.T) {
	at := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
	was := clock24.Load()
	for _, tt := range []struct {
		h24    bool
		expect string
	}{{true, "14:35"}, {false, "2:35 PM"}} {
		v := tessera.Place(&tessera.Layout{Begin: tessera.Begin{Clock24h: tt.h24}, Pages: []tessera.Page{{Items: []byte(`[{"k":"clock"}]`)}}, Tiles: []tessera.Tile{{Slot: new(int), Entity: "screen.clock", State: "ok"}}}, 4, 3)
		if barText(v.Pages[0].Bar[0], at) != tt.expect || v.Pages[0].Tiles[0].Clock24h != tt.h24 || clock24.Load() != was {
			t.Fatal("clock format escaped the page")
		}
	}
}
