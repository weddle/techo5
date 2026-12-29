//go:build !dot && !spot

package display

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"log/slog"
	"net/url"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/fastjpeg"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
	"github.com/HuskerMinion/techo5/echod/internal/lib/picscale"
)

// A player's cover on the Tessera page (#1013): a media player's tile bigger than one cell, on and with
// a picture of what it plays or stopped on, has the cover filling it behind its words, as Tessera's own
// screens draw a large media card. The picture is fetched with the device's Home Assistant token
// through Home Assistant's proxy for the player, as Now Playing fetches the cover of a player it
// follows, once for each picture (the tile's Cover mark says when it changed), and scaled once to the
// tile, as a camera's snapshot is (tessera_camera.go). Until it comes, and when there is none, the
// tile is drawn as any other.

const (
	tessCoverIdle  = time.Minute     // undrawn this long, and a cover is let go
	tessCoverRetry = 2 * time.Minute // after a cover that would not come
)

// tessCoverKey identifies a cached cover by player entity and tile size so two tiles of the same
// player at different sizes on one page each keep their own scaled copy instead of evicting each other.
type tessCoverKey struct {
	entity string
	size   image.Point
}

// tessCovers are the covers the Tessera page draws, by entity and tile size.
var tessCovers = &tessCoverSet{covers: map[tessCoverKey]*tessCover{}}

type tessCoverSet struct {
	mu     sync.Mutex
	covers map[tessCoverKey]*tessCover
	wake   func() // a cover came, to draw
}

type tessCover struct {
	tessPicture
	mark   string // the most recently requested cover
	failed time.Time
}

// fetchTessCover is a player's cover from Home Assistant's proxy for it; a variable for the tests.
var fetchTessCover = func(ctx context.Context, entity string) ([]byte, error) {
	return hass.Get().FetchURLContext(ctx, "/api/media_player_proxy/"+url.PathEscape(entity))
}

// A control-only card leaves its right edge free for a fader. The full
// player requests a separate square image. Honor explicit cover style
// even at one cell, and keep large legacy tiles with implicit artwork.
func tessCoverBig(t tessera.Placed) bool {
	if t.Media != nil && t.Media.Full {
		return false
	}
	return t.Display == "cover" || (t.Cols >= 2 || t.Rows >= 2) && len(t.Controls) == 0
}

// frame fetches a cover once for each mark and size. A newer mark
// takes precedence even if the player changes back while a load waits.
func (s *tessCoverSet) frame(entity, mark string, size image.Point) *image.RGBA {
	if mark == "" || !tessPictureFits(size) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	key := tessCoverKey{entity: entity, size: size}
	c := s.covers[key]
	if c == nil || !s.current(key, c, now) {
		c = &tessCover{tessPicture: newTessPicture(s.covers, size, func(c *tessCover) *tessPicture { return &c.tessPicture })}
		s.covers[key] = c
		// No later request is needed to let an idle cover go.
		c.timer = time.AfterFunc(tessCoverIdle, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			now := time.Now()
			if s.current(key, c, now) {
				c.timer.Reset(tessCoverIdle - now.Sub(c.drawn))
			}
		})
	}
	c.touch(now)
	if c.mark != mark {
		c.mark, c.img, c.failed = mark, nil, time.Time{}
	}
	if c.img == nil && !c.busy && now.Sub(c.failed) >= tessCoverRetry {
		c.busy = tessPictures.submit(c.ctx, func() { s.fetch(key, c) })
	}
	return c.img
}

// Called under mu. An old request may finish after eviction or expiry,
// even after the same player has returned at the same size.
func (s *tessCoverSet) current(key tessCoverKey, c *tessCover, now time.Time) bool {
	if s.covers[key] != c {
		return false
	}
	if c.expired(now, tessCoverIdle) {
		delete(s.covers, key)
		c.stop()
		return false
	}
	return true
}

func (s *tessCoverSet) fetch(key tessCoverKey, c *tessCover) {
	s.mu.Lock()
	now := time.Now()
	if !s.current(key, c, now) || c.hidden(now) {
		c.busy = false
		s.mu.Unlock()
		return
	}
	mark := c.mark // the latest request when a fetch slot is available
	s.mu.Unlock()

	img, err := s.load(c.ctx, key.entity, key.size)
	s.mu.Lock()
	now = time.Now()
	if !s.current(key, c, now) {
		s.mu.Unlock()
		return
	}
	c.busy = false
	visible := !c.hidden(now)
	if c.mark != mark {
		// Go to the back of the queue for the latest cover. Neither a
		// picture nor an error for the old mark belongs to this one.
		c.busy = visible && tessPictures.submit(c.ctx, func() { s.fetch(key, c) })
		s.mu.Unlock()
		return
	}
	if err != nil {
		c.failed = now
		s.mu.Unlock()
		slog.Debug("tessera cover", "entity", key.entity, "err", err)
		return
	}
	c.img = img
	wake := s.wake
	s.mu.Unlock()
	if visible && wake != nil {
		wake()
	}
}

