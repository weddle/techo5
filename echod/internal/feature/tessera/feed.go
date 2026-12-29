package tessera

import (
	"net/netip"
	"sync/atomic"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hapeers"
)

// A display reading is independent of permission to call back. Multiple
// keyed clients can overlap. Keep a known source while it remains present,
// but never treat a reconnect at the same address as uninterrupted.
var feedDisconnects atomic.Uint64

type readingFeed struct {
	until      time.Time
	source     netip.Addr
	generation uint64
	lost       bool
	lifetime   *byte // one uninterrupted source, independent of keepalive and revision
}

// All reads and writes of the feed run under Receiver.mu. For a clear API
// connection only the transport count is available. A connection alone
// cannot make an unconfirmed or restored layout current.
func (r *Receiver) sourcePresent() bool {
	f := &r.feed
	if f.until.IsZero() || f.lost {
		return false
	}
	if f.source.IsValid() {
		f.lost = f.generation != feedDisconnects.Load() || !hapeers.Default.Known(f.source, 0)
	} else {
		f.lost = r.connected == nil || !r.connected()
	}
	return !f.lost
}

func (r *Receiver) feedStale(now time.Time) bool {
	return !r.sourcePresent() || !now.Before(r.feed.until)
}

func readingUpdate(op string) bool {
	switch op {
	case "state", "value", "bar", "bar_value", "sums", "appearance", "ping":
		return true
	}
	return false
}

func (r *Receiver) noteReading(op string, now time.Time) {
	if r.active == nil {
		return
	}
	old := r.feed
	switch op {
	case "commit", "begin":
		if !r.sourcePresent() {
			r.feed = readingFeed{generation: feedDisconnects.Load()}
			switch peers := hapeers.Default.List(0); len(peers) {
			case 1:
				r.feed.source = peers[0]
			case 0:
				if r.connected == nil || !r.connected() {
					return
				}
			default:
				// A new source is ambiguous. Wait for a fresh transfer.
				return
			}
			r.feed.lifetime = new(byte)
		}
	default:
		if !readingUpdate(op) || !r.sourcePresent() {
			return
		}
	}
	// Screen Manager pings every 120 s. Allow one missed round and
	// one minute of slack, with a finite bound on the wire interval.
	seconds := r.active.Begin.Keepalive
	if seconds <= 0 || seconds > 120 {
		seconds = 120
	}
	r.feed.until = now.Add(time.Duration(2*seconds+60) * time.Second)
	if !old.until.IsZero() && !now.Before(old.until) {
		r.shown = true
	}
}
