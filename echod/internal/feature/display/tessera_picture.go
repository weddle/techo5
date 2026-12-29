//go:build !dot && !spot

package display

import (
	"context"
	"image"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/safe"
)

// This counter changes on every keyed Home Assistant connection change.
// It identifies a break in continuity only and grants no access.
var tessPicturePeer = tessera.AlarmPeerGeneration

// Count completed compositions. A tile last drawn in frame N is still
// on screen at N+1. No page scan or cache lock is needed on other screens.
var tessPictureFrames atomic.Uint64

// Each cache holds at most a layout's worth of tiles, with room for a
// whole 1920×1920 panel in RGBA. Reserve the scaled size before loading
// so a batch of large pictures arriving together cannot exceed the budget.
const (
	tessPictureCount = 64
	tessPictureBytes = 16 << 20
	tessPictureLoads = 4               // response bodies, including any waiting to decode
	tessPictureGrace = 2 * time.Second // keep playing through a brief interruption
)

func tessPictureFits(size image.Point) bool {
	return size.X > 0 && size.Y > 0 && size.X <= tessPictureBytes/4/size.Y
}

// A picture has its own lifetime, including work still in the queue.
// Changing the tile's source or returning after expiry starts another.
type tessPicture struct {
	ctx    context.Context
	cancel context.CancelFunc
	timer  *time.Timer
	drawn  time.Time
	frame  uint64
	peer   uint64
	bytes  int
	img    *image.RGBA
	busy   bool
}

func (p *tessPicture) touch(now time.Time) {
	p.drawn, p.frame = now, tessPictureFrames.Load()
}

func (p *tessPicture) hidden(now time.Time) bool {
	return now.Sub(p.drawn) >= tessPictureGrace && tessPictureFrames.Load() > p.frame+1
}

// Finish the first load even on a slow page. Starting another one, or
// starting a decoder, needs a current frame. The screen can also go dark
// without composing a replacement frame.
func (p *tessPicture) refreshing(now time.Time) bool {
	n := tessPictureFrames.Load()
	return n == p.frame || n == p.frame+1 && now.Sub(p.drawn) < tessPictureGrace
}

func (p *tessPicture) expired(now time.Time, idle time.Duration) bool {
	return now.Sub(p.drawn) >= idle || p.peer != tessPicturePeer()
}

func (p *tessPicture) stop() {
	p.timer.Stop()
	p.cancel()
	p.img = nil
}

// Make room by retiring the least recently drawn pictures. Only run on
// insertion, under the owning cache's lock. A cache hit needs no scan.
func newTessPicture[K comparable, T any](cache map[K]*T, size image.Point, picture func(*T) *tessPicture) tessPicture {
	cost := 4 * size.X * size.Y
	for {
		var key K
		var oldest *tessPicture
		total := cost
		for k, item := range cache {
			p := picture(item)
			total += p.bytes
			if oldest == nil || p.drawn.Before(oldest.drawn) {
				key, oldest = k, p
			}
		}
		if len(cache) < tessPictureCount && total <= tessPictureBytes {
			break
		}
		delete(cache, key)
		oldest.stop()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return tessPicture{ctx: ctx, cancel: cancel, bytes: cost, peer: tessPicturePeer()}
}

// Snapshots, maps and covers share one queue. Queue the work before
// starting a goroutine or reading a body. One request per cached tile
// can wait, and a retired tile gives its place back to the next page.
var tessPictures tessPictureQueue

type tessPictureQueue struct {
	mu      sync.Mutex
	running int
	waiting []tessPictureJob
}

type tessPictureJob struct {
	ctx context.Context
	run func()
}

func (q *tessPictureQueue) submit(ctx context.Context, run func()) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	job := tessPictureJob{ctx, run}
	if q.running < tessPictureLoads {
		q.running++
		q.start(job)
		return true
	}
	q.waiting = slices.DeleteFunc(q.waiting, func(j tessPictureJob) bool { return j.ctx.Err() != nil })
	if len(q.waiting) >= 2*tessPictureCount {
		return false
	}
	q.waiting = append(q.waiting, job)
	return true
}

func (q *tessPictureQueue) start(job tessPictureJob) {
	safe.Go("tessera picture", func() {
		defer q.done()
		if job.ctx.Err() == nil {
			job.run()
		}
	})
}

func (q *tessPictureQueue) done() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.waiting) != 0 {
		next := q.waiting[0]
		q.waiting = slices.Delete(q.waiting, 0, 1)
		if next.ctx.Err() == nil {
			q.start(next)
			return
		}
	}
	q.running--
}
