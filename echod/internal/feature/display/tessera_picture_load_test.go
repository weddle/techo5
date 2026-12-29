//go:build !dot && !spot

package display

import (
	"context"
	"encoding/json"
	"image"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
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

// A reconnect can reuse the same entity, output size and artwork mark.
// Reject both cached output and a completion from the previous peer.
func TestTesseraPicturePeerChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		still, cover, generation := fetchTessStill, fetchTessCover, tessPicturePeer
		defer func() { fetchTessStill, fetchTessCover, tessPicturePeer = still, cover, generation }()
		var peer atomic.Uint64
		tessPicturePeer = peer.Load
		old, fresh := tessPictureJPEG(t, 0), tessPictureJPEG(t, 220)
		late := make(chan struct{})
		load := func(context.Context, string) ([]byte, error) {
			switch peer.Load() {
			case 1:
				<-late
			case 2:
				return fresh, nil
			}
			return old, nil
		}
		fetchTessCover = load
		fetchTessStill = func(ctx context.Context, e string, _ int) ([]byte, error) { return load(ctx, e) }
		var wakes atomic.Int32
		wake := func() { wakes.Add(1) }
		cams := &tessCamSet{cams: map[tessCamKey]*tessCam{}, wake: wake}
		covers := &tessCoverSet{covers: map[tessCoverKey]*tessCover{}, wake: wake}
		draw := func() [2]*image.RGBA {
			sz := image.Pt(16, 10)
			return [2]*image.RGBA{
				cams.frame("image.test", sz, false, 30*time.Second),
				covers.frame("media_player.test", "track", sz),
			}
		}
		draw()
		synctest.Wait()
		for _, p := range draw() {
			if p == nil || p.RGBAAt(4, 4).R != 0 {
				t.Error("first peer's picture missing")
			}
		}
		for range 2 {
			peer.Add(1)
			if p := draw(); p[0] != nil || p[1] != nil {
				t.Error("cached output survived a peer change")
			}
			synctest.Wait()
		}
		close(late)
		synctest.Wait()
		for _, p := range draw() {
			if p == nil || p.RGBAAt(4, 4).R < 200 {
				t.Error("late response replaced the new peer's picture")
			}
		}
		if n := wakes.Load(); n != 4 {
			t.Errorf("got %d wakes, want only the first and current pair", n)
		}
		synctest.Sleep(tessCoverIdle + time.Second)
		synctest.Wait()
	})
}

