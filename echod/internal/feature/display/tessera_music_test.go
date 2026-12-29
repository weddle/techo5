//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

const tessTrackFixture = `{"media_title":"One · Two","supported_features":53,"volume_level":0.3}`

func TestTesseraPlayerCoverFallback(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	p := r.tessPalette()
	// The note uses the accent. Ignore the player badge and the right fader.
	note := func(box image.Rectangle) bool {
		for y := box.Min.Y + 90; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Min.X+box.Dx()*3/4; x++ {
				if r.dst.RGBAAt(x, y) == p.accent {
					return true
				}
			}
		}
		return false
	}
	for _, tc := range []struct {
		options                string
		width, height, sliders int
	}{
		{`{"display":"cover","size":"square","controls":"volume"}`, 618, 478, 1},
		{`{"display":"cover","size":"3x2"}`, 924, 478, 0},
		{`{"display":"cover","size":"tall"}`, 189, 432, 0},
	} {
		l := tessOneControl("media_player.den", "playing", tessTrackFixture, tc.options, `{"artist":"Three"}`)
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		box := image.Rect(0, 0, tc.width, tc.height)
		clear(r.dst.Pix)
		zones := r.tessTile(box, tile, p, dashAdjusting{}, time.Time{})
		if !note(box) || len(zones) != tc.sliders {
			t.Fatalf("%s missing placeholder or unexpected controls", tc.options)
		}
		clear(r.dst.Pix)
		covered, ok := r.tessMediaTile(box, tile, p, p.card, dashAdjusting{}, time.Time{}, true)
		if !ok || note(box) || !reflect.DeepEqual(covered, zones) {
			t.Fatalf("%s cover overlay obscures art or changes controls", tc.options)
		}
		clear(r.dst.Pix)
		tile.Media.Title = ""
		r.tessTile(box, tile, p, dashAdjusting{}, time.Time{})
		if note(box) {
			t.Fatalf("%s placeholder without a track", tc.options)
		}
	}
}

func TestTesseraPlayerFullCover(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	layout := func(options string) *tessera.Layout {
		return tessOneControl("media_player.den", "playing", tessTrackFixture, options, `{"artist":"Three"}`)
	}
	full := layout(`{"size":"full"}`)
	cover := layout(`{"size":"full","display":"cover"}`)
	standard := layout(`{"size":"full","display":"standard"}`)
	for _, size := range []image.Point{{764, 411}, {1248, 723}, {560, 944}} {
		box := image.Rectangle{Max: size}
		r := newRenderer(image.NewRGBA(box))
		draw := func(l *tessera.Layout) []dashTile {
			tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
			clear(r.dst.Pix)
			return r.tessTile(box, tile, r.tessPalette(), dashAdjusting{}, time.Time{})
		}
		want := draw(full)
		pixels := bytes.Clone(r.dst.Pix)
		for _, l := range []*tessera.Layout{cover, standard} {
			if got := draw(l); len(got) != 4 || !reflect.DeepEqual(got, want) || !bytes.Equal(r.dst.Pix, pixels) {
				t.Fatalf("%v %s lost the full player or its controls", size, l.Tiles[0].O)
			}
		}
	}

	tessera.Preview(cover, 4, 3)
	route := tessRoute
	tessRoute = func(string) string { return "media_player.music" }
	t.Cleanup(func() { tessera.Preview(nil, 0, 0); tessRoute = route })
	calls := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	v, _ := tessera.Current()
	r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
	zones, _ := r.dash()
	var play, volume image.Rectangle
	for _, z := range zones {
		if z.ctl == "play" {
			play = z.r
		} else if z.ctl == "slider" && !z.tessVertical {
			volume = z.r
		}
	}
	if play.Empty() || volume.Empty() {
		t.Fatal("missing transport or horizontal volume")
	}
	mid := volume.Min.Add(volume.Max).Div(2)
	d.tessHold(mid.X, mid.Y)
	d.tessMove(volume.Min.X, mid.Y)
	d.tessRelease(volume.Min.X, mid.Y)
	key := play.Min.Add(play.Max).Div(2)
	d.tessTap(key.X, key.Y)
	got := waitCalls(t, calls, 2)
	if len(got) != 2 || got[0].Service != "media_player.volume_set" || got[0].Data["entity_id"] != "media_player.den" ||
		got[0].Templates["volume_level"] != "{{ 0 }}" || got[1].Service != "media_player.media_play_pause" || got[1].Data["entity_id"] != "media_player.music" {
		t.Fatalf("player actions %+v", got)
	}
	d.tessHold(mid.X, mid.Y)
	d.tessMove(volume.Max.X-1, mid.Y)
	cover.Tiles[0].State = "standby"
	tessera.Preview(cover, 4, 3)
	d.tessRelease(volume.Max.X-1, mid.Y)
	if len(calls()) != 2 || tessera.MediaKeys(0, "media_player.den", "play") {
		t.Fatal("stale controls survived standby")
	}
}

