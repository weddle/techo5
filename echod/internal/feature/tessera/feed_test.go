package tessera

import (
	"net"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hapeers"
)

const exampleBar = `"op":"bar","p":0,"items":[{"k":"text","t":"23 °C"},{"k":"clock"},{"k":"ago","e":10},{"k":"date"},{"k":"analog"}]`

func readingScreen(t *testing.T, connected func() bool) (*Screen, func(string)) {
	t.Helper()
	r, _ := newTestReceiver(t)
	r.connected = connected
	hello(t, r)
	seq := 0
	for _, m := range layoutMessages(rev1) {
		r.Receive(m)
		seq++
	}
	send := func(body string) {
		t.Helper()
		seq++
		if a := r.Receive(packet(seq, rev1, body)); a.Status != StatusSynced {
			t.Fatal(a.Status)
		}
	}
	send(exampleBar)
	return newScreen(r, grid{columns: 4, rows: 3}), send
}

func checkBar(t *testing.T, v View, stale bool) {
	t.Helper()
	p := v.Pages[0]
	if v.FeedStale != stale || !p.BarSet || !stale && len(p.Bar) != 5 {
		t.Fatalf("header stale=%v, got %d items", v.FeedStale, len(p.Bar))
	}
	if stale && (len(p.Bar) != 3 || p.Bar[0].Kind != "clock" || p.Bar[1].Kind != "date" || p.Bar[2].Kind != "analog") {
		t.Fatal("retired readings displaced a local clock or date")
	}
}

func TestBarFeedTimeout(t *testing.T) {
	managerPeer(t)
	s, send := readingScreen(t, nil)
	r := s.recv
	before := s.View(time.Now())
	end := r.feed.until
	checkBar(t, s.View(end.Add(-time.Second)), false)
	checkBar(t, s.View(end), true)
	if remaining := time.Until(end); remaining < 4*time.Minute || remaining > 5*time.Minute {
		t.Fatalf("unexpected expiry %v", remaining)
	}
	n := 0
	r.drawn = func() { n++ }
	r.feed.until = time.Now().Add(-time.Second)
	send(`"op":"future"`)
	checkBar(t, s.View(time.Now()), true)
	send(`"op":"ping"`)
	checkBar(t, s.View(time.Now()), false)
	if n != 1 || r.managerGrant(time.Now()) != 0 {
		t.Fatal("missing recovery frame or passive feed enabled a callback")
	}
	checkBar(t, before, false)
	send(`"op":"begin","pages":2,"tiles":3,"home":0,"keepalive":15`)
	if d := time.Until(r.feed.until); d < 80*time.Second || d > 90*time.Second {
		t.Fatal("ignored the negotiated interval")
	}
	send(`"op":"begin","pages":2,"tiles":3,"home":0,"keepalive":2147483647`)
	if time.Until(r.feed.until) > 5*time.Minute {
		t.Fatal("an outlier extended the feed indefinitely")
	}
}

func overlapPeer(t *testing.T) func() {
	t.Helper()
	left := hapeers.Default.Joined(&net.TCPAddr{IP: net.IPv4(192, 0, 2, 8)})
	t.Cleanup(left)
	return left
}

func TestBarFeedDisconnect(t *testing.T) {
	leave := managerPeer(t)
	s, send := readingScreen(t, nil)
	other := overlapPeer(t)
	send(`"op":"ping"`)
	checkBar(t, s.View(time.Now()), false)
	other()
	checkBar(t, s.View(time.Now()), false)
	leave()
	// A reconnect might complete before the next clock frame.
	leave = managerPeer(t)
	requireFeedResend(t, s.recv, `"op":"ping"`)
	checkBar(t, s.View(time.Now()), true)
	r := s.recv
	hello(t, r)
	for i, msg := range layoutMessages(rev1) {
		if a := r.Receive(msg); i == 0 && a.Applied {
			t.Fatal("a changed peer inherited stale readings")
		}
	}
	r.Receive(packet(len(layoutMessages(rev1))+1, rev1, exampleBar))
	checkBar(t, s.View(time.Now()), false)
	overlapPeer(t)
	leave()
	checkBar(t, s.View(time.Now()), true)
	managerPeer(t)
	checkBar(t, s.View(time.Now()), true)
}

