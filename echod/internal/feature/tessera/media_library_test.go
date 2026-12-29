//go:build !dot && !spot

package tessera

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const libraryPlayer = "media_player.den"
const libraryInput = `"entity":"media_player.den","state":"idle","a":{},"x":{"lb":1}`
const libraryRoot = `"op":"browse","e":"media_player.den","view":1,"f":0,"i":0,"n":1,"t":"Music","c":2,"k":[[11,"Test album",15,"F0025"],[13,"Singles",2,"F024B"]]`

func TestTesseraBrowseScope(t *testing.T) {
	s := inputFixture(t, true, libraryInput)
	if slices.Contains(s.recv.answer(StatusSynced).Features, "media_library") || PlayerBrowser(0, libraryPlayer, rev1) != nil {
		t.Fatal("unkeyed browsing")
	}
	keyedLampPeer(t, 1)
	s = inputFixture(t, false, libraryInput)
	if slices.Contains(s.recv.answer(StatusSynced).Features, "media_library") || PlayerBrowser(0, libraryPlayer, rev1) != nil {
		t.Fatal("browser without opt-in")
	}
	for _, fixture := range []string{
		libraryInput + `,"o":{"tap":"none"}`,
		libraryInput + `,"o":{"display":"watch"}`,
		libraryInput + `,"o":{"display":"favorite"}`,
		strings.Replace(libraryInput, "idle", "unavailable", 1),
		strings.Replace(libraryInput, `"lb":1`, `"lb":0`, 1),
	} {
		inputFixture(t, true, fixture)
		if PlayerBrowser(0, libraryPlayer, rev1) != nil {
			t.Fatal("player not eligible", fixture)
		}
	}
	s = inputFixture(t, true, libraryInput)
	if !slices.Contains(s.recv.answer(StatusSynced).Features, "media_library") || PlayerBrowser(0, libraryPlayer, rev1) == nil ||
		PlayerBrowser(1, libraryPlayer, rev1) != nil || PlayerBrowser(0, libraryPlayer, "old") != nil || PlayerBrowser(0, "media_player.other", rev1) != nil {
		t.Fatal("wrong player or layout")
	}
}

func TestTesseraBrowseFolders(t *testing.T) {
	keyedLampPeer(t, 1)
	var events []component.Event
	defer component.Fire.Listen(func(e component.Event) { events = append(events, e) })()
	direct := calls(t)
	s := inputFixture(t, true, libraryInput)
	b := PlayerBrowser(0, libraryPlayer, rev1)
	b.Move(0, BrowseRoot, 0)
	if len(events) != 1 || events[0].Name != "esphome.screen_browse" {
		t.Fatal(events)
	}
	d := events[0].Data
	if d["view"] != "1" || d["folder"] != "0" || d["page"] != "0" || d["entity"] != libraryPlayer || d["inbox"] != managerInbox || d["session"] != session || d["rev"] != rev1 {
		t.Fatal("incomplete scope")
	}
	seq := 4
	send := func(body string) {
		seq++
		if a := s.recv.Receive(packet(seq, rev1, body)); a.Status != StatusSynced {
			t.Fatal(a.Status)
		}
	}
	for _, bad := range []string{strings.Replace(libraryRoot, `"view":1`, `"view":9`, 1), strings.Replace(libraryRoot, "den", "other", 1), strings.Replace(libraryRoot, `"f":0`, `"f":3`, 1), strings.Replace(libraryRoot, "[11,", "[0,", 1), strings.Replace(libraryRoot, "15,", "32,", 1), strings.Replace(libraryRoot, `"c":2`, `"c":49`, 1)} {
		send(bad)
		if p, ok := b.View(); !ok || p == nil || !p.Loading {
			t.Fatal("accepted malformed or unrelated browse response")
		}
	}
	send(libraryRoot)
	p, ok := b.View()
	if !ok || p == nil || p.Loading || len(p.Items) != 2 || !p.Items[0].Playing || !p.Items[0].Expand || !p.Items[0].Play || p.Items[1].Icon != "folder" {
		t.Fatalf("folder %+v", p)
	}
	if !p.Items[0].Pictured || p.Items[1].Pictured {
		t.Fatal("lost per-item picture hint")
	}
	p.Items[0].token = 99
	b.Move(p.ID, BrowseInside, 0)
	if len(events) != 2 || events[1].Data["folder"] != "11" {
		t.Fatal("hold must expand")
	}
	b.Move(p.ID, BrowseChoose, 0)
	send(libraryRoot)
	if p, _ = b.View(); !p.Loading || len(events) != 2 {
		t.Fatal("stale selection")
	}
	send(fmt.Sprintf(`"op":"browse","e":"media_player.den","view":%d,"f":11,"i":0,"n":1,"t":"Album","c":1,"k":[[21,"Track",1,"F0387"]]`, p.ID))
	p, _ = b.View()
	b.Move(p.ID, BrowseBack, 0)
	if p, _ = b.View(); p.Title != "Music" || p.ID == 1 {
		t.Fatal("lost parent")
	}
	b.Move(1, BrowseChoose, 0)
	b.Move(p.ID, BrowseChoose, 0)
	b.Move(p.ID, BrowseChoose, 0)
	if len(events) != 3 || events[2].Name != "esphome.screen_play" || events[2].Data["item"] != "11" || events[2].Data["entity"] != libraryPlayer || len(direct()) != 0 {
		t.Fatal("expected one opaque play request", events)
	}
	body, _ := json.Marshal(s.recv.Layout())
	if strings.Contains(string(body), "Test album") {
		t.Fatal("private library title leaked into the layout")
	}
}