func TestTesseraPlayerFaderLabel(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	p := r.tessPalette()
	for _, size := range []image.Point{{35, 160}, {98, 448}, {128, 108}} {
		at := image.Rectangle{Max: size}.Add(image.Pt(8, 8))
		for _, muted := range []bool{false, true} {
			for _, level := range []float64{0, .49, .5, 1} {
				tile := tessera.Placed{Entity: "media_player.den", Volume: level, Media: &tessera.Playback{Muted: muted}}
				clear(r.dst.Pix)
				z := r.tessVolume(at, tile, p, p.card, dashAdjusting{}, true)
				if z.r != at || z.tessTrack != at || !z.tessVertical || z.ctl != "slider" || z.adjust.Kind != "volume" || z.adjust.Value != level*100 {
					t.Fatal("label changed the fader", z)
				}
				// At rest the legend sits on the larger side of the fill
				// boundary, clear of the handle, even at zero and full.
				ground := lerp(p.card, p.accent, .2)
				if level >= .5 {
					ground = p.accent
					if muted {
						ground = p.sub
					}
				}
				ink := 0
				for y := at.Min.Y; y < at.Max.Y; y++ {
					for x := at.Min.X; x < at.Max.X; x++ {
						c := r.dst.RGBAAt(x, y)
						if c == rgb(0) || c == rgb(0xffffff) {
							if colorContrast(c, ground) < 4.5 {
								t.Fatalf("weak contrast at %v volume %.2f", size, level)
							}
							ink++
						}
					}
				}
				if ink < 4 {
					t.Fatalf("no speaker at %v volume %.2f", size, level)
				}
			}
		}
	}
}

func TestTesseraPlayerLayouts(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, options := range []string{`{"controls":"volume_playback","size":"square"}`, `{"size":"full"}`, `{"controls":"playback","size":"tall"}`, `{"display":"cover","size":"single"}`} {
		l := tessOneControl("media_player.den", "playing", tessTrackFixture, options, `{"artist":"Three","dur":180,"pos":6}`)
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		if tessCoverBig(tile) != (tile.Display == "cover") {
			t.Errorf("wrong artwork policy %s", options)
		}
		for _, sz := range []image.Point{{104, 162}, {120, 215}, {130, 128}, {169, 152}, {189, 280}, {315, 320}, {610, 457}, {340, 981}, {1120, 210}, {1248, 721}} {
			box := image.Rectangle{Min: image.Pt(5, 5), Max: sz.Add(image.Pt(5, 5))}
			r := newRenderer(image.NewRGBA(box.Inset(-5)))
			zone := r.tessTile(box, tile, r.tessPalette(), dashAdjusting{}, time.Time{})
			for i, z := range zone {
				if !z.r.In(box) || min(z.r.Dx(), z.r.Dy()) < tessMinKey {
					t.Errorf("%s %v bad target %q %v", options, sz, z.ctl, z.r)
				}
				for _, other := range zone[:i] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%s %v overlapping targets %v and %v", options, sz, z.r, other.r)
					}
				}
			}
		}
	}
}

