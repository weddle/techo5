package tessera

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

// The layout in force is kept on disk, so a restart does not leave the screen empty until the add-on
// notices: the add-on starts a session again after one, finds the screen holds the revision it was going
// to send, and sends only the tiles' states. It is written when a layout comes into force and when its
// titles change, never for a state: states change all day, and the add-on sends every one again after a
// restart anyway.

// Bump when adding features that change what the same editor revision sends.
// Older layouts can still be shown but require a full transaction to refresh.
const storeVersion = 2

const maskedText = "••••"

// Text entities can carry the actual password. An absent mode is private.
func (t *Tile) privateText() bool {
	switch domain(t.Entity) {
	case "text", "input_text":
		return str(attrs(t.A), "mode") != "text"
	}
	return false
}

// Subtitles and attributes may mirror the input.
func (t *Tile) protect() {
	if t.privateText() {
		if t.State != "unavailable" && t.State != "unknown" {
			t.State = maskedText
		}
		t.A, t.X, t.History = nil, nil, nil
	}
}

// The top bar is resolved separately from its tile. When Screen Manager
// includes a source index, apply the tile's privacy rule before keeping
// the reading. Opaque labels, icons and elapsed times have no such value.
func (l *Layout) protectBar(p *Page) {
	var items []json.RawMessage
	if json.Unmarshal(p.Items, &items) != nil {
		return
	}
	changed := false
	for i, raw := range items {
		var it struct {
			K, T string
			D    *int
		}
		if json.Unmarshal(raw, &it) != nil || it.K != "text" || it.T == "" || it.D == nil ||
			*it.D < 0 || *it.D >= len(l.Tiles) || !l.Tiles[*it.D].privateText() {
			continue
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil {
			continue
		}
		delete(fields, "T")
		fields["t"], _ = json.Marshal(maskedText)
		items[i], _ = json.Marshal(fields)
		changed = true
	}
	if changed {
		p.Items, _ = json.Marshal(items)
	}
}

func (l *Layout) protectBars() {
	for i := range l.Pages {
		l.protectBar(&l.Pages[i])
	}
}

// Persist geometry and labels for these tiles, never a calendar agenda, text
// value, alarm status or location. Wait for current data after a restart.
func (l *Layout) forDisk() *Layout {
	saved := *l
	// Resolved bar values carry no source entity or mode. Keep positions
	// for bar_value updates, but never cache these values on flash.
	saved.Pages = slices.Clone(l.Pages)
	for i := range saved.Pages {
		// Section titles are configuration. Their summaries are live HA values.
		if list := saved.Pages[i].Sections; len(list) != 0 {
			list = slices.Clone(list)
			for j := range list {
				list[j].Summary = ""
			}
			saved.Pages[i].Sections = list
			saved.refresh = true
		}
		var items []json.RawMessage
		if json.Unmarshal(saved.Pages[i].Items, &items) != nil || len(items) == 0 {
			continue
		}
		for j, raw := range items {
			var it struct{ K, T string }
			if json.Unmarshal(raw, &it) != nil || it.K == "text" || it.K == "ago" || it.T == "text" || it.T == "ago" || string(raw) == "{}" {
				items[j] = json.RawMessage("{}")
				saved.refresh = true
			}
		}
		saved.Pages[i].Items, _ = json.Marshal(items)
	}
	saved.Tiles = slices.Clone(l.Tiles)
	for i := range saved.Tiles {
		t := &saved.Tiles[i]
		t.takeMembers(0)
		t.instrument = nil
		t.playerFrame = 0
		if t.forgetLightSettings() {
			saved.refresh = true
		}
		switch domain(t.Entity) {
		case "calendar", "todo", "text", "input_text", "person", "device_tracker", "alarm_control_panel", "lock", "vacuum", "media_player":
		default:
			if t.Bar != 1 && t.Entity != "screen.text" && t.Entity != "screen.map" {
				continue
			}
		}
		t.State, t.A, t.X, t.History = "unavailable", nil, nil, nil
		saved.refresh = true
	}
	return &saved
}

type stored struct {
	Version int     `json:"version"`
	Layout  *Layout `json:"layout"`
}

// Save writes l to path, through a temporary file so a reader never finds half of it. The file is
// flushed before the rename and the folder after it, as the settings are (config/store.go): otherwise a
// power cut soon after can leave the new name with nothing in it.
func Save(path string, l *Layout) error {
	if l == nil {
		return errors.New("no layout")
	}
	b, err := json.Marshal(stored{Version: storeVersion, Layout: l.forDisk()})
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil // folders cannot be synced there
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}

// Load reads the layout saved at path: nil and no error when there is none.
func Load(path string) (*Layout, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s stored
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.Version < 1 || s.Version > storeVersion {
		return nil, fmt.Errorf("layout file version %d, want %d", s.Version, storeVersion)
	}
	if s.Layout != nil {
		s.Layout = s.Layout.forDisk()
		s.Layout.refresh = s.Layout.refresh || s.Version < storeVersion
	}
	return s.Layout, nil
}
