//go:build !dot && !spot

package display

import (
	"hash/crc32"
	"image"
	"math"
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

// TestTesseraClockAngles verifies that hours keep their position on a
// stretched card. A screen-space ellipse would point to the wrong hour.
func TestTesseraClockAngles(t *testing.T) {
	for _, size := range []image.Point{{98, 64}, {100, 590}, {870, 101}, {260, 260}} {
		box := image.Rectangle{Max: size}.Add(image.Pt(30, 30))
		for _, round := range []bool{false, true} {
			rim := newClockRim(box, round)
			for i := range 120 {
				turn := float64(i) / 120
				x, y := rim.point(turn, 1)
				if !image.Pt(int(x), int(y)).In(box) {
					t.Fatalf("tick %d outside %v", i, box)
				}
				theta := math.Atan2(x-rim.cx, rim.cy-y)
				if math.Abs(math.Remainder(theta-turn*math.Pi*2, math.Pi*2)) > 1e-6 {
					t.Fatalf("angle %d skewed at %v", i, size)
				}
				if round && math.Abs(math.Hypot(x-rim.cx, y-rim.cy)-min(rim.rx, rim.ry)) > .01 {
					t.Fatalf("circular dial stretched at %v", size)
				}
			}
		}
	}
}

// At three o'clock the hands point along different axes. Size the face
// to the shorter side and keep its hour hand short on either orientation.
func TestTesseraClockPlainHands(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	p := r.tessPalette()
	p.text = rgb(0xffffff)
	now := time.Date(2026, 12, 29, 3, 0, 0, 0, time.UTC)
	for _, style := range []string{"onedot", "pride"} {
		tile := tessera.Placed{Face: &tessera.Face{Kind: "screen.clock", Style: style}}
		for _, size := range []image.Point{{104, 80}, {100, 590}, {870, 100}, {1248, 722}} {
			clear(r.dst.Pix)
			r.tessClock(image.Rectangle{Max: size}, tile, p, p.card, now)
			cx, cy := size.X/2, size.Y/2
			leg := min(size.X, size.Y)
			hour, minute := 0, 0
			for x := cx; x < size.X; x++ {
				c := r.dst.RGBAAt(x, cy)
				if min(c.R, c.G, c.B) > 128 {
					hour = x - cx
				}
			}
			for y := cy; y >= 0; y-- {
				c := r.dst.RGBAAt(cx, y)
				if min(c.R, c.G, c.B) > 128 {
					minute = cy - y
				}
			}
			if hour < leg/5 || hour*4 >= minute*3 || minute < leg/3 || minute > leg/2 {
				t.Errorf("%s at %v: hour %d, minute %d", style, size, hour, minute)
			}
			if style == "onedot" {
				// Count partial pixels on the thinnest antialiased lines.
				h, m := 0, 0
				for i := -leg / 10; i < leg/10; i++ {
					h += int(r.dst.RGBAAt(cx+leg/6, cy+i).R)
					m += int(r.dst.RGBAAt(cx+i, cy-leg/6).R)
				}
				if m < 255 || h < m*3/2 {
					t.Errorf("%v indistinct stroke weights %d and %d", size, h, m)
				}
			}
		}
	}
}

func TestTesseraClockObservesFrameOnly(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 340, 270)))
	p := r.tessPalette()
	now := time.Date(2026, 12, 29, 12, 5, 4, 0, time.UTC)
	for _, style := range strings.Fields("standard analog digital dial flip stack corner ring fan sun lcd wander onedot pride") {
		f := &tessera.Face{Kind: "screen.clock", Style: style, Rise: "07:30", Set: "16:52"}
		tile := tessera.Placed{Face: f}
		draw := func(at time.Time) uint32 {
			clear(r.dst.Pix)
			if len(r.tessClock(r.dst.Rect.Inset(15), tile, p, p.card, at)) != 0 {
				t.Fatal("unexpected target", style)
			}
			return crc32.ChecksumIEEE(r.dst.Pix)
		}
		a := draw(now)
		if a == draw(now.Add(time.Minute)) {
			t.Fatal("missing minute change", style)
		}
		if a != draw(now.Add(11*time.Second)) {
			t.Fatal("seconds changed disabled face", style)
		}
		f.Seconds = true
		eligible := strings.Contains(" analog dial fan onedot pride stack lcd ", " "+style+" ")
		if (draw(now) != draw(now.Add(11*time.Second))) != eligible {
			t.Fatal("seconds eligibility", style)
		}
		if style == "sun" {
			f.Rise = ""
			unknown := draw(now)
			f.Set = "garbage"
			if unknown != draw(now) || unknown == a {
				t.Fatal("missing or invalid sun times")
			}
		}
	}
}

// Every minute in a day lights exactly the nearest preceding English
// five-minute phrase, plus the remaining minutes. In particular a minute
// "five" must not light the word for the fifth hour or vice versa.
func TestTesseraWordClockField(t *testing.T) {
	at := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	for m := 0; m < 1440; m++ {
		now := at.Add(time.Duration(m) * time.Minute)
		rows, extra := clockWordPairs(now)
		var lit []string
		for _, row := range rows {
			if len(row[0].text)+len(row[1].text) > 13 {
				t.Fatal("word row overflow", row)
			}
			for _, pair := range row {
				if pair.on {
					lit = append(lit, pair.text)
				}
			}
		}
		words := locale.SayTime(now.Add(-time.Duration(m%5)*time.Minute), "en")
		hour := words.Hour
		if hour == "noon" || hour == "midnight" {
			hour = "twelve o'clock"
		}
		want := strings.Join(strings.Fields(strings.ReplaceAll(words.Intro+" "+words.Lead()+" "+hour, "-", " ")), " ")
		if extra != m%5 || strings.Join(lit, " ") != want {
			t.Fatalf("%s: %v + %d, want %q + %d", now, lit, extra, want, m%5)
		}
	}
}

func TestTesseraWordClockLanguageAndSpace(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 640, 480)))
	p := r.tessPalette()
	now := time.Date(2026, 12, 29, 14, 37, 31, 0, time.UTC)
	defer storeScreenLang(screenLang())
	for _, lang := range []string{"", "en", "es", "de", "ca"} {
		storeScreenLang(lang)
		if r.tessWordField(image.Rect(0, 0, 148, 105), p, p.card, now) {
			t.Fatal("small tile used the letter field")
		}
		if r.tessWordField(r.dst.Rect, p, p.card, now) != (lang == "" || lang == "en") {
			t.Fatal("unexpected field language", lang)
		}
	}
	storeScreenLang("en")
	draw := func(at time.Time) uint32 {
		clear(r.dst.Pix)
		r.tessClock(r.dst.Rect.Inset(8), tessera.Placed{Face: &tessera.Face{Kind: "screen.clock", Style: "words"}}, p, p.card, at)
		return crc32.ChecksumIEEE(r.dst.Pix)
	}
	if draw(now) == draw(now.Add(time.Minute)) || draw(now) != draw(now.Add(12*time.Second)) {
		t.Fatal("residual minutes or seconds")
	}
}
