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
				set := &tessCamSet{cams: map[string]*tessCam{}, wake: func() { wakes.Add(1) }}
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

func TestTesseraIdlePictureCannotReturn(t *testing.T) {
	const entity = "image.test"
	size := image.Pt(20, 10)
	for _, tc := range []struct {
		age  time.Duration
		want image.Point
	}{
		{tessCamIdle + time.Second, size}, {0, image.Pt(10, 20)},
	} {
		cam := &tessCam{entity: entity, size: size, drawn: time.Now().Add(-tc.age), shot: image.NewRGBA(image.Rectangle{Max: size})}
		s := &tessCamSet{cams: map[string]*tessCam{entity: cam}}
		if s.frame(entity, tc.want, false, 30*time.Second) != nil || s.frame(entity, size, false, 30*time.Second) != nil || cam.shot != nil {
			t.Fatal("an old picture reappeared after a size or visibility change")
		}
	}
}

// The live route can change while Next blocks. Use memory-only frames.
// The still proxy takes over on a subsequent pass through keep.
func TestTesseraCameraRechecksLiveRoute(t *testing.T) {
	const entity = "camera.test"
	const addr = "rtsp://192.0.2.1/test"
	oldAddr, oldOpen := tessLiveAddr, openTessLive
	defer func() { tessLiveAddr, openTessLive = oldAddr, oldOpen }()
	size := image.Pt(4, 4)
	for _, change := range []string{"disable", "route", "stopped"} {
		t.Run(change, func(t *testing.T) {
			wakes := 0
			cam := &tessCam{entity: entity, size: size, drawn: time.Now(), shot: image.NewRGBA(image.Rectangle{Max: size})}
			s := &tessCamSet{cams: map[string]*tessCam{entity: cam}}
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
			err := s.live(entity, addr, "", "", size, false)
			if (err != nil) != f.stopped || !f.closed || !f.read || wakes != 1 || cam.shot != nil {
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
