//go:build !dot && !spot

package display

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func tessPictureJPEG(t *testing.T, red uint8) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 8, 4))
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i], im.Pix[i+3] = red, 255
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, im, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// An odd grid can give two columns differing by just one pixel. Changing
// which tile is drawn while a fetch is pending must not restart that fetch.
func TestTesseraPictureSizes(t *testing.T) {
	for _, entity := range []string{"camera.test", "image.test"} {
		t.Run(entity, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				jpg := tessPictureJPEG(t, 220)
				old, addr := fetchTessStill, tessLiveAddr
				defer func() { fetchTessStill, tessLiveAddr = old, addr }()
				tessLiveAddr = func(e string) (string, string, string, bool) {
					if e != "camera.test" {
						t.Errorf("looked for live video for %q", e)
					}
					return "", "", "", false
				}
				var calls atomic.Int32
				fetchTessStill = func(_ context.Context, e string, w int) ([]byte, error) {
					if e != entity || w != 104 && w != 105 {
						t.Errorf("unexpected request for %s at width %d", e, w)
					}
					calls.Add(1)
					time.Sleep(200 * time.Millisecond)
					return jpg, nil
				}
				set := &tessCamSet{cams: map[tessCamKey]*tessCam{}}
				draw := func(i int) *image.RGBA {
					size := image.Pt(104+i%2, 70)
					got := set.frame(entity, size, false, 5*time.Second)
					if got != nil && (got.Rect.Size() != size || got.RGBAAt(10, 10).R < 200) {
						t.Fatalf("wrong picture for %v", size)
					}
					return got
				}
				draw(0)
				synctest.Wait()
				synctest.Sleep(100 * time.Millisecond)
				draw(1)
				synctest.Wait()
				missing := 0
				for i := range 59 {
					synctest.Sleep(200 * time.Millisecond)
					synctest.Wait()
					if draw(i) == nil {
						missing++
					}
				}
				synctest.Sleep(101 * time.Millisecond)
				synctest.Wait()
				if draw(0) == nil || draw(1) == nil || missing != 0 || calls.Load() != 6 {
					t.Errorf("two sizes at 5s cadence made %d requests and missed %d draws, want six requests and no misses", calls.Load(), missing)
				}
				synctest.Sleep(45 * time.Second)
				synctest.Wait()
				if len(set.cams) != 0 {
					t.Error("retained expired pictures")
				}
			})
		})
	}
}

func TestTesseraPictureReturn(t *testing.T) {
	for _, mode := range []string{"long_refresh", "late_response"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				old, fresh := tessPictureJPEG(t, 0), tessPictureJPEG(t, 220)
				first := make(chan struct{})
				var requests, wakes atomic.Int32
				save := fetchTessStill
				defer func() { fetchTessStill = save }()
				fetchTessStill = func(context.Context, string, int) ([]byte, error) {
					if requests.Add(1) == 1 {
						if mode == "late_response" {
							<-first // answer late, even after cancellation
						}
						return old, nil
					}
					return fresh, nil
				}
				set := &tessCamSet{cams: map[tessCamKey]*tessCam{}, wake: func() { wakes.Add(1) }}
				draw := func() *image.RGBA {
					return set.frame("image.test", image.Pt(12, 10), false, 30*time.Second)
				}
				draw()
				synctest.Wait()
				synctest.Sleep(tessCamIdle + time.Second)
				synctest.Wait()
				if draw() != nil {
					t.Error("returned a picture from before the absence")
				}
				synctest.Wait()
				before := wakes.Load()
				close(first)
				synctest.Wait()
				if got := draw(); got == nil || got.RGBAAt(5, 5).R < 200 || requests.Load() != 2 || wakes.Load() != before {
					t.Errorf("fresh picture missing or overwritten, requests %d, wakes %d then %d", requests.Load(), before, wakes.Load())
				}
				synctest.Sleep(45 * time.Second)
				synctest.Wait()
			})
		})
	}
}

