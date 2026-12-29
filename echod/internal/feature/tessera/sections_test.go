package tessera

import (
	"encoding/json"
	"strings"
	"testing"
)

func sectionReceiver(t *testing.T) (*Receiver, *[]*Layout) {
	t.Helper()
	r, saved := newTestReceiver(t)
	r.caps.columns, r.caps.rows = 4, 3
	hello(t, r)
	r.Receive(layoutMessages(rev1)[0])
	return r, saved
}

func TestTesseraSectionsFollowTheLayout(t *testing.T) {
	r, saved := sectionReceiver(t)
	wire := `"op":"page","p":0,"sections":[[0,0,1,1,983568,"Lamps","Morning",1],[1,0,3,1,"","Garden","14°",3]]`
	if a := r.Receive(packet(2, rev1, wire)); a.Status != StatusLoading {
		t.Fatal(a)
	}
	for _, msg := range layoutMessages(rev1)[2:] {
		r.Receive(msg)
	}
	if len(*saved) != 1 {
		t.Fatal("could not commit page")
	}
	original := r.Layout()
	got := Place(original, 4, 3).Pages[0]
	if len(got.Sections) != 2 || got.Sections[0].Icon == "" || got.Sections[0].InvertTiles || !got.Sections[0].Contrast || !got.Sections[1].InvertTiles || got.Sections[1].Summary != "14°" || got.Sections[1].Title != "Garden" {
		t.Fatalf("section view %+v", got.Sections)
	}
	got.Sections[1].Title = "alias"
	if original.Pages[0].Sections[1].Title != "Garden" {
		t.Fatal("view changed layout")
	}
	draws := 0
	r.drawn = func() { draws++ }
	for i := range 2 {
		if a := r.Receive(packet(8+i, rev1, `"op":"sums","p":0,"t":["Evening",""]`)); a.Status != StatusSynced {
			t.Fatal(a)
		}
	}
	if len(*saved) != 1 || draws != 1 {
		t.Fatalf("got %d saves, %d refreshes", len(*saved), draws)
	}
	if a := r.Receive(packet(10, rev1, `"op":"bar","p":0,"items":[]`)); a.Status != StatusSynced {
		t.Fatal(a)
	}
	live := r.Layout()
	if live.Pages[0].Sections[0].Summary != "Evening" || live.Pages[0].Sections[1].Summary != "" || original.Pages[0].Sections[0].Summary != "Morning" {
		t.Fatal("summary update lost or mutated an older snapshot")
	}
	kept := live.forDisk()
	b, err := json.Marshal(kept)
	if err != nil || strings.Contains(string(b), "Evening") || !strings.Contains(string(b), "Garden") || !kept.refresh || live.Pages[0].Sections[0].Summary != "Evening" {
		t.Fatal("persisted live values or lost the title")
	}
	next, _ := newTestReceiver(t)
	next.caps.columns, next.caps.rows = 4, 3
	next.Restore(kept)
	if next.Layout() == nil || next.Layout().Pages[0].Sections[0].Summary != "" {
		t.Fatal("restore did not retain sanitized sections")
	}
	hello(t, next)
	if a := next.Receive(layoutMessages(rev1)[0]); a.Status != StatusLoading {
		t.Fatal("must ask for fresh summaries", a)
	}
}

func TestTesseraSectionValidationIsAtomic(t *testing.T) {
	for _, bad := range []string{`null`, `"none"`, `[null]`, `[[0,0,1,1,""]]`, `[[0,0,1,1,""," "]]`, `[[0,0,1,1,"","A",null]]`,
		`[[0,0,1,1,"","A","",2]]`, `[[0,0,1,1,"","A","",4]]`, `[[0,0,1,1,"","A","",8]]`, `[[null,0,1,1,"","A"]]`,
		`[[-1,0,1,1,"","A"]]`, `[[3,0,2,1,"","A"]]`, `[[0,2,1,2,"","A"]]`, `[[0,0,2,1,"","A"],[1,0,1,1,"","B"]]`,
		`[[0,0,1,1,"","` + strings.Repeat("°", 25) + `"]]`, "[" + strings.Repeat(`[0,0,1,1,"","A"],`, 16) + `[0,0,1,1,"","B"]]`} {
		r, _ := sectionReceiver(t)
		a := r.Receive(packet(2, rev1, `"op":"page","p":0,"sections":`+bad))
		if a.Status != errSections || r.pending.gotPages[0] {
			t.Errorf("%s: %+v", bad, a)
		}
	}
	for _, bad := range []string{`"t":["x","b"]`, `"p":4,"t":["x","b"]`, `"p":0,"t":["x"]`, `"p":0,"t":["x",null]`, `"p":0,"t":["x",{}]`, `"p":0,"t":["x","` + strings.Repeat("°", 25) + `"]`} {
		r, _ := sectionReceiver(t)
		r.Receive(packet(2, rev1, `"op":"page","p":0,"sections":[[0,0,1,1,"","A","a"],[1,0,3,1,"","B"]]`))
		for _, msg := range layoutMessages(rev1)[2:] {
			r.Receive(msg)
		}
		a := r.Receive(packet(8, rev1, `"op":"sums",`+bad))
		if a.Status != errSections || r.Layout().Pages[0].Sections[0].Summary != "a" {
			t.Errorf("%s: %+v", bad, a)
		}
	}
}

func TestTesseraSectionsRejectAStraddlingTile(t *testing.T) {
	r, _ := sectionReceiver(t)
	if a := r.Receive(packet(2, rev1, `"op":"page","p":0,"sections":[[0,0,2,1,"","A"]]`)); a.Status != StatusLoading {
		t.Fatal(a)
	}
	for _, msg := range layoutMessages(rev1)[2:6] {
		r.Receive(msg)
	}
	if a := r.Receive(layoutMessages(rev1)[6]); a.Status != errInvalid || r.Layout() != nil {
		t.Fatal(a)
	}
}