// Change pages through the renderer. A momentary overlay keeps the same
// stream, but the next page must not pay for the previous page's pictures.
func TestTesseraPicturePageSwitch(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	synctest.Test(t, func(t *testing.T) {
		cams, covers := tessCams, tessCovers
		still, cover, addr, open := fetchTessStill, fetchTessCover, tessLiveAddr, openTessLive
		defer func() {
			tessCams, tessCovers = cams, covers
			fetchTessStill, fetchTessCover, tessLiveAddr, openTessLive = still, cover, addr, open
		}()
		tessCams = &tessCamSet{cams: map[tessCamKey]*tessCam{}}
		tessCovers = &tessCoverSet{covers: map[tessCoverKey]*tessCover{}}
		jpg := tessPictureJPEG(t, 220)
		var stills, art, opened atomic.Int32
		fetchTessStill = func(context.Context, string, int) ([]byte, error) {
			stills.Add(1)
			return jpg, nil
		}
		fetchTessCover = func(context.Context, string) ([]byte, error) {
			art.Add(1)
			return jpg, nil
		}
		tessLiveAddr = func(string) (string, string, string, bool) { return "stream", "", "", true }
		openTessLive = func(_ context.Context, _, _, _ string, w, h int, _ bool) (tessLive, error) {
			opened.Add(1)
			return &fakeLive{frame: image.NewRGBA(image.Rect(0, 0, w, h)), closed: make(chan struct{})}, nil
		}
		slot := func(n int) *int { return &n }
		layout := &tessera.Layout{Pages: []tessera.Page{{P: 0}, {P: 1}}, Tiles: []tessera.Tile{
			{I: 0, Slot: slot(0), Entity: "camera.test", State: "idle", O: json.RawMessage(`{"display":"live"}`)},
			{I: 1, Slot: slot(1), Entity: "image.test", State: "now", O: json.RawMessage(`{"display":"live","refresh":5}`)},
			{I: 2, Slot: slot(2), Entity: "media_player.test", State: "playing", O: json.RawMessage(`{"display":"cover"}`), X: json.RawMessage(`{"pic":"1234567890"}`)},
		}}
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
		sc := scene{phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: tessera.Place(layout, 4, 2), tessOn: true}
		show := func(page int) {
			sc.now, sc.tessPage = time.Now(), page
			r.draw(sc)
			synctest.Wait()
		}
		show(0)
		synctest.Sleep(250 * time.Millisecond)
		show(1)
		synctest.Sleep(time.Second)
		synctest.Wait()
		if opened.Load() != 0 || stills.Load() != 2 || art.Load() != 1 {
			t.Error("a swiped-past page should load stills without starting a live decoder")
		}
		show(0)
		show(1)
		synctest.Sleep(250 * time.Millisecond)
		show(0)
		if stills.Load() != 2 || art.Load() != 1 || opened.Load() != 1 || len(tessLiveSlots) != 1 {
			t.Error("brief interruption restarted the pictures")
		}
		show(1)
		synctest.Sleep(6 * time.Second)
		synctest.Wait()
		if n := len(tessLiveSlots); n != 0 || stills.Load() != 2 {
			t.Errorf("hidden page kept %d live slots, requested %d stills", n, stills.Load())
		}
		show(0)
		synctest.Sleep(tessLiveDwell + 100*time.Millisecond)
		synctest.Wait()
		if stills.Load() != 4 || art.Load() != 1 || opened.Load() != 2 || len(tessLiveSlots) != 1 {
			t.Errorf("after return got %d stills, %d covers and %d stream starts", stills.Load(), art.Load(), opened.Load())
		}
		synctest.Sleep(tessCoverIdle + time.Second)
		synctest.Wait()
		if len(tessLiveSlots) != 0 || len(tessCams.cams) != 0 || len(tessCovers.covers) != 0 {
			t.Error("pictures still running after hiding")
		}
	})
}

// There may be no more compositions when the screen goes dark. Newly
// available decoder slots belong only to cameras still being requested.
func TestTesseraCameraBusySlotAfterHide(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		still, addr, open := fetchTessStill, tessLiveAddr, openTessLive
		defer func() { fetchTessStill, tessLiveAddr, openTessLive = still, addr, open }()
		jpg := tessPictureJPEG(t, 220)
		fetchTessStill = func(context.Context, string, int) ([]byte, error) { return jpg, nil }
		tessLiveAddr = func(string) (string, string, string, bool) { return "stream", "", "", true }
		var opened atomic.Int32
		openTessLive = func(_ context.Context, _, _, _ string, w, h int, _ bool) (tessLive, error) {
			opened.Add(1)
			return &fakeLive{frame: image.NewRGBA(image.Rect(0, 0, w, h)), closed: make(chan struct{})}, nil
		}
		set := &tessCamSet{cams: map[tessCamKey]*tessCam{}}
		show := func() {
			for _, e := range []string{"camera.one", "camera.two", "camera.three"} {
				set.frame(e, image.Pt(16, 10), false, 30*time.Second)
			}
			synctest.Sleep(tessLiveDwell + 100*time.Millisecond)
			synctest.Wait()
		}
		show()
		if opened.Load() != 2 || len(tessLiveSlots) != 2 {
			t.Error("the first two cameras did not go live")
		}
		synctest.Sleep(tessLiveIdle + time.Second)
		synctest.Wait()
		if n := opened.Load(); n != 2 || len(tessLiveSlots) != 0 {
			t.Errorf("hidden tiles opened %d streams, want just the initial two", n)
		}
		show()
		if opened.Load() != 4 || len(tessLiveSlots) != 2 {
			t.Error("the returning page did not reclaim the slots")
		}
		synctest.Sleep(tessCamIdle + time.Second)
		synctest.Wait()
		if len(set.cams) != 0 || len(tessLiveSlots) != 0 {
			t.Error("camera workers survived the final hide")
		}
	})
}
