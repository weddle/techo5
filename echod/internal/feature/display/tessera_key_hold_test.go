//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraKeyboardRepeatCancellation(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	const id = "text.note"
	l := tessOneControl(id, "Café", `{"mode":"text"}`, "{}", "")
	tessera.Preview(l, 4, 3)
	if !tessera.OpenPanel(0, id, l.Rev) {
		t.Fatal("text panel unavailable")
	}
	v, _ := tessera.Current()
	// Only the synthetic frame is editable. A restore cannot send a key.
	v.Panel.Editor = &tessera.Editor{Value: "Café", Cursor: len("Café")}
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	draw := func() { r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now()) }
	draw()
	zones, _ := r.dash()
	var erase image.Rectangle
	for _, z := range zones {
		if z.ctl == "edit:del" {
			erase = z.r
		}
	}
	if erase.Empty() {
		t.Fatal("no backspace")
	}
	for _, tc := range []string{"lift outside", "cross and return", "move", "finger up", "sleep", "sheet", "new press", "view", "overlay", "lost lift", "left edge", "no reply"} {
		t.Run(tc, func(t *testing.T) {
			at := erase.Min.Add(erase.Max).Div(2)
			if tc == "cross and return" {
				at.X = erase.Min.X
			}
			d := &Display{r: r, poke: make(chan struct{}, 1), on: true, dashShowing: true, dashHolds: true}
			d.pageShown = pageID{phase: "idle", dash: true, dashSheet: true}
			d.press = pressState{set: true, down: true, at: at, page: d.pageShown, seq: 7, since: time.Now()}
			d.tessHold(at.X, at.Y)
			d.dashDrag.held = true
			key := d.dashDrag.tile
			if key == nil || key.ctl != "edit:del" || d.tessRepeatHold(key) {
				t.Fatal("restored keyboard armed")
			}
			ticks, stops := 0, 0
			var next func()
			after := func(f func()) func() { next = f; return func() { stops++ } }
			// Substitute the draft's local erase callback. Exercise the real
			// finger, current-zone, page and timer cancellation path.
			step := func() bool { ticks++; return tc != "left edge" || ticks < 2 }
			if !d.repeatTessKey(key, step, 24, after) || ticks != 1 || next == nil {
				t.Fatal("first tick")
			}
			draw()
			switch tc {
			case "lift outside":
				d.tessRelease(erase.Min.X-1, at.Y)
			case "cross and return":
				d.tessMove(erase.Min.X-1, at.Y)
				d.tessMove(at.X, at.Y)
			case "move":
				d.tessMove(at.X+72, at.Y)
			case "finger up":
				d.fingerDown(false)
			case "sleep":
				d.on = false
			case "sheet":
				d.dashFan = &fanSheet{}
			case "new press":
				d.press.seq++
			case "view":
				original := d.pageShown
				d.pressNow(pageID{phase: "listening"}, time.Now())
				d.pressNow(original, time.Now())
			case "overlay":
				d.dashHolds = false
			case "lost lift":
				d.pressNow(d.pageShown, d.press.since.Add(pressMax))
			}
			for n := 0; next != nil && n < 30; n++ {
				tick := next
				next = nil
				tick()
			}
			want := 1
			if tc == "left edge" {
				want = 2
			}
			if tc == "no reply" {
				want = 24
			}
			if ticks != want || next != nil || tc == "lift outside" && stops != 1 {
				t.Fatalf("got %d steps, %d stops", ticks, stops)
			}
		})
	}
}
