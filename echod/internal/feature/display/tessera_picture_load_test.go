//go:build !dot && !spot

package display

import (
	"context"
	"image"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// An occupied decoder must also stop new response bodies piling up,
// even when several different kinds of pictures are on the same page.
func TestTesseraPictureLoads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		still, cover, decoding := fetchTessStill, fetchTessCover, tessDecoding
		defer func() { fetchTessStill, fetchTessCover, tessDecoding = still, cover, decoding }()
		jpg := tessPictureJPEG(t, 220)
		var calls atomic.Int32
		fetchTessStill = func(context.Context, string, int) ([]byte, error) {
			calls.Add(1)
			return jpg, nil
		}
		fetchTessCover = func(context.Context, string) ([]byte, error) {
			calls.Add(1)
			return jpg, nil
		}
		cams := &tessCamSet{cams: map[tessCamKey]*tessCam{}}
		covers := &tessCoverSet{covers: map[tessCoverKey]*tessCover{}}
		draw := func() int {
			got := 0
			for i := range 8 {
				n, sz := strconv.Itoa(i), image.Pt(16, 10)
				if cams.frame("image.pic_"+n, sz, false, 30*time.Second) != nil {
					got++
				}
				if covers.frame("media_player.player_"+n, "track", sz) != nil {
					got++
				}
			}
			return got
		}
		tessDecoding = make(chan struct{}, cap(decoding))
		tessDecoding <- struct{}{}
		draw()
		synctest.Wait()
		if n := calls.Load(); n == 0 || n > 4 {
			t.Errorf("%d bodies held while decoding was busy", n)
		}
		<-tessDecoding
		synctest.Wait()
		if n := draw(); n != 16 || calls.Load() != 16 {
			t.Errorf("%d of 16 pictures ready after %d requests", n, calls.Load())
		}
		synctest.Sleep(tessCoverIdle + time.Second)
		synctest.Wait()
		if len(cams.cams) != 0 || len(covers.covers) != 0 {
			t.Errorf("hidden page still holds %d stills and %d covers", len(cams.cams), len(covers.covers))
		}
	})
}

func TestTesseraCoverLatestMark(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		save := fetchTessCover
		defer func() { fetchTessCover = save }()
		first := make(chan struct{})
		old, fresh := tessPictureJPEG(t, 0), tessPictureJPEG(t, 220)
		var calls atomic.Int32
		fetchTessCover = func(context.Context, string) ([]byte, error) {
			if calls.Add(1) == 1 {
				<-first
				return old, nil
			}
			return fresh, nil
		}
		covers := &tessCoverSet{covers: map[tessCoverKey]*tessCover{}}
		draw := func(mark string) *image.RGBA {
			return covers.frame("media_player.test", mark, image.Pt(16, 10))
		}
		draw("first")
		synctest.Wait()
		for _, mark := range []string{"second", "latest", "latest"} {
			if draw(mark) != nil {
				t.Error("old art returned while changing tracks")
			}
		}
		close(first)
		synctest.Wait()
		for range 5 {
			if img := draw("latest"); img == nil || img.RGBAAt(4, 4).R < 200 {
				t.Error("latest artwork missing after old request finished")
				break
			}
		}
		synctest.Wait()
		if calls.Load() != 2 {
			t.Errorf("made %d requests, want just the first and latest", calls.Load())
		}
		synctest.Sleep(tessCoverIdle + time.Second)
		synctest.Wait()
	})
}

// Rotate more than a complete layout while the first requests block.
// Small tiles hit the count limit, large ones the pixel budget.
func TestTesseraPictureRetirement(t *testing.T) {
	for _, sz := range []image.Point{{16, 12}, {1024, 1024}} {
		t.Run(sz.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				still, cover := fetchTessStill, fetchTessCover
				defer func() { fetchTessStill, fetchTessCover = still, cover }()
				var active atomic.Int32
				wait := func(ctx context.Context, _ string) ([]byte, error) {
					active.Add(1)
					defer active.Add(-1)
					<-ctx.Done()
					return nil, ctx.Err()
				}
				fetchTessCover = wait
				fetchTessStill = func(ctx context.Context, entity string, _ int) ([]byte, error) {
					return wait(ctx, entity)
				}
				cams := &tessCamSet{cams: map[tessCamKey]*tessCam{}}
				covers := &tessCoverSet{covers: map[tessCoverKey]*tessCover{}}
				for i := range 2 * tessPictureCount {
					n := strconv.Itoa(i)
					cams.frame("image.pic_"+n, sz, false, 30*time.Second)
					covers.frame("media_player.player_"+n, "track", sz)
					synctest.Sleep(time.Millisecond)
				}
				synctest.Wait()
				want := min(tessPictureCount, tessPictureBytes/(4*sz.X*sz.Y))
				if len(cams.cams) != want || len(covers.covers) != want {
					t.Errorf("retained %d and %d entries, want %d each", len(cams.cams), len(covers.covers), want)
				}
				if n := active.Load(); n != tessPictureLoads || len(tessPictures.waiting) > 2*want {
					t.Errorf("%d loads, %d queued", n, len(tessPictures.waiting))
				}
				synctest.Sleep(tessCoverIdle + time.Second)
				synctest.Wait()
				if len(cams.cams)+len(covers.covers)+len(tessPictures.waiting)+tessPictures.running != 0 || active.Load() != 0 {
					t.Error("hidden picture work did not stop")
				}
			})
		})
	}
}