func TestBarFeedWithoutKey(t *testing.T) {
	up := true
	s, _ := readingScreen(t, func() bool { return up })
	checkBar(t, s.View(time.Now()), false)
	up = false
	checkBar(t, s.View(time.Now()), true)
	up = true
	requireFeedResend(t, s.recv, `"op":"ping"`)
	checkBar(t, s.View(time.Now()), true)
	if s.recv.managerGrant(time.Now()) != 0 {
		t.Fatal("unkeyed transport enabled callbacks")
	}
	unbound, _ := readingScreen(t, nil)
	checkBar(t, unbound.View(time.Now()), true)
}

func TestBarFeedRestore(t *testing.T) {
	managerPeer(t)
	s, _ := readingScreen(t, nil)
	l := s.recv.Layout()
	r, _ := newTestReceiver(t)
	r.Restore(l)
	old := newScreen(r, s.grid)
	checkBar(t, old.View(time.Now()), true)
	hello(t, r)
	r.Receive(packet(1, rev1, `"op":"ping"`))
	checkBar(t, old.View(time.Now()), true)
	checkBar(t, Place(l, 4, 3), false)
	Preview(l, 4, 3)
	defer Preview(nil, 0, 0)
	v, _ := Current()
	checkBar(t, v, false)
}

func TestBarFeedAmbiguousSource(t *testing.T) {
	managerPeer(t)
	other := overlapPeer(t)
	s, send := readingScreen(t, nil)
	checkBar(t, s.View(time.Now()), true)
	other()
	send(`"op":"ping"`)
	checkBar(t, s.View(time.Now()), true)
	send(`"op":"begin","pages":2,"tiles":3,"home":0,"keepalive":120`)
	checkBar(t, s.View(time.Now()), false)
}

func requireFeedResend(t *testing.T, r *Receiver, body string) {
	t.Helper()
	if a := r.Receive(packet(int(r.seq)+1, rev1, body)); a.Status != StatusResend || a.Session != "" || r.managerGrant(time.Now()) != 0 {
		t.Fatalf("lost source retained a session: %s", a.Status)
	}
}

func TestPassiveFeedRejectsRetry(t *testing.T) {
	leave := managerPeer(t)
	s, send := readingScreen(t, nil)
	r := s.recv
	send(`"op":"ping"`)
	retry := packet(int(r.seq), rev1, `"op":"ping"`)
	leave()
	managerPeer(t)
	if a := r.Receive(retry); a.Status != StatusResend {
		t.Fatalf("old retry acknowledged: %s", a.Status)
	}
}

func TestPassiveFeedReconnect(t *testing.T) {
	leave := managerPeer(t)
	s, _ := readingScreen(t, nil)
	r := s.recv
	leave()
	managerPeer(t)
	requireFeedResend(t, r, `"op":"state","i":1,"state":"30"`)
	if r.Layout().Tiles[1].State != "12.5" {
		t.Fatal("old update reached the new connection")
	}
	checkBar(t, s.View(time.Now()), true)
	hello(t, r)
	msgs := layoutMessages(rev1)
	if a := r.Receive(msgs[0]); a.Status != StatusLoading || a.Applied {
		t.Fatalf("lost source reused revision: %s", a.Status)
	}
	for _, msg := range msgs[1:] {
		r.Receive(msg)
	}
	a := r.Receive(packet(len(msgs)+1, rev1, `"op":"ping"`))
	if a.Status != StatusSynced || s.View(time.Now()).FeedStale || r.managerGrant(time.Now()) != 0 {
		t.Fatalf("passive transfer did not recover cleanly: %s", a.Status)
	}
}

func TestPassiveFeedAmbiguousReconnect(t *testing.T) {
	leave := managerPeer(t)
	s, _ := readingScreen(t, nil)
	leave()
	managerPeer(t)
	overlapPeer(t)
	r := s.recv
	requireFeedResend(t, r, `"op":"ping"`)
	hello(t, r)
	for _, msg := range layoutMessages(rev1) {
		r.Receive(msg)
	}
	for i := 1; i <= 3; i++ {
		a := r.Receive(packet(len(layoutMessages(rev1))+i, rev1, `"op":"ping"`))
		if a.Status != StatusSynced || !s.View(time.Now()).FeedStale || r.managerGrant(time.Now()) != 0 {
			t.Fatalf("ambiguous feed should stay retired without further reloads: %s", a.Status)
		}
	}
}
