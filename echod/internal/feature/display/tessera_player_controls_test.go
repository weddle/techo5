//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"image/color"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func playerCardSetup(t *testing.T) (*Display, tessera.View) {
	t.Helper()
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	if err := config.Set().Dashboard().Mode(config.DashboardTessera); err != nil {
		t.Fatal(err)
	}
	l := tessOneControl("media_player.den", "playing", tessTrackFixture, `{}`, `{"dur":240,"pos":24,"artist":"Test","album":"Meridian"}`)
	tessera.Preview(l, 4, 3)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	v := tessera.Place(l, 4, 3)
	m := &mediaSheet{entity: l.Tiles[0].Entity, opened: &sheetOrigin{tile: 1, rev: l.Rev}, volume: -1, lists: dashboard.MediaLists{MusicAssistant: true, Target: "media_player.music", Speakers: []dashboard.Speaker{{Name: "Bedroom", Entity: "media_player.bedroom", Volume: .4}}}}
	return &Display{r: newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480))), dashMedia: m, poke: make(chan struct{}, 1)}, v
}

func playerZone(t *testing.T, d *Display, k int) mediaZone {
	t.Helper()
	for _, z := range d.r.mediaZones {
		if z.kind == k {
			return z
		}
	}
	t.Fatalf("missing player control %d", k)
	return mediaZone{}
}

func checkPlayerLayout(t *testing.T, r *renderer) {
	t.Helper()
	for i, z := range r.mediaZones {
		if !z.r.In(r.dst.Rect) || min(z.r.Dx(), z.r.Dy()) < tessMinKey {
			t.Fatalf("tiny or clipped target %v in %v", z, r.dst.Rect)
		}
		for _, other := range r.mediaZones[:i] {
			if z.r.Overlaps(other.r) {
				t.Fatalf("overlap %v %v", z, other)
			}
		}
	}
}

func TestTesseraPlayerDeck(t *testing.T) {
	d, v := playerCardSetup(t)
	m := v.Pages[0].Tiles[0].Media
	m.Controls = &tessera.PlayerControls{Scope: 45, Seek: true, Step: true, HasShuffle: true, Repeat: "one"}
	for _, sz := range placeSizes {
		d.r = newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		mv := d.mediaViewNow()
		mv.browsable = true
		d.r.tessPlayer(mv, v, 0, time.Time{})
		checkPlayerLayout(t, d.r)
		for _, k := range []int{mediaPartDone, mediaPartLibrary, mediaPartFolders, mediaPartOptions, mediaPartPlay, mediaPartPrev, mediaPartNext, mediaPartVolume, mediaPartSeek, mediaPartShuffle, mediaPartRepeat, mediaPartLouder, mediaPartQuieter} {
			z := playerZone(t, d, k)
			if z.player != d.dashMedia.opened || k >= mediaPartSeek && z.scope != 45 {
				t.Fatal("unscoped control", sz, k)
			}
		}
	}
	p := d.r.tessPalette()
	normal := playerGround(m, p)
	m.Tint = [2]color.RGBA{{R: 30, G: 40, B: 60, A: 255}, {R: 20, G: 30, B: 40, A: 255}}
	if tint := playerGround(m, p); tint == normal || colorContrast(tint, p.text) < 4.5 || colorContrast(tint, p.sub) < 3 {
		t.Fatal("tint contrast", normal, tint)
	}
}