// A still on a permanently visible tile must not survive a failed refresh.
// Recovery uses the normal retry timer and does not require changing pages.
func TestTesseraPictureRefreshFailure(t *testing.T) {
	for _, entity := range []string{"image.test", "camera.test"} {
		t.Run(entity, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var buf bytes.Buffer
				size := image.Pt(8, 8)
				if err := jpeg.Encode(&buf, image.NewRGBA(image.Rectangle{Max: size}), nil); err != nil {
					t.Fatal(err)
				}
				old, addr := fetchTessStill, tessLiveAddr
				defer func() { fetchTessStill, tessLiveAddr = old, addr }()
				tessLiveAddr = func(string) (string, string, string, bool) { return "", "", "", false }
				// The refresh goroutine owns the callbacks. Advancing the
				// fake clock between assertions does not synchronize reads.
				var requests, wakes atomic.Int32
				fetchTessStill = func(_ context.Context, e string, w int) ([]byte, error) {
					if e != entity || w != size.X {
						t.Error("wrong image request")
					}
					if requests.Add(1) == 2 {
						return nil, errors.New("unavailable")
					}
					return buf.Bytes(), nil
				}
				set := &tessCamSet{cams: map[tessCamKey]*tessCam{}, wake: func() { wakes.Add(1) }}
				draw := func() bool { return set.frame(entity, size, false, 5*time.Second) != nil }
				if draw() {
					t.Fatal("unexpected initial shot")
				}
				synctest.Wait()
				if !draw() || wakes.Load() != 1 {
					t.Fatal("missing initial picture")
				}
				synctest.Sleep(5 * time.Second)
				synctest.Wait()
				if draw() || wakes.Load() != 2 {
					t.Fatal("failed refresh left stale image on screen")
				}
				synctest.Sleep(tessCamRetry / 2)
				synctest.Wait()
				if draw() || requests.Load() != 2 {
					t.Fatal("picture reappeared before retry")
				}
				synctest.Sleep(tessCamRetry / 2)
				synctest.Wait()
				if !draw() || requests.Load() != 3 || wakes.Load() != 3 {
					t.Fatal("picture did not recover after retry")
				}
				synctest.Sleep(tessCamIdle + 6*time.Second)
				synctest.Wait()
				if len(set.cams) != 0 {
					t.Fatal("idle picture retained")
				}
			})
		})
	}
}

// A second tile never receives the first tile's image. Its own load
// cannot invalidate the first one, including when only the fit differs.
func TestTesseraPictureOutputs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const entity = "image.test"
		jpg := tessPictureJPEG(t, 220)
		save := fetchTessStill
		defer func() { fetchTessStill = save }()
		fetchTessStill = func(context.Context, string, int) ([]byte, error) { return jpg, nil }
		s := &tessCamSet{cams: map[tessCamKey]*tessCam{}}
		size := image.Pt(20, 10)
		draw := func(size image.Point, whole bool) *image.RGBA {
			return s.frame(entity, size, whole, 30*time.Second)
		}
		draw(size, false)
		synctest.Wait()
		old := draw(size, false)
		other := image.Pt(10, 20)
		if old == nil || draw(other, false) != nil || draw(other, true) != nil || draw(size, false) != old {
			t.Error("a size change returned or displaced a different tile's image")
		}
		synctest.Wait()
		filled, whole := draw(other, false), draw(other, true)
		if filled == nil || whole == nil || filled.RGBAAt(4, 1).R < 200 || whole.RGBAAt(4, 1).R != 0 {
			t.Error("lost distinct fit settings")
		}
		synctest.Sleep(tessCamIdle + time.Second)
		synctest.Wait()
		if len(s.cams) != 0 || draw(size, false) != nil {
			t.Error("an idle picture reappeared")
		}
		synctest.Wait()
		synctest.Sleep(tessCamIdle + time.Second)
		synctest.Wait()
	})
}

// The live route can change while Next blocks. Use memory-only frames.
// The still proxy takes over after the decoder stops.
func TestTesseraCameraRechecksLiveRoute(t *testing.T) {
	const entity = "camera.test"
	const addr = "rtsp://192.0.2.1/test"
	oldAddr, oldOpen := tessLiveAddr, openTessLive
	defer func() { tessLiveAddr, openTessLive = oldAddr, oldOpen }()
	size := image.Pt(4, 4)
	for _, change := range []string{"disable", "route", "stopped"} {
		t.Run(change, func(t *testing.T) {
			wakes := 0
			key := tessCamKey{entity: entity, size: size}
			cam := &tessCam{every: time.Second}
			cam.ctx, cam.peer = context.Background(), tessPicturePeer()
			cam.touch(time.Now())
			cam.img = image.NewRGBA(image.Rectangle{Max: size})
			s := &tessCamSet{cams: map[tessCamKey]*tessCam{key: cam}}
			s.wake = func() {
				wakes++
				if s.frame(entity, size, false, time.Second) != nil {
					t.Error("published a frame from a retired stream")
				}
			}
			f := &testChangedRoute{size: size, stopped: change == "stopped"}
			openTessLive = func(context.Context, string, string, string, int, int, bool) (tessLive, error) { return f, nil }
			tessLiveAddr = func(e string) (string, string, string, bool) {
				if e != entity {
					t.Error("wrong stream")
				}
				if !f.read {
					return addr, "", "", true
				}
				return addr + "2", "", "", change != "disable"
			}
			err := s.live(key, cam, addr, "", "")
			if (err != nil) != f.stopped || !f.closed || !f.read || wakes != 1 || cam.img != nil {
				t.Fatalf("retired stream: err %v closed %v wakes %d", err, f.closed, wakes)
			}
		})
	}
}

type testChangedRoute struct {
	size                  image.Point
	read, closed, stopped bool
}

func (f *testChangedRoute) Next(time.Duration) (*image.RGBA, error) {
	repeat := f.read
	f.read = true
	if f.stopped || repeat {
		return nil, errors.New("stream ended")
	}
	return image.NewRGBA(image.Rectangle{Max: f.size}), nil
}
func (f *testChangedRoute) Close() { f.closed = true }
