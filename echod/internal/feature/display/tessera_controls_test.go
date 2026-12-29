//go:build !dot && !spot

package display

import (
	"encoding/json"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraPassiveTilesOwnTheirSpace(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	if err := config.Set().Dashboard().Mode(config.DashboardTessera); err != nil {
		t.Fatal(err)
	}
	l := tessLayout()
	l.Tiles[0].O = json.RawMessage(`{"tap":"none","controls":"brightness"}`)
	n := 3
	l.Tiles = append(l.Tiles, tessera.Tile{I: 3, Slot: &n, Entity: "screen.page_1", State: "ok", O: json.RawMessage(`{"tap":"none"}`)})
	l.Begin.Tiles = len(l.Tiles)
	tessera.Preview(l, 4, 2)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	previous := tessAssist
	turns := 0
	tessAssist = func() { turns++ }
	t.Cleanup(func() { tessAssist = previous })
	calls := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, show8Wide, show8High)))
	v, _ := tessera.Current()
	r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, tessera: v, tessOn: true})
	d := &Display{r: r, poke: make(chan struct{}, 1), tessPage: 1}
	for _, x := range []int{show8Wide / 8, show8Wide / 2, show8Wide * 7 / 8} {
		y := show8High / 3
		if z := d.tileAt(x, y); z == nil || z.tess != 0 || z.adjust != nil {
			t.Errorf("bad passive zone at %d", x)
		}
		d.tessTap(x, y)
		d.tessHold(x, y)
		d.tileHeld()
		d.tessRelease(x, y)
	}
	if d.colorOpen() || d.tessPage != 1 || turns != 0 || len(calls()) != 0 {
		t.Error("inert tile reacted to tap or hold")
	}
	d.tessTap(show8Wide/2, show8High*3/4)
	if turns != 1 {
		t.Error("blank cell no longer starts Assist")
	}
}