func TestTesseraPlayerSeekAndKeys(t *testing.T) {
	d, v := playerCardSetup(t)
	c := &tessera.PlayerControls{Scope: 88, Seek: true, Step: true, HasShuffle: true, Repeat: "off"}
	v.Pages[0].Tiles[0].Media.Controls = c
	draw := func() { d.r.tessPlayer(d.mediaViewNow(), v, 0, time.Time{}) }
	draw()
	var keys []string
	value := 0
	old := playerControl
	defer func() { playerControl = old }()
	playerControl = func(i int, entity, rev string, scope uint64, key string, n int) bool {
		if i != 0 || rev != v.Rev || scope != c.Scope || entity != "media_player.den" {
			t.Fatal("wrong player")
		}
		keys = append(keys, key)
		value = n
		return true
	}
	bar := playerZone(t, d, mediaPartSeek).r
	x, y := bar.Min.X, bar.Min.Y+bar.Dy()/2
	target := bar.Max.X - 1
	d.tessHold(x, y)
	d.tessMove(target, y)
	if mv := d.mediaViewNow(); mv.seekTime != 240 || mv.seekScope != c.Scope || len(keys) != 0 {
		t.Fatal("seek did not preview locally")
	}
	draw()
	d.tessRelease(target, y)
	d.tessRelease(target, y)
	if len(keys) != 1 || keys[0] != "seek" || value != 240 {
		t.Fatal("one release", keys, value)
	}
	d.tessTap(x, y)
	if len(keys) != 2 || value != 0 {
		t.Fatal("tap at zero")
	}
	d.tessHold(x, y)
	d.tessMove(x, bar.Min.Y-2)
	d.tessRelease(target, y)
	d.tessTap(x-1, y)
	d.tessHold(x, y)
	c.Scope++
	draw()
	d.tessRelease(target, y)
	d.tessHold(x, y)
	d.dashMedia.opened = &sheetOrigin{tile: 1, rev: v.Rev}
	draw()
	d.tessRelease(target, y)
	if len(keys) != 2 {
		t.Fatal("off rail, stale track or new sheet was actionable", keys)
	}
	for _, tc := range []struct {
		k   int
		key string
	}{{mediaPartShuffle, "shuffle"}, {mediaPartRepeat, "repeat"}, {mediaPartLouder, "volume_up"}, {mediaPartQuieter, "volume_down"}} {
		z := playerZone(t, d, tc.k)
		mid := z.r.Min.Add(z.r.Max).Div(2)
		n := len(keys)
		d.tessHold(mid.X, mid.Y)
		d.tessRelease(target, y)
		if len(keys) != n {
			t.Fatal("dragged key activated a seek")
		}
		d.tessTap(mid.X, mid.Y)
		if len(keys) != n+1 || keys[n] != tc.key {
			t.Fatal(tc, keys)
		}
	}
}

func TestTesseraPlayerWithoutLibraryGrant(t *testing.T) {
	d, v := playerCardSetup(t)
	d.r.tessPlayer(d.mediaViewNow(), v, 0, time.Time{})
	for _, z := range d.r.mediaZones {
		if z.scope != 0 || z.kind == mediaPartFolders {
			t.Fatal("granted new media action without a manager")
		}
	}
	var sent []dashboard.Action
	oldSlide, oldButton := sliderTap, sheetTap
	defer func() { sliderTap, sheetTap = oldSlide, oldButton }()
	sliderTap = func(a dashboard.Action) { sent = append(sent, a) }
	sheetTap = sliderTap
	volume := playerZone(t, d, mediaPartVolume).r
	y := volume.Min.Y + volume.Dy()/2
	d.tessHold(volume.Min.X, y)
	d.tessMove(volume.Max.X-1, y)
	d.tessRelease(volume.Max.X-1, y)
	if len(sent) != 1 || sent[0].Entity != "media_player.den" || sent[0].Service != "media_player.volume_set" {
		t.Fatal("legacy volume", sent)
	}
	playerZone(t, d, mediaPartLibrary)
	tap := func(k int) { z := playerZone(t, d, k); p := z.r.Min.Add(z.r.Max).Div(2); d.tessTap(p.X, p.Y) }
	tap(mediaPartPlay)
	tap(mediaPartOptions)
	if !d.dashMedia.options || len(sent) != 2 || sent[1].Service != "media_player.media_play_pause" {
		t.Fatal("legacy transport or lists", sent)
	}
}

func TestTesseraPlayerUntimedRow(t *testing.T) {
	d, v := playerCardSetup(t)
	m := v.Pages[0].Tiles[0].Media
	at := time.Unix(100, 0)
	m.Duration, m.Position, m.UntimedSince = 0, -1, at
	for _, controls := range []*tessera.PlayerControls{nil, {Scope: 10, Step: true, Seek: true}, {Scope: 11, Source: "TV", Sources: []string{"TV", "Bluetooth"}}} {
		m.Controls = controls
		for _, sz := range placeSizes {
			d.r = newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
			d.r.tessPlayer(d.mediaViewNow(), v, 0, at)
			before := slices.Clone(d.r.mediaZones)
			var old []byte
			if sz == image.Pt(800, 480) {
				old = slices.Clone(d.r.dst.Pix)
			}
			d.r.tessPlayer(d.mediaViewNow(), v, 0, at.Add(3*time.Second))
			checkPlayerLayout(t, d.r)
			if !slices.Equal(before, d.r.mediaZones) {
				t.Fatal("status moved touch targets", sz)
			}
			if old != nil && bytes.Equal(old, d.r.dst.Pix) {
				t.Fatal("missing untimed status")
			}
			for _, z := range d.r.mediaZones {
				if z.kind == mediaPartSeek {
					t.Fatal("untimed player offered seek", sz)
				}
			}
		}
	}
}

