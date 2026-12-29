//go:build !dot && !spot

package display

import (
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func namedTessLayout() *tessera.Layout {
	l := tessLayout()
	l.Pages[0].ID = "0000000000000002"
	l.Pages[1].ID, l.Pages[1].Title = "0123456789abcdef", "Comfort"
	l.Pages[2].ID = "123456789abcdef0"
	return l
}

func TestTesseraPageReferences(t *testing.T) {
	v := tessera.Place(namedTessLayout(), 4, 2)
	v.Pages = append(v.Pages, tessera.PageView{Title: "2"}, tessera.PageView{Title: "COMFORT #1"})
	for ref, want := range map[string]int{
		"  comfort  ": 1, "TITLE:Comfort": 1, "comfort #1": 4,
		"0000000000000002": 0, "0123456789ABCDEF": 1, "id:123456789abcdef0": 2,
		"2": 1, "title:2": 3, "index:3": 2, "3": 2,
		"index:0": -1, "0": -1, "6": -1, "": -1, "@open": -1, "id:": -1,
		"  comf ": -1, "id:Comfort": -1, "0000000000000001": -1,
	} {
		if got := tessResolve(v, ref); got != want {
			t.Errorf("%q selected %d, want %d", ref, got, want)
		}
	}
	v.Pages[3].Title, v.Pages[3].ID = "comfort", v.Pages[0].ID
	if tessResolve(v, "Comfort") != -1 || tessResolve(v, v.Pages[0].ID) != -1 {
		t.Fatal("ambiguous page resolved")
	}
}

func TestTesseraPageSelectionAndReorder(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	d := &Display{}
	tessera.Preview(nil, 0, 0)
	if d.tessShowPage("@home") == nil {
		t.Fatal("no active layout")
	}
	l := namedTessLayout()
	tessera.Preview(l, 4, 2)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	selectPage := func(ref string, page int, ok bool) {
		t.Helper()
		err := d.tessShowPage(ref)
		var s scene
		d.tessScene(&s)
		if (err == nil) != ok || s.tessPage != page {
			t.Fatalf("%q selected %d (%v), want %d, success=%v", ref, s.tessPage, err, page, ok)
		}
	}
	selectPage("Comfort", 1, true) // before the first frame
	selectPage("missing", 1, false)
	selectPage("@next", 1, false) // detail page is hidden from ordinary swipes
	selectPage("index:3", 2, true)
	selectPage("@back", 1, true)
	selectPage("@previous", 0, true)
	selectPage("@next", 1, true)
	selectPage("Detail", 2, true)
	old := l.Rev
	// A reorder and rename cannot redirect the current view or its Back arrow.
	l.Rev = "123456789abcdef0"
	l.Pages[0], l.Pages[1] = l.Pages[1], l.Pages[0]
	l.Pages[0].P, l.Pages[1].P, l.Begin.Home, l.Pages[0].Title = 0, 1, 1, "Air"
	tessera.Preview(l, 4, 2)
	d.tessNavigate(0, old, true)
	if d.tessPage != 2 {
		t.Fatal("a stale frame changed the page")
	}
	selectPage("@back", 0, true)
	selectPage("@home", 1, true)
	selectPage("Air", 0, true)
	l.Rev = "23456789abcdef01"
	l.Pages[0].ID = "aaaaaaaaaaaaaaaa"
	tessera.Preview(l, 4, 2)
	selectPage("id:0123456789abcdef", 1, false)
}

func TestTesseraLocalNavigationReadsOnlyMetadata(t *testing.T) {
	l := namedTessLayout()
	d := dockRig(t, l)
	metadata := testing.AllocsPerRun(20, func() { tessera.Pages() })
	navigate := testing.AllocsPerRun(20, func() { d.tessNavigate(1, l.Rev, false) })
	if d.tessPage != 1 || navigate > metadata+1 {
		t.Fatalf("page %d, navigation took %.0f allocations, metadata took %.0f", d.tessPage, navigate, metadata)
	}
	d.tessNavigate(0, "previous", false)
	if d.tessPage != 1 {
		t.Fatal("accepted a key from an obsolete layout")
	}
}