func TestTesseraBrowsePictureOnly(t *testing.T) {
	keyedLampPeer(t, 1)
	var events []component.Event
	defer component.Fire.Listen(func(e component.Event) { events = append(events, e) })()
	direct := calls(t)
	s := inputFixture(t, true, libraryInput)
	b := PlayerBrowser(0, libraryPlayer, rev1)
	b.Move(0, BrowseRoot, 0)
	if a := s.recv.Receive(packet(5, rev1, strings.Replace(libraryRoot, "15,", "4,", 1))); a.Status != StatusSynced {
		t.Fatal(a.Status)
	}
	p, ok := b.View()
	if !ok || p == nil || len(p.Items) != 2 || !p.Items[0].Pictured {
		t.Fatal("missing picture hint")
	}
	b.Move(p.ID, BrowseChoose, 0)
	b.Move(p.ID, BrowseInside, 0)
	if len(events) != 1 || events[0].Name != "esphome.screen_browse" || len(direct()) != 0 {
		t.Fatal("picture flag granted an action")
	}
}

func TestTesseraBrowsePagingAndTimeout(t *testing.T) {
	keyedLampPeer(t, 1)
	s := inputFixture(t, true, libraryInput)
	b := PlayerBrowser(0, libraryPlayer, rev1)
	b.Move(0, BrowseRoot, 0)
	s.recv.expireBrowse(1)
	p, ok := b.View()
	if !ok || p == nil || !p.Failed || p.Loading {
		t.Fatal("missing timeout")
	}
	b.Move(p.ID, BrowseRetry, 0)
	s.recv.Receive(packet(5, rev1, libraryRoot))
	if p, _ = b.View(); !p.Loading || p.ID == 1 {
		t.Fatal("late answer replaced retry")
	}
	r := strings.Replace(libraryRoot, `"n":1,"t":"Music","c":2`, `"n":2,"t":"Music","c":3`, 1)
	s.recv.Receive(packet(6, rev1, strings.Replace(r, `"view":1`, fmt.Sprintf(`"view":%d`, p.ID), 1)))
	old := p.ID
	b.Move(old, BrowseChoose, 0)
	p, _ = b.View()
	if p == nil || p.ID == old || p.Loading {
		t.Fatal("a touch while loading selected a new row")
	}
	b.Move(p.ID, BrowseStep, 1)
	if p, _ = b.View(); p.First != 1 || p.Loading {
		t.Fatal("local page")
	}
	b.Move(p.ID, BrowseStep, 1)
	if p, _ = b.View(); p.Page != 1 || !p.Loading {
		t.Fatal("remote page")
	}
	s.recv.expireBrowse(old)
	if p, _ = b.View(); !p.Loading {
		t.Fatal("old timeout")
	}
	s.recv.Receive(packet(7, rev1, fmt.Sprintf(`"op":"browse","e":"media_player.den","view":%d,"f":0,"i":1,"n":2,"t":"Music","c":3,"k":[[22,"Final",1,"F0387"]]`, p.ID)))
	if p, _ = b.View(); p.Items[0].Title != "Final" {
		t.Fatal("second page")
	}
}

