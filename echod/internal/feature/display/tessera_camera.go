//go:build !dot && !spot

package display

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	_ "image/jpeg" // camera snapshots
	"log/slog"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
	"github.com/HuskerMinion/techo5/echod/internal/feature/video"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
	"github.com/HuskerMinion/techo5/echod/internal/lib/picscale"
	"github.com/HuskerMinion/techo5/echod/internal/lib/safe"
)

// A camera on the Tessera page: a tile the layout shows the camera's picture on (display live) shows its
// latest snapshot, as Tessera's own screens do, fetched from Home Assistant with the device's token every
// few seconds (the layout's refresh, if it gives one) while the tile is drawn, and scaled once to the tile
// (filling it, or the whole picture with bars: fit contain), so a frame only copies it. A camera no frame
// has drawn for a while is let go. A tap on the tile puts the camera up on its own (tessTap).
//
// A camera the camera page plays live over RTSP (home.LiveRTSP: Live camera video on, and go2rtc's
// stream or the setup page's picture address for it) plays live in its tile too, decoded straight to
// the tile's size and shape at a few frames a second (video.OpenCameraRTSPFilling). Snapshots fill in
// until its first frame, and for a while after a stream that failed.

const (
	tessCamEvery = 3 * time.Second  // between one snapshot of a camera and the next, unless the layout says
	tessCamIdle  = 10 * time.Second // undrawn this long, and its snapshots stop
	tessCamRetry = 15 * time.Second // after a snapshot that would not come

	tessLiveDwell = time.Second      // let a swipe pass before starting a decoder
	tessLiveIdle  = 5 * time.Second  // a stream wakes the page on every frame
	tessLiveStart = 20 * time.Second // the most a live picture's first frame may take
	tessLiveStall = 10 * time.Second // the most a live picture may go without a frame once started
	tessLiveRetry = time.Minute      // after a live picture that failed, snapshots this long
)

// Each live tile needs a decoder. Only a stream failure needs a long
// retry. A busy slot may become available as soon as a page changes.
var tessLiveSlots = make(chan struct{}, 2)

// Independent outputs let two tiles use the same source at different
// sizes or fits, even when rounding a grid accounts for just one pixel.
type tessCamKey struct {
	entity string
	size   image.Point
	whole  bool
}

var tessCams = &tessCamSet{cams: map[tessCamKey]*tessCam{}}

type tessCamSet struct {
	mu   sync.Mutex
	cams map[tessCamKey]*tessCam
	wake func() // a new snapshot to draw
}

type tessCam struct {
	tessPicture
	every      time.Duration // the layout's refresh
	last       time.Time     // last snapshot attempt completed
	liveAt     time.Time     // when to try a live decoder, if available
	liveFailed time.Time     // last stream failure
}

// fetchTessCam is a camera's snapshot from Home Assistant, about width wide; a variable for the tests.
var fetchTessCam = func(ctx context.Context, entity string, width int) ([]byte, error) {
	return hass.Get().FetchCamera(ctx, entity, width)
}

var tessImageEntity = regexp.MustCompile("^(image|camera)\\.[a-z0-9_]+$")

// Only the existing Home Assistant still proxies, never an address from the
// layout, live camera stream, manufacturer query or manager callback.
var fetchTessStill = func(ctx context.Context, entity string, width int) ([]byte, error) {
	if !tessImageEntity.MatchString(entity) {
		return nil, errors.New("invalid picture entity")
	}
	if strings.HasPrefix(entity, "camera.") {
		return fetchTessCam(ctx, entity, width)
	}
	return hass.Get().FetchURLContext(ctx, "/api/image_proxy/"+entity)
}

// tessLive is a camera's live picture being decoded, a frame at a time (video.Camera).
type tessLive interface {
	Next(wait time.Duration) (*image.RGBA, error)
	Close()
}

// tessLiveAddr is where a camera's live picture is read from, and openTessLive starts one filling w×h;
// variables for the tests.
var (
	tessLiveAddr = home.LiveRTSP
	openTessLive = func(ctx context.Context, addr, user, pass string, w, h int, whole bool) (tessLive, error) {
		if whole {
			return video.OpenCameraRTSPFitting(ctx, addr, user, pass, w, h)
		}
		return video.OpenCameraRTSPFilling(ctx, addr, user, pass, w, h)
	}
)

// frame returns the latest picture at the requested size, or nil until
// the first one comes. A tile drawn again after expiry starts afresh.
func (s *tessCamSet) frame(entity string, size image.Point, whole bool, every time.Duration) *image.RGBA {
	if !tessPictureFits(size) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := tessCamKey{entity, size, whole}
	now := time.Now()
	c := s.cams[key]
	if c == nil || !s.current(key, c, now) {
		if !tessImageEntity.MatchString(entity) {
			return nil
		}
		c = &tessCam{tessPicture: newTessPicture(s.cams, size, func(c *tessCam) *tessPicture { return &c.tessPicture })}
		s.cams[key] = c
	}
	resume := !c.refreshing(now)
	c.touch(now)
	if every <= 0 {
		every = tessCamEvery
	}
	if c.every != every || resume {
		c.every = every
		s.schedule(key, c, now)
	}
	return c.img
}

