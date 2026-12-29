//go:build !dot

package touch

import (
	"context"
	"io"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/input"
)

// Force a preemption inside the hold listener. A lift racing the timer
// must not clear the display's contact or install the next one first.
func TestHoldCompletesOnItsOwnContact(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Screen{rawW: 800, rawH: 1280}
		s.SetHolds(true)
		var mu sync.Mutex
		var events []string
		record := func(name string) {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, name)
		}
		s.Landed.Listen(func(Point) { record("land") })
		s.Gestures.Listen(func(g Gesture) {
			if g.Kind == Hold {
				time.Sleep(30 * time.Millisecond)
				if !s.Touched() {
					t.Error("hold delivered after lift")
				}
			}
			record(string(g.Kind))
		})
		s.Down.Listen(func(down bool) {
			if !down {
				record("up")
			}
		})
		abs := func(code uint16, v int32) input.Event { return input.Event{Type: input.EvAbs, Code: code, Value: v} }
		report := input.Event{Type: input.EvSyn, Code: synReport}
		inputs := []input.Event{
			abs(absMTTrackingID, 1), abs(absMTPositionX, 400), abs(absMTPositionY, 600), report,
			abs(absMTTrackingID, -1), report,
			abs(absMTTrackingID, 2), report, abs(absMTTrackingID, -1), report,
		}
		read := func() (input.Event, error) {
			if len(inputs) == 0 {
				return input.Event{}, io.EOF
			}
			if len(inputs) == 6 {
				time.Sleep(holdAfter + time.Millisecond)
			}
			e := inputs[0]
			inputs = inputs[1:]
			return e, nil
		}
		_ = s.track(context.Background(), "test", read)
		time.Sleep(50 * time.Millisecond)
		synctest.Wait()
		if want := []string{"land", "hold", "release", "up", "land", "tap", "up"}; !slices.Equal(events, want) {
			t.Errorf("got %v, want %v", events, want)
		}
	})
}

func TestControllerDisconnectCancelsPendingHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Screen{rawW: 800, rawH: 1280}
		s.SetHolds(true)
		var phases []ContactPhase
		s.Contacts.Listen(func(c Contact) { phases = append(phases, c.Phase) })
		s.Gestures.Listen(func(g Gesture) { t.Errorf("gesture after disconnect: %v", g) })
		events := []input.Event{
			{Type: input.EvAbs, Code: absMTTrackingID, Value: 1},
			{Type: input.EvAbs, Code: absMTPositionX, Value: 400},
			{Type: input.EvAbs, Code: absMTPositionY, Value: 600},
			{Type: input.EvSyn, Code: synReport},
		}
		_ = s.track(context.Background(), "test", func() (input.Event, error) {
			if len(events) == 0 {
				return input.Event{}, io.EOF
			}
			e := events[0]
			events = events[1:]
			return e, nil
		})
		time.Sleep(holdAfter + time.Millisecond)
		if s.Touched() || !slices.Equal(phases, []ContactPhase{ContactDown, ContactCancel}) {
			t.Errorf("after disconnect, down=%t contacts=%v", s.Touched(), phases)
		}
	})
}