func TestTesseraPlayerElapsedAndTotal(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 640, 40)))
	p := r.tessPalette()
	m := &tessera.Playback{Duration: 243}
	track := r.tessTimeline(r.dst.Bounds(), m, 37, p, p.card)
	left := image.Rect(0, 0, track.Min.X, 40)
	right := image.Rect(track.Max.X, 0, 640, 40)
	elapsed, total := pixels(r.dst, left), pixels(r.dst, right)
	clear(r.dst.Pix)
	r.tessTimeline(r.dst.Bounds(), m, 119, p, p.card)
	if bytes.Equal(elapsed, pixels(r.dst, left)) || !bytes.Equal(total, pixels(r.dst, right)) {
		t.Fatal("expected elapsed on the left and the fixed total on the right")
	}
	m.Duration = 485
	clear(r.dst.Pix)
	r.tessTimeline(r.dst.Bounds(), m, 119, p, p.card)
	if bytes.Equal(total, pixels(r.dst, right)) {
		t.Fatal("the total label did not follow a new duration")
	}
}

func TestTesseraPlayerMuteKey(t *testing.T) {
	d, v := playerCardSetup(t)
	m := v.Pages[0].Tiles[0].Media
	m.Controls = &tessera.PlayerControls{Scope: 9, Step: true, HasMute: true}
	draw := func() { d.r.tessPlayer(d.mediaViewNow(), v, 0, time.Time{}) }
	draw()
	var sent []int
	old, slide, tap := playerControl, sliderTap, sheetTap
	defer func() { playerControl, sliderTap, sheetTap = old, slide, tap }()
	sliderTap = func(a dashboard.Action) { t.Fatalf("mute touched the speaker group or normal controls: %s", a.Service) }
	sheetTap = sliderTap
	playerControl = func(i int, entity, rev string, scope uint64, key string, value int) bool {
		if i != 0 || entity != "media_player.den" || rev != v.Rev || scope != m.Controls.Scope || key != "mute" {
			t.Fatal("not the originating player and frame")
		}
		sent = append(sent, value)
		return true
	}
	button := playerZone(t, d, mediaPartMute)
	x, y := libMiddle(button)
	rail := playerZone(t, d, mediaPartVolume).r
	if rail.Min.X <= button.r.Max.X {
		t.Fatal("mute touches volume")
	}
	d.tessTap(button.r.Max.X, y)
	d.tessHold(x, y)
	d.tessMove(rail.Min.X, y)
	d.tessMove(x, y)
	d.tessRelease(x, y)
	d.tessHold(x, y)
	m.Controls.Scope++
	draw()
	d.tessRelease(x, y)
	d.tessHold(x, y)
	d.dashMedia.opened = &sheetOrigin{tile: 1, rev: v.Rev}
	draw()
	d.tessRelease(x, y)
	d.tessHold(x, y)
	if len(sent) != 0 {
		t.Fatal("edge, canceled drag, stale speaker or early action", sent)
	}
	d.tessRelease(x, y)
	d.tessRelease(x, y)
	before := slices.Clone(d.r.dst.Pix)
	m.Muted = true
	m.Controls.Scope++
	draw()
	if bytes.Equal(before, d.r.dst.Pix) || playerZone(t, d, mediaPartMute).r != button.r {
		t.Fatal("mute should change appearance and keep the same target")
	}
	d.tessTap(x, y)
	if !slices.Equal(sent, []int{1, 0}) {
		t.Fatal("mute or unmute", sent)
	}
}

func TestTesseraPlayerMuteLayouts(t *testing.T) {
	d, v := playerCardSetup(t)
	tile := &v.Pages[0].Tiles[0]
	c := &tessera.PlayerControls{Scope: 10, HasMute: true, HasShuffle: true, Seek: true, Repeat: "one"}
	tile.Media.Controls = c
	for _, sz := range placeSizes {
		d.r = newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		for _, level := range []float64{-1, .36} {
			for _, step := range []bool{false, true} {
				tile.Volume, c.Step = level, step
				d.r.tessPlayer(d.mediaViewNow(), v, 0, time.Time{})
				checkPlayerLayout(t, d.r)
				b := playerZone(t, d, mediaPartMute)
				if b.scope != c.Scope || min(b.r.Dx(), b.r.Dy()) < 32 {
					t.Fatal("mute target", sz, b)
				}
				if level >= 0 && playerZone(t, d, mediaPartVolume).r.Dx() < 48 {
					t.Fatal("mute squeezed the volume track", sz)
				}
			}
		}
	}
}