// The same key can be drawn again while a cancelled fetch or decoder
// is still finishing. A late result must never update its replacement.
// Called under mu, like schedule.
func (s *tessCamSet) current(key tessCamKey, c *tessCam, now time.Time) bool {
	if s.cams[key] != c {
		return false
	}
	if c.expired(now, tessCamIdle) {
		delete(s.cams, key)
		c.stop()
		return false
	}
	return true
}

// The screen can go dark without composing a replacement frame. A tile
// waiting for a live slot must not take it as soon as another idle camera
// releases it. The first load can still finish on a slow page.
func (c *tessCam) refreshing(now time.Time) bool {
	if !c.liveAt.IsZero() && now.Sub(c.drawn) >= tessLiveIdle {
		return false
	}
	n := tessPictureFrames.Load()
	return n == c.frame || n == c.frame+1 && now.Sub(c.drawn) < tessPictureGrace
}

// A single timer follows the earlier of refresh and idle expiry. It also
// retires a camera waiting for a fetch slot or a stalled live decoder.
func (s *tessCamSet) schedule(key tessCamKey, c *tessCam, now time.Time) {
	wait := tessCamIdle - now.Sub(c.drawn)
	refresh := !c.busy && c.refreshing(now)
	if refresh && !c.liveAt.IsZero() {
		if !now.Before(c.liveAt) {
			if s.startLive(key, c) {
				c.busy, c.liveAt = true, time.Time{}
			} else {
				c.liveAt = now.Add(tessLiveDwell)
			}
		}
		if !c.liveAt.IsZero() {
			wait = min(wait, c.liveAt.Sub(now))
		}
	}
	if refresh && !c.busy {
		every := c.every
		if c.img == nil && !c.last.IsZero() {
			every = tessCamRetry
		}
		if due := every - now.Sub(c.last); due > 0 {
			wait = min(wait, due)
		} else {
			c.busy = tessPictures.submit(c.ctx, func() { s.fetch(key, c) })
			if !c.busy {
				wait = min(wait, time.Second)
			}
		}
	}
	if c.timer != nil {
		c.timer.Reset(wait)
		return
	}
	c.timer = time.AfterFunc(wait, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		now := time.Now()
		if s.current(key, c, now) {
			s.schedule(key, c, now)
		}
	})
}

