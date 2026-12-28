package mic

import "testing"

func TestCrownCaptureRequiresNamedCard(t *testing.T) {
	id := namedCaptureCard("crown", false, false, true)
	present := false
	find := func(card, stream string, capture bool) (int, int, bool, error) {
		if !present || card != "mt8163crown" || stream != "Microphones" || !capture {
			return 0, 0, false, nil
		}
		return 2, 1, true, nil
	}
	if _, _, _, err := resolveCapture(id, true, find); err == nil {
		t.Fatal("missing Crown card must not fall back to device 0")
	}
	present = true
	card, device, cfg, err := resolveCapture(id, true, find)
	if err != nil || card != 2 || device != 1 || cfg.PeriodSize != 257 || cfg.Periods != 10 {
		t.Fatalf("Crown capture after card appeared: %d:%d, %+v, %v", card, device, cfg, err)
	}
	legacy := namedCaptureCard("crown", false, false, false)
	if _, device, _, err := resolveCapture(legacy, false, find); err != nil || device != fallbackDevice(false) {
		t.Fatalf("legacy capture: device %d, %v", device, err)
	}
}

// The capture is found by name on the 2nd gen Show 5 on either kernel, and on the 1st gen Show 5,
// the 1st gen Show 8 and the Echo Spot on 6.18 only; on their 4.9 and every other board the board's own device number is
// used. The kernel flags are passed in, since a test host on a non-4.x kernel would read as mainline.
func TestNamedCaptureCard(t *testing.T) {
	for _, c := range []struct {
		board        string
		spotMainline bool
		want         string
		checkers     bool
		crown        bool
	}{
		{"cronos", false, "mt8163cronos", false, false},
		{"cronos", false, "mt8163cronos", true, true},
		{"checkers", false, "", false, true},
		{"checkers", false, "mt8163checkers", true, false},
		{"rook", true, "mt8163rook", false, false},
		{"rook", false, "", false, true},
		{"crown", false, "mt8163crown", false, true},
		{"crown", true, "", true, false},
		{"athena", false, "", false, true},
		{"biscuit", false, "", false, false},
	} {
		if got := namedCaptureCard(c.board, c.checkers, c.spotMainline, c.crown); got != c.want {
			t.Errorf("namedCaptureCard(%q, %v, %v, %v) = %q, want %q", c.board, c.checkers, c.spotMainline, c.crown, got, c.want)
		}
	}
}
