package tessera

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTesseraLockStatusUsesExistingGuards(t *testing.T) {
	got := calls(t)
	const entity = "lock.front"
	now := time.Now()
	for _, tc := range []struct {
		state, options string
		card, tapCard  bool
	}{
		{"locked", `{}`, true, false},
		{"unlocked", `{"guard":"lock_only"}`, true, false},
		{"locked", `{"guard":"lock_only"}`, false, false},
		{"locked", `{"guard":"lock_only","tap":"detail"}`, true, true},
		{"locked", `{"guard":"lock_only","tap":"action","act":{"s":"lock.unlock"}}`, false, false},
		{"open", `{"tap":"detail"}`, true, true},
		{"jammed", `{"tap":"detail"}`, true, true},
		{"unknown", `{"tap":"detail"}`, true, true},
		{"unavailable", `{"tap":"detail"}`, false, false},
		{"locked", `{"tap":"none"}`, false, false},
		{"locked", `{"tap":"plugin:missing"}`, false, false},
	} {
		s := screenOf(t, [5]string{entity, tc.state, `{"supported_features":1,"code_format":"number"}`, tc.options, ""})
		old := current.Swap(s)
		t.Cleanup(func() { current.Store(old) })
		v := s.View(now)
		p := v.Pages[0].Tiles[0]
		if p.LockInfo() != tc.card || p.Detail != tc.tapCard || OpenPanel(0, entity, "stale") || OpenPanel(0, entity, v.Rev) != tc.card {
			t.Fatalf("wrong lock status eligibility for %s %s", tc.state, tc.options)
		}
		if tc.card {
			card := s.View(now).Panel
			if card == nil || card.Tile.State != tc.state || card.CanEdit || card.Editor != nil || card.History != nil || len(card.Tile.Keys) != 0 || card.Tile.Level != nil {
				t.Fatalf("lock status offered controls for %s", tc.state)
			}
			for _, key := range []string{"unlock", "lock", "open", "toggle", "power"} {
				s.Control(0, entity, key, now)
			}
			PanelNav(0, entity, v.Rev, "panel-close")
		}
		if (tc.tapCard || !tc.card) && s.Tap(0, entity, now) != tc.tapCard {
			t.Fatal("lock detail tap fell through to an action")
		}
		if len(got()) != 0 || PanelOpen() || s.View(now).Pages[0].Tiles[0].Confirm {
			t.Fatal("status or disabled tile armed an action")
		}
	}
}

func TestTesseraLockStatusClearsConfirmAndTracksState(t *testing.T) {
	got := calls(t)
	s := screenOf(t,
		[5]string{"lock.front", "locked", `{}`, `{}`, ""},
		[5]string{"lock.side", "locked", `{}`, `{"tap":"detail"}`, ""},
		[5]string{"number.limit", "5", `{"min":1,"max":10}`, `{}`, ""},
	)
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	now := time.Now()
	v := s.View(now)
	for i, tile := range v.Pages[0].Tiles {
		s.Tap(0, "lock.front", now)
		if !s.View(now).Pages[0].Tiles[0].Confirm || !OpenPanel(i, tile.Entity, v.Rev) {
			t.Fatalf("could not check context change %d", i)
		}
		PanelNav(i, tile.Entity, v.Rev, "panel-close")
		if len(got()) != 0 || s.View(now).Pages[0].Tiles[0].Confirm {
			t.Fatal("confirmation survived a detail card")
		}
	}
	if !OpenPanel(0, "lock.front", v.Rev) {
		t.Fatal("missing lock card")
	}
	layout := s.recv.Layout()
	for _, state := range []string{"unlocking", "unlocked", "locking", "jammed", "open", "opening", "locked"} {
		layout.Tiles[0].State = state
		s.recv.Restore(layout)
		if card := s.View(now).Panel; card == nil || card.Tile.State != state {
			t.Fatalf("card lost new state %s", state)
		}
	}
	layout.Tiles[0].O = json.RawMessage(`{"tap":"none"}`)
	s.recv.Restore(layout)
	if s.View(now).Panel != nil || OpenPanel(0, "lock.front", v.Rev) || len(got()) != 0 {
		t.Fatal("disabled lock still has a status panel")
	}
}
