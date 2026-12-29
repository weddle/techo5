//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

const remotePadData = `{"keys":["DPAD_UP","DPAD_DOWN","DPAD_LEFT","DPAD_RIGHT","DPAD_CENTER","BACK","HOME","MEDIA_PLAY_PAUSE","VOLUME_UP","VOLUME_DOWN","MUTE"]}`

func TestTesseraRemoteCardSizes(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	const attrs = `{"supported_features":4,"current_activity":"Movie","activity_list":["Movie","Music","Sports","Radio","Video","News","Kitchen","Games"]}`
	for _, size := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {320, 240}, {600, 600}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {768, 1280}, {800, 1280}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		for _, tc := range []struct {
			a, x                 string
			commands, activities int
		}{
			{attrs, remotePadData, 11, 0},
			{attrs, `{"keys":["up","down","left","right","select","back","menu","play","","",""]}`, 8, 0},
			{attrs, "", 0, 8},
			{`{}`, "", 0, 0},
		} {
			l := tessOneControl("remote.hub", "on", tc.a, `{"tap":"detail"}`, tc.x)
			v := tessera.Place(l, 4, 3)
			v.Panel = &tessera.Panel{Tile: v.Pages[0].Tiles[0]}
			ids := map[string]image.Rectangle{}
			commands, activities := 0, 0
			for page := 0; page < 10; page++ {
				v.Panel.Page = page
				r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
				zones, _ := r.dash()
				next := false
				for j, z := range zones {
					if !z.tessPanel || z.entity != "remote.hub" || z.tessRev != v.Rev || min(z.r.Dx(), z.r.Dy()) < 28 || !z.r.In(r.dst.Bounds()) {
						t.Errorf("%v invalid %s %v", size, z.ctl, z.r)
					}
					for _, prev := range zones[:j] {
						if prev.r.Overlaps(z.r) {
							t.Errorf("%v %s overlaps %s", size, prev.ctl, z.ctl)
						}
					}
					if strings.HasPrefix(z.ctl, "command:") {
						commands++
					}
					if strings.HasPrefix(z.ctl, "activity:") {
						activities++
					}
					next = next || z.ctl == "panel-next"
					ids[z.ctl] = z.r
				}
				if !next {
					break
				}
			}
			if commands != tc.commands || activities != tc.activities || ids["power"].Empty() || ids["panel-close"].Empty() {
				t.Errorf("%v wrong keys %v", size, ids)
			}
			if commands == 11 {
				ok := ids["command:DPAD_CENTER"]
				if ids["command:DPAD_UP"].Max.Y > ok.Min.Y || ids["command:DPAD_DOWN"].Min.Y < ok.Max.Y || ids["command:DPAD_LEFT"].Max.X > ok.Min.X || ids["command:DPAD_RIGHT"].Min.X < ok.Max.X {
					t.Error("directions not centered on OK")
				}
			}
		}
	}
}

func TestTesseraRemoteSingleTap(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	l := tessOneControl("remote.hub", "on", `{}`, `{"tap":"detail"}`, remotePadData)
	tessera.Preview(l, 4, 3)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	got := tessCalls(t)
	tap := func(id string) {
		t.Helper()
		v, _ := tessera.Current()
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
		zones, _ := r.dash()
		for _, z := range zones {
			if z.tess == 1 && z.ctl == id {
				pt := z.r.Min.Add(z.r.Max).Div(2)
				d.tessTap(pt.X, pt.Y)
				return
			}
		}
		t.Fatalf("missing %s", id)
	}
	tap("")
	if !tessera.PanelOpen() || len(got()) != 0 {
		t.Fatal("opening remote executed a command")
	}
	for i, key := range []string{"DPAD_CENTER", "DPAD_UP", "BACK", "HOME", "VOLUME_UP", "MUTE", "MEDIA_PLAY_PAUSE"} {
		tap("command:" + key)
		c := got()
		if len(c) != i+1 || c[i].Service != "remote.send_command" || !c[i].Secret || c[i].Data["command"] != key || c[i].Data["entity_id"] != "remote.hub" || len(c[i].Data) != 2 || len(c[i].Templates) != 0 {
			t.Fatalf("wrong command for %s", key)
		}
	}
	tap("power")
	if c := got(); len(c) != 8 || c[7].Service != "remote.turn_off" {
		t.Fatal("power misrouted")
	}
	tap("panel-close")
	if tessera.PanelOpen() || len(got()) != 8 {
		t.Fatal("close sent a command")
	}
}

func TestTesseraRemoteRingTouchGeometry(t *testing.T) {
	ring := image.Rect(30, 20, 330, 320)
	center := ring.Inset(100)
	boxes := []image.Rectangle{center, image.Rect(130, 20, 230, 120), image.Rect(130, 220, 230, 320), image.Rect(30, 120, 130, 220), image.Rect(230, 120, 330, 220)}
	for _, tc := range []struct {
		p    image.Point
		want int
	}{
		{image.Pt(180, 170), 0}, {image.Pt(260, 60), 1}, {image.Pt(105, 290), 2},
		{image.Pt(65, 230), 3}, {image.Pt(295, 95), 4},
		{image.Pt(260, 90), -1}, {image.Pt(34, 24), -1}, {image.Pt(336, 170), -1},
	} {
		seen := -1
		for i, at := range boxes {
			z := dashTile{r: at, tessTrack: ring, tessPanel: true, ctl: "command:example"}
			if z.containsPoint(tc.p) {
				if seen >= 0 {
					t.Fatal("remote point had two commands")
				}
				seen = i
			}
			z.tessPanel = false
			if z.containsPoint(tc.p) != tc.p.In(at) {
				t.Fatal("changed native hit test")
			}
		}
		if seen != tc.want {
			t.Errorf("point %v became %d, want %d", tc.p, seen, tc.want)
		}
	}
}