func TestTesseraPlayerBodyBetweenControls(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, tap := range []string{"auto", "detail", "toggle", "none"} {
		l := tessOneControl("media_player.den", "playing", tessTrackFixture,
			`{"controls":"volume_playback","size":"square","tap":"`+tap+`"}`, `{}`)
		v := tessera.Place(l, 4, 3)
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
		d := &Display{r: r}
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
		zones, _ := r.dash()
		var body image.Rectangle
		for _, z := range zones {
			if z.r.Dx()*z.r.Dy() > body.Dx()*body.Dy() {
				body = z.r
			}
		}
		at := body.Min.Add(body.Max).Div(2)
		key := d.tileAt(at.X, at.Y)
		want := tap == "auto" || tap == "detail"
		if key == nil || key.ctl != "" || key.adjust != nil || (key.tess > 0) != want {
			t.Errorf("tap %s at %v: got %+v", tap, at, key)
		}
	}
}

func TestTesseraPlayerVolumeDoesNotChangeTrack(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	l := tessOneControl("media_player.den", "playing", tessTrackFixture, `{"controls":"volume_playback","size":"square"}`, `{}`)
	tessera.Preview(l, 4, 3)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	calls := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	v, _ := tessera.Current()
	r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
	zones, _ := r.dash()
	for _, z := range zones {
		if z.ctl != "slider" || !z.tessVertical {
			continue
		}
		mid := z.r.Min.Add(z.r.Max).Div(2)
		d.tessHold(mid.X, mid.Y)
		d.tessMove(mid.X, z.r.Min.Y)
		if d.dashAdjust.kind != "volume" || d.dashAdjust.value != 100 || len(calls()) != 0 {
			t.Fatal("wrong preview")
		}
		d.tessRelease(mid.X, z.r.Max.Y-1)
		got := calls()
		if len(got) != 1 || got[0].Service != "media_player.volume_set" || got[0].Templates["volume_level"] != "{{ 0 }}" {
			t.Fatalf("volume release %+v", got)
		}
		return
	}
	t.Fatal("no volume track")
}

func TestTesseraCompactPlaybackByline(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, width := range []int{240, 320, 360} {
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, width, 240)))
		l := tessOneControl("media_player.den", "playing", tessTrackFixture,
			`{"controls":"playback","size":"full"}`, `{"artist":"Three"}`)
		v := tessera.Place(l, max(2, width/120), 2)
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
		first := bytes.Clone(r.dst.Pix)
		keys, _ := r.dash()
		v.Pages[0].Tiles[0].Media.Artist = "Four"
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
		if bytes.Equal(first, r.dst.Pix) {
			t.Errorf("%dpx: no artist below the title", width)
		}
		if next, _ := r.dash(); !reflect.DeepEqual(keys, next) {
			t.Errorf("%dpx: artist changed playback controls", width)
		}
	}
}

func TestTesseraCompactFaderReading(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	at := image.Rect(0, 0, 74, 187)
	r := newRenderer(image.NewRGBA(at))
	p := r.tessPalette()
	for _, h := range []int{0, at.Dy() / 2, at.Dy()} {
		draw := func(value string) []byte {
			clear(r.dst.Pix)
			r.tessFaderLabel(at, h, "volume-high", value, p.card, p.accent)
			return bytes.Clone(r.dst.Pix)
		}
		if bytes.Equal(draw("50%"), draw("")) {
			t.Errorf("missing percentage at fill height %d", h)
		}
	}
}

func TestTesseraCompactCoverPlaceholder(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 240, 320)))
	l := tessOneControl("media_player.den", "playing", tessTrackFixture,
		`{"display":"cover","size":"square","controls":"volume"}`, `{"artist":"Three"}`)
	v := tessera.Place(l, 2, 2)
	tile := v.Pages[0].Tiles[0]
	p := r.tessPalette()
	foot, _ := r.tessFooter(v, 0, p, nil)
	box := r.tessGrid(v.Columns, v.Rows, foot).box(0, 0, tile.Cols, tile.Rows)
	cell := r.tessPaint(r.tessScale(box))
	draw := func(covered bool) []byte {
		clear(r.dst.Pix)
		keys, ok := cell.tessMediaTile(box, tile, p, p.card, dashAdjusting{}, time.Time{}, covered)
		if !ok || len(keys) != 1 || keys[0].ctl != "slider" {
			t.Fatal("lost volume control")
		}
		return bytes.Clone(r.dst.Pix)
	}
	if bytes.Equal(draw(false), draw(true)) {
		t.Error("missing placeholder above short track labels")
	}
	tile.Media.Album = "A long album title that needs the space for wrapping"
	if !bytes.Equal(draw(false), draw(true)) {
		t.Error("placeholder displaced wrapped metadata")
	}
}

