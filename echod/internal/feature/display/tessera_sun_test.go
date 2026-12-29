//go:build !dot && !spot

package display

import (
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraSunCard(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	got := tessCalls(t)
	const id = "sun.sun"
	for _, x := range []string{"", `{"rise":"07:14","set":"19:40"}`, `{"rise":"","set":"19:40"}`} {
		l := tessOneControl(id, "above_horizon", "{}", `{"display":"sunpath"}`, x)
		tessera.Preview(l, 4, 3)
		if !tessera.OpenPanel(0, id, l.Rev) {
			t.Fatal("missing sun card")
		}
		checkComfortSizes(t, []string{"panel-close"})
		tessera.PanelNav(0, id, l.Rev, "panel-close")
	}
	if len(got()) != 0 {
		t.Fatal("unexpected service")
	}
}