var errCoverLarge = errors.New("a cover too large to show")

// load fetches entity's cover and scales it to fill size, cut at the edges.
func (s *tessCoverSet) load(parent context.Context, entity string, size image.Point) (*image.RGBA, error) {
	if !tessPictureFits(size) {
		return nil, errNoTile
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	var b []byte
	var err error
	robot := tesseraDomain(entity) == "image" || tesseraDomain(entity) == "camera"
	if robot {
		b, err = fetchTessStill(ctx, entity, size.X)
	} else {
		b, err = fetchTessCover(ctx, entity)
	}
	if err != nil {
		return nil, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > libPicMost/4 {
		return nil, errCoverLarge
	}
	// One at a time, with the cameras' snapshots.
	select {
	case tessDecoding <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-tessDecoding }()
	var src image.Image
	if format == "jpeg" {
		src, err = fastjpeg.DecodeAtLeast(b, size.X, size.Y)
	} else {
		src, _, err = image.Decode(bytes.NewReader(b))
	}
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rectangle{Max: size})
	if robot {
		// Keep the entire floor visible. The unused margins stay transparent.
		picscale.CatmullRom.Scale(dst, contain(src.Bounds(), dst.Rect), src, src.Bounds(), xdraw.Src)
	} else {
		picscale.CatmullRom.Scale(dst, dst.Rect, src, cover(src.Bounds(), dst.Rect), xdraw.Src)
	}
	return dst, nil
}

// tessCoverShade is how dark a cover is drawn under a tile's words, all over, before the foot is
// darkened more under the name (fadeFoot).
const tessCoverShade = 90

// Keep the small status line legible even against a white sleeve. The
// extra shade fades out below the heading, leaving the rest of the art
// at its usual brightness.
func (r *paint) shadeTessCover(b image.Rectangle) {
	washOver(r.dst, b, color.RGBA{A: tessCoverShade})
	fadeFoot(r.dst, b)
	head := b
	head.Max.Y = b.Min.Y + min(b.Dy()/2, r.s(62))
	if !tessBrightCover(r.dst, head) {
		return
	}
	const top = 112
	washOver(r.dst, head, color.RGBA{A: top})
	h := min(head.Dy(), b.Dy()/6)
	for i := range h {
		y := head.Max.Y + i
		washOver(r.dst, image.Rect(b.Min.X, y, b.Max.X, y+1), color.RGBA{A: uint8(top * (h - i) / (h + 1))})
	}
}

// A small highlight can hide a whole word. Look for a bright patch
// under the heading without shading already dark artwork a second time.
func tessBrightCover(img *image.RGBA, b image.Rectangle) bool {
	b = b.Intersect(img.Rect)
	for y := b.Min.Y; y < b.Max.Y; y += 3 {
		for x := b.Min.X; x < b.Max.X; x += 3 {
			i := img.PixOffset(x, y)
			if luma(img.Pix[i], img.Pix[i+1], img.Pix[i+2]) > 64 {
				return true
			}
		}
	}
	return false
}

// tessCoverTile draws t's cover filling b, darkened for the words drawn over it, and says the colors to
// draw them in: light words on the dark picture, whatever the page's colors. False while there is no
// cover to draw.
func (r *paint) tessCoverTile(b image.Rectangle, t tessera.Placed, pal dashPal) (dashPal, color.RGBA, bool) {
	if tesseraDomain(t.Entity) != "media_player" || t.Gone || !tessCoverBig(t) {
		return pal, pal.card, false
	}
	img := tessCovers.frame(t.Entity, t.Cover, b.Size())
	if img == nil {
		return pal, pal.card, false
	}
	xdraw.Draw(r.dst, b, img, image.Point{}, xdraw.Src)
	r.shadeTessCover(b)
	r.roundPicture(b, pal.rad, pal.bg)
	over := pal
	over.text, over.sub = color.RGBA{255, 255, 255, 255}, color.RGBA{0xdd, 0xdd, 0xdd, 255}
	return over, color.RGBA{0x20, 0x20, 0x20, 255}, true
}