func (s *tessCamSet) fetch(key tessCamKey, c *tessCam) {
	s.mu.Lock()
	now := time.Now()
	if !s.current(key, c, now) || c.hidden(now) {
		c.busy = false
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	shot, err := s.snapshot(c.ctx, key.entity, key.size, key.whole)
	if err != nil {
		slog.Debug("tessera camera: no snapshot", "entity", key.entity, "err", err)
	}
	var live bool
	if err == nil && home.CameraEntity(key.entity) {
		_, _, _, live = tessLiveAddr(key.entity)
	}
	s.mu.Lock()
	now = time.Now()
	if !s.current(key, c, now) {
		s.mu.Unlock()
		return
	}
	// A failed refresh clears a previously visible picture.
	changed := shot != nil || c.img != nil
	c.img, c.last = shot, now
	c.busy, c.liveAt = false, time.Time{}
	if live && now.Sub(c.liveFailed) >= tessLiveRetry {
		c.liveAt = now.Add(tessLiveDwell)
	}
	visible := !c.hidden(now)
	s.schedule(key, c, now)
	wake := s.wake
	s.mu.Unlock()
	if changed && visible && wake != nil {
		wake()
	}
}

// The still is available while the stream starts. Keep the live decoder
// outside the snapshot queue for the whole of its lifetime.
func (s *tessCamSet) startLive(key tessCamKey, c *tessCam) bool {
	select {
	case tessLiveSlots <- struct{}{}:
	default:
		return false
	}
	safe.Go("tessera live camera", func() {
		defer func() { <-tessLiveSlots }()
		// Resolve again at startup. Never cache an address or login in a tile.
		var err error
		if a, u, p, ok := tessLiveAddr(key.entity); ok && c.ctx.Err() == nil && c.peer == tessPicturePeer() {
			err = s.live(key, c, a, u, p)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		now := time.Now()
		if !s.current(key, c, now) {
			return
		}
		c.busy = false
		if err != nil {
			c.liveFailed = now
			slog.Info("tessera camera: live picture stopped, snapshots for now", "entity", key.entity, "err", err)
		}
		s.schedule(key, c, now)
	})
	return true
}

// live plays a camera while its tile is drawn. Recheck the route off
// the drawing path before publishing each picture, including the first.
func (s *tessCamSet) live(key tessCamKey, c *tessCam, addr, user, pass string) error {
	size := key.size
	// Decode an odd dimension one pixel over and leave the extra edge off.
	cam, err := openTessLive(c.ctx, addr, user, pass, (size.X+1)&^1, (size.Y+1)&^1, key.whole)
	if err != nil {
		return err
	}
	defer cam.Close()
	defer s.liveFrame(key, c, nil)
	for wait := tessLiveStart; ; wait = tessLiveStall {
		f, err := cam.Next(wait)
		if err != nil {
			return err
		}
		if c.ctx.Err() != nil {
			return nil
		}
		a, u, p, ok := tessLiveAddr(key.entity)
		if !ok || a != addr || u != user || p != pass {
			return nil
		}
		// The decoder reads over its buffer before the page may be done drawing it.
		shot := image.NewRGBA(image.Rectangle{Max: size})
		for y := range size.Y {
			copy(shot.Pix[y*shot.Stride:y*shot.Stride+size.X*4], f.Pix[y*f.Stride:])
		}
		if !s.liveFrame(key, c, shot) {
			return nil
		}
	}
}

func (s *tessCamSet) liveFrame(key tessCamKey, c *tessCam, shot *image.RGBA) bool {
	s.mu.Lock()
	now := time.Now()
	if !s.current(key, c, now) {
		s.mu.Unlock()
		return false
	}
	if c.hidden(now) || now.Sub(c.drawn) >= tessLiveIdle {
		delete(s.cams, key)
		c.stop()
		s.mu.Unlock()
		return false
	}
	c.img = shot
	if shot == nil {
		c.last = time.Time{} // stream ended, request a new still immediately
	}
	wake := s.wake
	s.mu.Unlock()
	if wake != nil {
		wake()
	}
	return true
}

// snapshot is entity's picture now, cut to the tile's shape and scaled to it, or the whole of it scaled
// into the tile with black bars.
func (s *tessCamSet) snapshot(parent context.Context, entity string, size image.Point, whole bool) (*image.RGBA, error) {
	if !tessPictureFits(size) {
		return nil, errNoTile
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	b, err := fetchTessStill(ctx, entity, size.X)
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > libPicMost/4 {
		return nil, errCoverLarge
	}
	// One at a time, as the camera grid's: a camera's picture can be 4K, tens of megabytes decoded.
	select {
	case tessDecoding <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-tessDecoding }()
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rectangle{Max: size})
	if whole {
		fillCanvas(dst, color.RGBA{0, 0, 0, 255})
		picscale.CatmullRom.Scale(dst, contain(src.Bounds(), dst.Rect), src, src.Bounds(), xdraw.Src)
		return dst, nil
	}
	picscale.CatmullRom.Scale(dst, dst.Rect, src, cover(src.Bounds(), dst.Rect), xdraw.Src)
	return dst, nil
}

var errNoTile = errors.New("the tile has no size yet")

// contain is the part of dst that src, scaled to fit inside it with its shape kept, fills, in its middle.
func contain(src, dst image.Rectangle) image.Rectangle {
	w, h := dst.Dx(), src.Dy()*dst.Dx()/max(src.Dx(), 1)
	if h > dst.Dy() {
		w, h = src.Dx()*dst.Dy()/max(src.Dy(), 1), dst.Dy()
	}
	x, y := dst.Min.X+(dst.Dx()-w)/2, dst.Min.Y+(dst.Dy()-h)/2
	return image.Rect(x, y, x+w, y+h)
}

// roundPicture rounds the corners of a picture that fills b, as the tiles beside it are rounded: what lies
// outside the curve goes back to the page's ground.
func (r *paint) roundPicture(b image.Rectangle, rad float64, ground color.RGBA) {
	x0, y0, x1, y1 := rectF(b)
	corner := min(int(math.Ceil(rad))+1, b.Dx()/2, b.Dy()/2)
	for _, ys := range [2][2]int{{b.Min.Y, b.Min.Y + corner}, {b.Max.Y - corner, b.Max.Y}} {
		for y := ys[0]; y < ys[1]; y++ {
			for _, xs := range [2][2]int{{b.Min.X, b.Min.X + corner}, {b.Max.X - corner, b.Max.X}} {
				for x := xs[0]; x < xs[1]; x++ {
					if out := 1 - clamp01(0.5-rrDist(float64(x)+0.5, float64(y)+0.5, x0, y0, x1, y1, rad)); out > 0 {
						r.blendAt(x, y, ground, out)
					}
				}
			}
		}
	}
}

// How a camera's picture is darkened under its name, as Tessera's app prepares it for its own screens
// (tile_art.py): from clear to fadeDepth of black over the bottom fadeShare of the tile.
const (
	fadeShare = 0.42
	fadeDepth = 150
)

// fadeFoot darkens the bottom of the picture in b for the name written on it.
func fadeFoot(dst *image.RGBA, b image.Rectangle) {
	h := max(1, int(math.Round(float64(b.Dy())*fadeShare)))
	for i := range h {
		a := uint8((i + 1) * fadeDepth / h)
		y := b.Max.Y - h + i
		washOver(dst, image.Rect(b.Min.X, y, b.Max.X, y+1), color.RGBA{0, 0, 0, a})
	}
}

// tessDecoding lets one Tessera snapshot at a time be decoded and scaled.
var tessDecoding = make(chan struct{}, 1)