func TestTesseraPlaybackCaption(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, tc := range []struct {
		width, height, cols, rows int
		size                      string
	}{
		{1280, 800, 4, 3, "wide"}, {1024, 600, 5, 3, "wide"}, {800, 480, 4, 2, "wide"},
		{1280, 800, 4, 3, "3x1"}, {1280, 800, 4, 3, "full"},
	} {
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, tc.width, tc.height)))
		l := tessOneControl("media_player.den", "playing", `{"media_title":"Still Water","volume_level":0.43,"supported_features":53}`,
			`{"size":"`+tc.size+`","controls":"playback"}`, `{"artist":"Silver Coast"}`)
		v := tessera.Place(l, tc.cols, tc.rows)
		tile := &v.Pages[0].Tiles[0]
		draw := func() ([]byte, []dashTile) {
			r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
			keys, _ := r.dash()
			return bytes.Clone(r.dst.Pix), keys
		}
		first, keys := draw()
		for _, level := range []float64{0, 1, -1} {
			tile.Volume = level
			next, other := draw()
			if bytes.Equal(first, next) {
				t.Errorf("%dpx %s: unchanged playback caption for volume %v", tc.width, tc.size, level)
			}
			if !reflect.DeepEqual(keys, other) {
				t.Errorf("%dpx %s: volume changed playback targets", tc.width, tc.size)
			}
		}
		tile.Volume = .43
		tile.Media.Artist = "Other"
		tile.Value = tile.Media.Title + " · " + tile.Media.Artist
		if other, _ := draw(); bytes.Equal(first, other) {
			t.Errorf("%dpx %s: missing artist", tc.width, tc.size)
		}
	}
}

func TestTesseraPlaybackCaptionOverride(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	for _, sub := range []string{"none", "text:Keep this", "attr:source"} {
		l := tessOneControl("media_player.den", "playing", tessTrackFixture, `{"size":"wide","controls":"playback","sub":"`+sub+`"}`, `{"s":"Source","artist":"Guest"}`)
		v := tessera.Place(l, 4, 3)
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
		first := bytes.Clone(r.dst.Pix)
		v.Pages[0].Tiles[0].Volume = 1
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
		if !bytes.Equal(first, r.dst.Pix) {
			t.Errorf("%s: volume overrode chosen subtitle", sub)
		}
	}
}

func TestTesseraPlaybackCaptionFit(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	f := r.textFacePx(false, 18)
	l := tessOneControl("media_player.den", "playing", tessTrackFixture, `{"size":"wide","controls":"playback"}`, `{"artist":"Three"}`)
	l.Begin.Numbers, l.Begin.PercentSpace = []byte(`"space"`), []byte("true")
	tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
	caption := func(w, rows int) []string {
		lines := r.tessLabelLines(f, tile.Value, w, rows, false, 0)
		return r.tessPlaybackCaption(tile, f, w, rows, lines)
	}
	width := r.width(f, "One · Two · 30 %")
	if got := caption(width, 2); !reflect.DeepEqual(got, []string{"One · Two · 30 %", "Three"}) {
		t.Errorf("spaced percent and artist: %q", got)
	}
	one := r.width(f, tile.Value)
	if got := caption(one, 1); !reflect.DeepEqual(got, []string{tile.Value}) {
		t.Errorf("volume displaced track on a short row: %q", got)
	}
	tile.Media.Muted = true
	muted := tr("ui_muted") + " · 30 %"
	if got := caption(max(width, r.width(f, muted)), 3); !reflect.DeepEqual(got, []string{"One · Two", "Three", muted}) {
		t.Errorf("mute split the artist: %q", got)
	}
	if got := caption(500, 2); !reflect.DeepEqual(got, []string{"One · Two · " + muted, "Three"}) {
		t.Errorf("mute lost saved volume: %q", got)
	}
}
