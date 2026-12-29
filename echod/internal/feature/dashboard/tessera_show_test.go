//go:build !dot && !spot

package dashboard

import (
	"errors"
	"path/filepath"
	"testing"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

func TestShowTesseraPageAction(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	f := pickerFeature()
	for _, a := range f.Actions() {
		if a.Name == "show_page" {
			t.Fatal("show_page offered with Tessera off")
		}
	}
	if err := config.Set().Tessera().On(true); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Dashboard().Mode(config.DashboardDrawn); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Dashboard().Path("dash/day"); err != nil {
		t.Fatal(err)
	}
	var raised int
	t.Cleanup(f.Asked.Listen(func(up bool) {
		if up {
			raised++
		}
	}))
	f.SelectTesseraPage = func(ref string) error {
		if ref == "Kitchen #1" || ref == "2" {
			return nil
		}
		return errors.New("unknown page")
	}
	if runShow(t, f, "missing", "tessera") == nil || raised != 0 || f.ActiveMode() != config.DashboardDrawn {
		t.Fatal("failed request took over the screen")
	}
	if err := runShow(t, f, "Kitchen #1", "tessera"); err != nil || raised != 1 || !f.Secondary() {
		t.Fatalf("failed to open a named page: %v", err)
	}
	a := findAction(t, f, "show_page")
	if len(a.Args) != 1 || a.Args[0].Name != "page" || a.Args[0].Type != esphome.ArgString {
		t.Fatal("incompatible show_page schema")
	}
	call, err := esphome.NewCall(map[string]any{"page": "2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(call); err != nil || raised != 2 || f.ActivePath() != "dash/day" {
		t.Fatalf("page action: %v, asked %d, path %q", err, raised, f.ActivePath())
	}
	f.ClearOverride()
	if f.ActiveMode() != config.DashboardDrawn || f.ActivePath() != "dash/day" {
		t.Fatal("saved settings changed")
	}
	if err := config.Set().Dashboard().Mode(config.DashboardTessera); err != nil {
		t.Fatal(err)
	}
	if err := runShow(t, f, "missing", ""); err == nil || raised != 2 {
		t.Fatal("saved Tessera mode accepted a missing page")
	}
}