func TestTesseraBrowseRevocation(t *testing.T) {
	keyedLampPeer(t, 1)
	for _, why := range []string{"expired", "disabled", "hello", "peer", "reload"} {
		t.Run(why, func(t *testing.T) {
			s := inputFixture(t, true, libraryInput)
			b := PlayerBrowser(0, libraryPlayer, rev1)
			b.Move(0, BrowseRoot, 0)
			s.recv.Receive(packet(5, rev1, libraryRoot))
			p, _ := b.View()
			played := false
			defer component.Fire.Listen(func(e component.Event) { played = true })()
			switch why {
			case "expired":
				s.recv.manager.seen = time.Now().Add(-2 * managerGrace)
			case "disabled":
				s.recv.managerEnabled(false)
			case "hello":
				hello(t, s.recv)
			case "peer":
				keyedLampPeer(t, 2)()
			case "reload":
				inputFixture(t, true, libraryInput)
			}
			b.Move(p.ID, BrowseChoose, 0)
			if p, ok := b.View(); p != nil || ok || played {
				t.Fatal("revoked item played")
			}
		})
	}
}

func TestTesseraBrowseReverseAcrossPackets(t *testing.T) {
	keyedLampPeer(t, 1)
	s := inputFixture(t, true, libraryInput)
	b := PlayerBrowser(0, libraryPlayer, rev1)
	b.Move(0, BrowseRoot, 0)
	seq := 4
	respond := func(page int) *BrowsePage {
		t.Helper()
		p, _ := b.View()
		if p == nil || !p.Loading || p.Page != page {
			t.Fatal("missing request", page)
		}
		rows := `[[10,"One",1,""],[20,"Two",1,""],[30,"Three",1,""],[40,"Four",1,""],[50,"Five",1,""],[60,"Six",1,""]]`
		if page != 0 {
			rows = `[[70,"Seven",1,""]]`
		}
		seq++
		body := fmt.Sprintf(`"op":"browse","e":"media_player.den","view":%d,"f":0,"i":%d,"n":2,"t":"Music","c":7,"k":%s`, p.ID, page, rows)
		s.recv.Receive(packet(seq, rev1, body))
		p, _ = b.View()
		if p == nil || p.Failed || p.Loading {
			t.Fatal("invalid answer")
		}
		return p
	}
	p := respond(0)
	b.Move(p.ID, BrowseStep, 4)
	p, _ = b.View()
	if p.First != 4 {
		t.Fatal("local advance", p.First)
	}
	b.Move(p.ID, BrowseStep, 4)
	p = respond(1)
	b.Move(p.ID, BrowseStep, -4)
	p, _ = b.View()
	s.recv.expireBrowse(p.ID)
	p, _ = b.View()
	b.Move(p.ID, BrowseRetry, 0)
	p = respond(0)
	if p.First != 4 || p.Items[p.First].Title != "Five" {
		t.Fatal("previous should reach the last local group", p.First)
	}
	// A wider screen may now have room for the whole first group.
	b.Move(p.ID, BrowseStep, -6)
	p, _ = b.View()
	if p.First != 0 || p.Loading {
		t.Fatal("lost the beginning of the first packet", p)
	}
}
