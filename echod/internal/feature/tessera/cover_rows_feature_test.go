//go:build !dot && !spot

package tessera

import (
	"slices"
	"testing"
)

func TestTesseraCoverRowsHandshake(t *testing.T) {
	r := NewReceiver(capabilities(grid{960, 480, 8, 4}), nil)
	r.newID = func() string { return session }
	got := hello(t, r)
	if !slices.Contains(got.Features, "cover_rows") || !slices.Contains(got.Features, "cover_window") || slices.Contains(got.Features, "group_covers") {
		t.Fatalf("unexpected cover capabilities: %v", got.Features)
	}
}
