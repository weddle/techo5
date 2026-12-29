package tessera

import (
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
	"github.com/HuskerMinion/techo5/echod/internal/lib/mdi"
)

// What the screen draws, worked out from the layout in force: each page's tiles placed on the cells of
// the grid, and each tile in words and an icon, the way the Show's drawn dashboard puts its own. Nothing
// here draws; the display does, in its own look (display/tessera.go). The add-on names roles - a size, an
// icon, a background swatch - and the screen chooses how they look.

// View is the layout as the screen shows it.
type View struct {
	Navigation    config.TesseraNavigation
	Clock24h      bool
	Rev           string
	Title         string
	Columns, Rows int
	Home          int
	Pages         []PageView
	Panel         *Panel
	FeedStale     bool // an unconfirmed or expired display feed, independent of action permissions
}

// PageView is one page: its title, whether it is a detail page left out of the swipes and the dots, its
// tiles where they sit, and its top bar.
type PageView struct {
	ID          string
	Icon        string
	HomeControl bool
	Title       string
	Excluded    bool
	Dock        *bool // absent on older layouts, false hides a page only from the chooser
	Tiles       []Placed
	Bar         []BarItem
	Sections    []Section
	BarSet      bool // includes an explicitly empty list
}

// navigation is shared by the drawn page and by lightweight page queries.
// Returned views must not expose a writable pointer into the receiver.
func (p Page) navigation() PageView {
	v := PageView{ID: p.ID, Title: p.Title, HomeControl: p.HomeControl, Excluded: p.Excluded}
	if p.Dock != nil {
		v.Dock = new(*p.Dock)
	}
	return v
}

func (l *Layout) navigation() []PageView {
	if len(l.Pages) == 0 {
		return nil
	}
	pages := make([]PageView, len(l.Pages))
	for i, p := range l.Pages {
		pages[i] = p.navigation()
	}
	return pages
}

// Placed is one tile on a page: the cells it covers, counted from the top left, and what it shows.
type Placed struct {
	Numbers              NumberFormat `json:"-"`
	Clock24h             bool
	Labels               LabelPaging `json:"-"`
	I                    int         // its place in the layout, for a tap to name it
	Col, Row, Cols, Rows int
	FullPage             bool `json:"-"` // an explicit full-page style, not simply a large span

	Entity, Name string
	Display      string // chosen layout, independent of any extra data supplied
	State        string // its state, as Home Assistant names it
	Icon         string // an mdi name
	Value        string // what it is doing, in words: "On · 60%", "21.5 °C"
	On, Gone     bool
	// Color is a light's own color while it is on, from its rgb_color, and Kelvin its white's color
	// temperature when it sends no rgb_color; zero for neither. The screen draws a lit tile in it.
	Color      color.RGBA
	Kelvin     float64
	HS         *[2]float64
	Lamp       *Lamp
	Face       *Face
	Instrument *Instrument `json:"-"`
	// Reading is a tile whose value is the point of it, a sensor's: drawn large.
	Reading bool
	// Background is the swatch the layout gave the tile (red, orange, yellow, green, mint, blue, purple,
	// pink, gray), empty for none.
	Background string
	// Taps is whether a tap does something; Level is a level a finger sliding along it sets.
	// Passive tiles consume touches without invoking an action or starting Assist.
	Passive, Toggle bool
	Taps            bool
	Shortcut        bool   `json:"-"` // a local page or settings shortcut, for drawing only
	TapService      string `json:"-"` // the operation under the tile body, if any
	Level           *Level
	// Detail is a tile whose tap opens its card, the sheet a long press opens, rather than doing what it
	// is for: a thermostat's, and any the layout says so of.
	Detail bool
	// Confirm is a tile a tap has asked to be sure about: a lock a second tap unlocks.
	Confirm  bool
	Feedback ActionFeedback
	// A manager action needs the same live generation as the hit zone.
	PressGrant   uint64
	ConfirmPress bool
	Button       *ButtonStyle
	// Days holds the chosen forecast in the sender's order. Hourly
	// distinguishes the time labels from already localized weekdays.
	Days    []Day
	Hourly  bool
	Weather *WeatherCard `json:"-"`
	// Graph holds the supplied history of a graph, ring meter or sensor
	// widget, oldest first and NaN wherever no sample was reported.
	Graph []float64
	// Controls are the rows of controls the add-on says the card draws, in order: setpoint and mode
	// for a thermostat, volume and playback for a player, buttons and position for a cover, brightness
	// for a light, speed for a fan. Only those drawn here are kept.
	Controls []string
	ControlData
	// Modes are a thermostat's modes, for its mode row; Volume is a player's, from 0 to 1, or -1.
	Modes  []string
	Volume float64
	Media  *Playback
	// Picture is a camera's tile that shows its picture (the layout's display live) rather than its
	// icon: Whole for all of the picture rather than the tile filled, Bare for no name on it, Refresh
	// between one snapshot and the next, zero for the screen's own pace.
	Picture, Whole, Bare bool
	Refresh              time.Duration
	// Cover names the cover of what a player plays or has stopped on, as it is now: the mark the add-on
	// sends with the picture, which changes when the picture does. Empty for no cover. The screen
	// fetches the picture itself, through Home Assistant's proxy for the player.
	Cover string
	// Plugin and PluginTile are a plugin tile's plugin and tile ("world_clock", "clocks"), and
	// PluginOptions its options and PluginData what the add-on fetched for it (a sensor's state, name and
	// attributes, for a tile that belongs to one); such a tile has no entity behind it.
	Plugin, PluginTile string
	PluginOptions      map[string]any
	PluginData         map[string]any
}

// Day is one entry in the daily or hourly forecast. HourOffset counts
// civil hours from the sender's midnight, including crossings into later days.
type Day struct {
	Name, Condition string
	Icon            string // an mdi name
	High, Low       float64
	HasHigh, HasLow bool
	Chance          float64
	HasChance       bool
	Rain            float64
	HasRain         bool
	HourOffset      int
	HasOffset       bool
}

// Level is a tile's level: what it is now and how far it goes.
type Level struct {
	Kind            string // brightness, position, temperature, value
	Value, Min, Max float64
	Step            float64
}

// BarItem is one item of a page's top bar.
type BarItem struct {
	Clock24h    bool
	Kind        string    // clock, analog, date, text or ago
	Text        string    // a text item's words, the unit already on them
	Icon        string    // an mdi name, or empty
	Color       string    // six hex digits, empty for the theme's
	At          time.Time // the moment an ago item counts from
	Link        *BarLink  `json:"-"`
	name, value string
}

// grid is a screen's size in pixels and the cells of a page.
type grid struct{ width, height, columns, rows int }

func (g grid) String() string {
	if dpi := screenDPI(); dpi > 0 {
		return fmt.Sprintf("%dx%d %dx%d %ddpi standard", g.width, g.height, g.columns, g.rows, dpi)
	}
	return fmt.Sprintf("%dx%d %dx%d standard", g.width, g.height, g.columns, g.rows)
}

// options is the part of a tile's options read here: its size, icon and background, what a tap does
// (auto, detail, toggle, action or none), and how far a lock's tap goes (lock_only, or the default,
// confirm, which the add-on leaves out).
type options struct {
	Size       string          `json:"size"`
	Icon       json.RawMessage `json:"icon"`
	Background json.RawMessage `json:"background"`
	Tap        string          `json:"tap"`
	Act        json.RawMessage `json:"act"`
	ButtonKey  string          `json:"bk"`
	Ask        bool            `json:"ask"`
	ButtonTap  json.RawMessage `json:"bt"`
	ButtonHold json.RawMessage `json:"bh"`
	Inline     string          `json:"inline"`
	Guard      string          `json:"guard"`
	Controls   string          `json:"controls"`
	// A sensor graph and its history panel can share the initial range.
	HistoryHours int `json:"history_hours"`
	// How a camera's tile shows its picture: display live (else its icon), fit contain (the whole
	// picture, else it fills the tile), overlay none (no name on it), refresh (seconds between pictures).
	Display   string `json:"display"`
	Flow      string `json:"flow"`
	Seconds   bool   `json:"seconds"`
	CoverLook string `json:"cover_look"`
	CoverKind string `json:"cover_kind"`
	Closes    string `json:"closes"`
	Fabric    string `json:"fabric"`
	TiltOpen  string `json:"tilt_open"`
	Fit       string `json:"fit"`
	Overlay   string `json:"overlay"`
	Refresh   int    `json:"refresh"`
	// Sub is the tile's second line as the editor set it: auto (the line worked out here), none (an
	// empty line), text:<words>, or attr:<name>, a value of the entity the add-on sends finished, in the
	// state's extras as s (#1048).
	Sub        string          `json:"sub"`
	NameScroll json.RawMessage `json:"name_scroll"`
	SubScroll  json.RawMessage `json:"sub_scroll"`
	// Plugin is a plugin tile's own options, with the defaults of its manifest.
	Plugin json.RawMessage `json:"plugin"`
}

// LabelPaging describes the two ordinary lines in a fresh view. Step is
// assigned locally to visible tiles only, never stored or sent to the owner.
type LabelPaging struct {
	Name, Value bool
	Step        int
}

func labelPaging(t Tile, o options) LabelPaging {
	// The sender removes the default "on" independently for each line.
	// Keep commands, security states, custom buttons and personal text still.
	if t.State != "unavailable" && !o.isPress(t) && o.Tap != "action" && o.Tap != "run" {
		switch domain(t.Entity) {
		case "sensor", "binary_sensor", "switch", "input_boolean", "number", "input_number",
			"select", "input_select", "light", "fan", "climate", "humidifier", "water_heater",
			"weather", "sun", "timer", "media_player":
			on := func(v json.RawMessage) bool { return len(v) == 0 || string(v) == `"on"` }
			return LabelPaging{Name: on(o.NameScroll), Value: on(o.SubScroll)}
		}
	}
	return LabelPaging{}
}

// lockOnly is the guard of a lock a tap only locks.
const lockOnly = "lock_only"

// tileOptions is a tile's options, decoded.
func tileOptions(t Tile) options {
	var o options
	if len(t.O) != 0 && json.Unmarshal(t.O, &o) != nil {
		return options{Tap: "none"}
	}
	return o
}

// barWire is a top-bar item as it comes: its kind, words, icon, color and moment.
type barWire struct {
	D json.RawMessage `json:"d"`
	K string          `json:"k"`
	T string          `json:"t"`
	I json.RawMessage `json:"i"`
	C string          `json:"c"`
	E int64           `json:"e"`
	X int64           `json:"x"`
}

// span is the cells a size covers on a grid of cols by rows: one, two side by side, two stacked, two by
// two, the whole page, or columns by rows written out ("3x2"). A size this does not know is one cell.
func span(size string, cols, rows int) (int, int) {
	w, h := 1, 1
	switch size {
	case "", "single":
	case "wide":
		w = 2
	case "tall":
		h = 2
	case "square":
		w, h = 2, 2
	case "full":
		w, h = cols, rows
	default:
		c, r, ok := strings.Cut(size, "x")
		if a, err := strconv.Atoi(c); ok && err == nil && a > 0 {
			if b, err := strconv.Atoi(r); err == nil && b > 0 {
				w, h = a, b
			}
		}
	}
	return min(w, cols), min(h, rows)
}

// view places the tiles of l on a grid of g's cells, unless the layout names a grid of its own. A tile's
// slot counts the cells of every page before its own: slot / cells is the page, and the rest is the row
// and column. A tile of the top bar alone, or a key of another tile, has no slot and is not placed.
func view(l *Layout, g grid, now time.Time, held map[int]pending) View {
	return liveView(l, g, now, held, 0)
}

func liveView(l *Layout, g grid, now time.Time, held map[int]pending, grant uint64) View {
	return livePage(l, g, now, held, grant, -1)
}

func (t *Tile) gridPage(cells int) int {
	if cells < 1 || t.Slot == nil || t.In != nil || t.Bar != 0 || *t.Slot < 0 {
		return -1
	}
	return *t.Slot / cells
}

// Only the selected page needs descriptions. Retain every page's navigation
// fields and use the original layout indices for bars, bedside keys and taps.
func livePage(l *Layout, g grid, now time.Time, held map[int]pending, grant uint64, selected int) View {
	if l == nil {
		return View{Columns: g.columns, Rows: g.rows}
	}
	cols, rows := g.columns, g.rows
	if len(l.Begin.Grid) == 2 && l.Begin.Grid[0] > 0 && l.Begin.Grid[1] > 0 && l.Begin.Grid[0] <= 9 && l.Begin.Grid[1] <= 9 {
		cols, rows = l.Begin.Grid[0], l.Begin.Grid[1]
	}
	v := View{Rev: l.Rev, Title: l.Begin.Title, Columns: cols, Rows: rows, Home: l.Begin.Home, Clock24h: l.Begin.Clock24h, Pages: l.navigation()}
	cells := cols * rows
	if selected >= len(v.Pages) {
		selected = -1
	}
	// Placed contains the whole control set, so avoid growing and copying
	// a slice of them several times. Large tiles can occupy many cells.
	count := make([]int, len(v.Pages))
	for i := range l.Tiles {
		if page := l.Tiles[i].gridPage(cells); page >= 0 && page < len(count) {
			count[page]++
		}
	}
	for i, p := range l.Pages {
		if selected >= 0 && selected != i {
			continue
		}
		page := &v.Pages[i]
		page.Icon, _ = iconName(p.Icon)
		page.Bar = barItems(p.Items, now)
		for j := range page.Bar {
			page.Bar[j].Clock24h = v.Clock24h
			page.Bar[j].bind(l, i, cells, grant)
		}
		page.BarSet = len(p.Items) != 0 && string(p.Items) != "null"
		page.Sections = slices.Clone(p.Sections)
		if count[i] > 0 {
			page.Tiles = make([]Placed, 0, count[i])
		}
	}
	lang := screenLang()
	numbers := l.Begin.numberFormat()
	for i := range l.Tiles {
		page := l.Tiles[i].gridPage(cells)
		if page < 0 || page >= len(v.Pages) || selected >= 0 && page != selected {
			continue
		}
		t := l.Tiles[i]
		local := *t.Slot % cells
		t.grant, t.numbers = grant, numbers
		o := tileOptions(t)
		w, h := span(o.Size, cols, rows)
		row, col := local/cols, local%cols
		// A tile running past the right edge or the foot is moved in, as far as it can be.
		col, row = max(min(col, cols-w), 0), max(min(row, rows-h), 0)
		p, holding := held[i]
		feedback := p.feedback(t, l.Rev, now)
		if p.request != nil {
			holding = feedback.provisional()
		} else {
			holding = holding && p.holds(t, l.Rev, now)
		}
		if holding {
			t = p.over(t)
		}
		t.protect()
		pl := describe(t, o, lang)
		if t.shortcutTile() {
			pl.showShortcut(t, o, &v, lang)
		}
		pl.Clock24h = v.Clock24h
		pl.FullPage = o.Size == "full"
		pl.Feedback = feedback
		if holding && !p.tilt && p.level != nil && pl.CoverInfo != nil && pl.Level != nil {
			// Keep the position target on the thumb. Travel artwork
			// and endpoint keys follow the actual position.
			pl.Level.Value = *p.level
		}
		if pl.Run != nil && (o.Sub == "" || o.Sub == "auto") {
			pl.showRunStatus(o, lang, now)
		}
		if holding && len(p.rooms) > 0 && pl.Robot != nil {
			pl.showRoomOrder(p.rooms)
		}
		if !pl.Gone {
			pl.Face = faceOf(t, o)
			// Only a numeric ring can use the optional trace. The sender
			// omits the meter style for its default ring.
			if f := pl.Face; f != nil && f.Meter != nil && (f.Style == "" || f.Style == "ring") && len(t.History) > 0 {
				pl.Graph = graph(t.History)
			}
			// While a pause is pending, rem can still be the full preset
			// from the running state. Wait for the new state's own times.
			if holding && p.was != t.State && pl.Face != nil && pl.Face.Kind == "timer" {
				pl.Face = nil
			}
			if domain(t.Entity) == "sun" && (o.Sub == "" || o.Sub == "auto") && (t.State == "above_horizon" || t.State == "below_horizon") {
				if rise, set := pl.Face.SunTimes(pl.Clock24h); rise != "" && set != "" {
					// Keep the reported state alongside local event times. The
					// day of the next event cannot be inferred from a clock alone.
					pl.Face.Horizon = pl.Value
					pl.Value = rise + " – " + set
				}
			}
			if t.Entity == "screen.nightstand" {
				bedsideKeys(l, i, pl.Face, lang, held, now, numbers)
			}
		}
		if plugin, tile, ok := pluginTile(t.Entity); ok {
			pl.Plugin, pl.PluginTile, pl.Taps, pl.Value, pl.On, pl.Gone = plugin, tile, false, "", false, false
			_ = json.Unmarshal(o.Plugin, &pl.PluginOptions)
			_ = json.Unmarshal(t.X, &pl.PluginData)
		}
		if (domain(t.Entity) == "camera" || domain(t.Entity) == "image") && o.Display == "live" {
			pl.Picture, pl.Whole, pl.Bare = true, o.Fit == "contain", o.Overlay == "none"
			refresh := min(30, max(o.Refresh, 0))
			if domain(t.Entity) == "image" {
				refresh = max(refresh, 5)
			}
			pl.Refresh = time.Duration(refresh) * time.Second
		}
		if holding && p.confirm && pl.Taps {
			pl.Confirm, pl.Value = true, locale.Text(lang, "tessera_tap_again_to_unlock")
			if strings.HasPrefix(p.operation, "press:") {
				pl.ConfirmPress = true
				pl.Value = locale.Text(lang, "ui_confirm")
				for _, setting := range pl.VacuumSettings {
					if p.operation == "press:"+setting.Key {
						pl.Value += " " + setting.Label
						pl.Selected = setting.Key
						break
					}
				}
				for _, c := range pl.Choices {
					if p.operation == "press:routine:"+c.Value {
						pl.Value += " " + c.Label
						pl.Selected = c.Value
						break
					}
				}
			} else if domain(t.Entity) == "cover" {
				pl.Value = locale.Text(lang, "tessera_tap_again_to_open")
			}
		}
		pl.I, pl.Col, pl.Row, pl.Cols, pl.Rows = i, col, row, w, h
		if t.instrument != nil {
			pl.Instrument = t.instrumentOf(o, pl)
		}
		// The manager can include a recent trace in the sidebar even
		// for a plain sensor. This never requests additional history.
		if !pl.Gone && o.Display == "" && len(t.History) != 0 && domain(t.Entity) == "sensor" {
			for _, block := range v.Pages[page].Sections {
				if block.Place == "widgets" && block.overlaps(col, row, w, h) {
					pl.Graph = graph(t.History)
					break
				}
			}
		}
		if bg, ok := l.Backgrounds[i]; ok {
			pl.Background = swatch(bg)
		}
		v.Pages[page].Tiles = append(v.Pages[page].Tiles, pl)
	}
	return v
}

// Place is l placed on a grid of columns by rows, as the screen draws it: for a preview, and for tests
// of what draws it.
func Place(l *Layout, columns, rows int) View {
	return view(l, grid{columns: columns, rows: rows}, time.Now(), nil)
}

// HA sends just the active items in wire order. Keep the raw positions
// on Page for bar_value updates and omit invisible entries only in the view.
// A deliberately empty page bar still counts as configured.
func barItems(raw json.RawMessage, now time.Time) []BarItem {
	if len(raw) == 0 {
		return nil
	}
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return nil
	}
	var out []BarItem
	for pos, entry := range entries {
		var w barWire
		if json.Unmarshal(entry, &w) != nil || w.X > 0 && now.Unix() >= w.X {
			continue
		}
		it := BarItem{Kind: w.K}
		switch w.K {
		case "clock", "analog", "date":
		case "text", "ago":
			var target *int
			if len(w.D) > 0 && json.Unmarshal(w.D, &target) == nil && target != nil && *target >= 0 {
				it.Link = &BarLink{Tile: *target, slot: pos}
			}
			it.Icon, _ = iconName(w.I)
			it.Color = w.C
			if w.K == "text" {
				if it.Icon == "" && strings.TrimSpace(w.T) == "" {
					continue
				}
				it.Text = w.T
			} else if w.E > 0 && w.E < 253402300800 {
				it.At = time.Unix(w.E, 0)
			}
		default:
			continue // unsupported local status or plugin
		}
		if out == nil {
			out = make([]BarItem, 0, len(entries))
		}
		out = append(out, it)
	}
	return out
}

// swatch is a background's name, empty for none and for the add-on's own choice.
func swatch(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil || s == "auto" || s == "none" {
		return ""
	}
	return s
}

// iconName is an icon as the add-on sends it - its place in the icon font, as a number or as hex digits,
// or its name - as an mdi name.
func iconName(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var n int64
	if raw[0] != '"' && json.Unmarshal(raw, &n) == nil && n > 0 {
		return mdi.Name(rune(n))
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return iconString(s)
}

func iconString(s string) (string, bool) {
	if s == "" || s == "auto" || s == "none" {
		return "", false
	}
	if v, err := strconv.ParseUint(strings.TrimPrefix(strings.ToUpper(s), "U+"), 16, 32); err == nil && v >= 0xF0000 {
		return mdi.Name(rune(v))
	}
	if _, ok := mdi.Rune(s); ok {
		return strings.TrimPrefix(s, "mdi:"), true
	}
	return "", false
}

// chosenSub is the second line the editor chose for a tile, and whether it chose one: none is an empty
// line on purpose, text:<words> those words, attr:<name> the line the add-on worked out and sent in the
// extras (x.s). Auto, or nothing, leaves the line worked out here, and so does a value that is a moment in
// time, which comes as seconds (x.sm). A reading's value is the reading itself, so the caller
// leaves a reading's tile as it is.
func chosenSub(choice string, raw json.RawMessage) (string, bool) {
	switch {
	case choice == "none":
		return "", true
	case strings.HasPrefix(choice, "text:"):
		return strings.TrimPrefix(choice, "text:"), true
	case strings.HasPrefix(choice, "attr:"):
		x := attrs(raw)
		if _, at := num(x, "sm"); !at {
			return str(x, "s"), true
		}
	}
	return "", false
}

// attrs is a tile's attributes, decoded.
func attrs(raw json.RawMessage) map[string]any {
	if len(raw) == 0 || string(raw) == `{}` {
		return map[string]any{}
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return map[string]any{}
	}
	return m
}

func num(a map[string]any, key string) (float64, bool) {
	v, ok := a[key].(float64)
	return v, ok && !math.IsNaN(v)
}

// lightColor is a light's color as Home Assistant gives it, rgb_color, which it works out for a white
// too; else, for a light that sends only its white, color_temp_kelvin.
func lightColor(a map[string]any) (color.RGBA, float64) {
	if rgb, ok := a["rgb_color"].([]any); ok && len(rgb) == 3 {
		var c [3]uint8
		whole := true
		for i, v := range rgb {
			f, ok := v.(float64)
			if !ok || math.IsNaN(f) {
				whole = false
				break
			}
			c[i] = uint8(math.Round(max(0, min(255, f))))
		}
		if whole {
			return color.RGBA{c[0], c[1], c[2], 255}, 0
		}
	}
	return color.RGBA{}, float64(activeWhite(a))
}

func str(a map[string]any, key string) string {
	s, _ := a[key].(string)
	return s
}

// pluginTile is the plugin and tile of a plugin tile's entity ("plugin:world_clock.clocks").
func pluginTile(entity string) (plugin, tile string, ok bool) {
	rest, ok := strings.CutPrefix(entity, "plugin:")
	if !ok {
		return "", "", false
	}
	plugin, tile, ok = strings.Cut(rest, ".")
	return plugin, tile, ok && plugin != "" && tile != ""
}

// domain is an entity's domain: "light" for light.kitchen.
func domain(entity string) string {
	d, _, _ := strings.Cut(entity, ".")
	return d
}

// PageOf is the page a Tessera navigation tile goes to, counted from 0: Tessera sends one as the entity
// screen.page_N, N counted from 1 (#376).
func PageOf(entity string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(entity, "screen.page_"))
	if err != nil || n < 1 || !strings.HasPrefix(entity, "screen.page_") {
		return 0, false
	}
	return n - 1, true
}

// describe is a tile in words, in the screen's language lang, and an icon, and what a finger can do to
// it.
func describe(t Tile, o options, lang string) Placed {
	numbers := t.numbers
	d := domain(t.Entity)
	a := attrs(t.A)
	var media map[string]any
	if d == "media_player" {
		// The tile, cover and player share this report for this draw only.
		media = attrs(t.X)
		if artist := str(media, "artist"); artist != "" && str(a, "media_artist") == "" {
			a["media_artist"] = artist
		}
	}
	p := Placed{Entity: t.Entity, Name: t.Name, Display: o.Display, Background: swatch(o.Background), Numbers: numbers}
	if p.Name == "" {
		p.Name = str(a, "friendly_name")
	}
	if p.Name == "" {
		p.Name = t.Entity
	}
	state := t.State
	p.State = state
	p.Gone = state == "unavailable"
	p.Labels = labelPaging(t, o)
	p.On = lit(d, state)
	if d == "light" {
		lamp := lampOf(a)
		lamp.Auto = o.Sub == "" || o.Sub == "auto"
		p.Lamp = &lamp
		if p.On {
			p.Color, p.Kelvin = lightColor(a)
			lamp.NowK = activeWhite(a)
			if lamp.NowK == 0 {
				p.HS = hueOf(a)
			}
		}
	}
	if d == "media_player" && o.Display == "watch" && (o.Sub == "" || o.Sub == "auto") {
		// Watch shows the player state even when the track has a title and artist.
		p.Value = numbers.words(lang, d, state, nil)
	} else {
		p.Value = numbers.tileWords(lang, d, state, a, o.Sub)
	}
	if d == "vacuum" && !p.Gone && state != "unknown" && state != "" && (o.Sub == "" || o.Sub == "auto") {
		if n := vacuumBattery(a, attrs(t.X)); n >= 0 {
			p.Value += " · " + numbers.Percent(n)
		}
	}
	if (d == "text" || d == "input_text") && str(a, "mode") == "text" && !p.Gone && state != "unknown" {
		p.Value = state // literal text, including case, underscores and blank strings
	}
	p.Reading = d == "sensor" || d == "input_number" || d == "number" || d == "weather"
	// A tile whose entity is unavailable says so, whatever line was chosen: words of the owner's own
	// ("Front door locked") would say something Home Assistant no longer knows.
	if !p.Reading && !p.Gone && t.Entity != "screen.button" {
		if line, ok := chosenSub(o.Sub, t.X); ok {
			p.Value = line
		}
	}
	press := plan(t, o)
	p.Taps, p.Detail, p.TapService = press.active(), press.detail, press.call.Service
	if t.shortcutTile() {
		p.Shortcut = press.local && len(o.ButtonTap) == 0 && o.Display != "watch"
	}
	if t.grant != 0 && len(o.ButtonHold) != 0 && o.validPress(t, true) {
		p.Taps = true
	}
	p.Passive = p.Gone || !p.Taps && !press.automatic
	p.Toggle = strings.HasSuffix(press.call.Service, ".toggle")
	if !p.Passive {
		p.Level = level(d, state, a)
	}
	// A sender can include both forecasts on every weather tile. Explicit
	// standard, sky and watch tiles keep their chosen appearance. Layouts
	// predating the display option still get their days on larger tiles.
	if d == "weather" && !p.Gone {
		p.Weather = weatherCard(t.X, a, numbers, lang)
		if o.Display == "" || o.Display == "forecast" || o.Display == "hourly" {
			p.Days = p.Weather.Daily
			if h := p.Weather.Hours; o.Display == "hourly" && (len(h) >= 2 || len(h) == 1 && len(p.Days) == 0) {
				p.Days, p.Hourly = h, true
			}
		}
	}
	if d == "sensor" && o.Display == "graph" {
		p.Graph = graph(t.History)
	}
	if d == "media_player" && t.playerAwake() {
		// As Home Assistant's own media card has it: the picture of what it plays, has paused or has
		// stopped on (Music Assistant and Sonos players go idle on a pause).
		p.Cover = coverMark(a, media)
	}
	if !p.Passive && o.Display != "watch" {
		p.Controls = controlRows(d, o.Controls)
	}
	if d == "media_player" && !p.Gone && o.Display != "favorite" && o.Display != "watch" {
		p.Media = playback(t, o, a, media, lang)
		if !t.playerAwake() || t.Entity == "media_player.all" {
			p.Controls = nil
		} else if p.Media.Full {
			p.Controls = p.fullPlayerRows(t, o)
		}
	}
	p.Volume = -1
	if v, ok := num(a, "volume_level"); ok {
		p.Volume = v
	}
	if m, ok := a["hvac_modes"].([]any); ok {
		for _, x := range m {
			if s, ok := x.(string); ok {
				p.Modes = append(p.Modes, s)
			}
		}
	}

	p.controlData(t, o, a)
	if t.following {
		// None of the report's flags, volume or artwork belong to the
		// tile entity. Keep its readout and the linked manager menu.
		p.Cover, p.Volume, p.Controls, p.Level, p.NoInline = "", -1, nil, nil, true
	}
	if o.isPress(t) {
		p.PressGrant = t.grant
		if len(o.ButtonTap) != 0 || o.Display == "favorite" {
			p.NoInline = true
		}
		if o.Display == "favorite" && d == "media_player" {
			p.Controls = nil
			// A speaker's other track is not the favorite. Only fp explicitly
			// links this tile to the player's current item.
			if playing, _ := num(media, "fp"); playing != 1 {
				p.On, p.Cover = false, ""
				if !p.Gone && (o.Sub == "" || o.Sub == "auto") {
					p.Value = str(media, "fk")
					if speaker := str(media, "fo"); speaker != "" {
						if p.Value != "" {
							p.Value += " · "
						}
						p.Value += speaker
					}
				}
			}
		}
	}

	icon := t.shownIcon(o)
	name, ok := iconName(icon)
	if !ok && d == "media_player" {
		// The item has its own glyph even when another track is playing.
		// A picture mark in fm isn't a player cover.
		if string(icon) == `"none"` {
			name, ok = "", true
		} else if o.Display == "favorite" {
			name, ok = iconString(str(media, "fi"))
		}
	}
	if t.Entity == "screen.button" {
		p.Button = buttonStyle(t.O, ok)
		// A button may intentionally have only an icon or a subtitle.
		// Neither its entity ID nor the protocol state "ok" is its label.
		if !p.Gone {
			p.Name = t.Name
			p.Value, _ = chosenSub(o.Sub, t.X)
		}
	}
	if !ok {
		name = defaultIcon(d, state, a)
		switch {
		case (d == "todo" || d == "alarm_control_panel" || d == "timer" || d == "light" || d == "vacuum" || t.Entity == "screen.energy_today" || t.Entity == "screen.solar_today") && string(icon) == `"none"`:
			name = ""
		case t.shortcutTile():
			name = "" // choose a default with the current destination
		case t.Entity == "screen.clock" || t.Entity == "screen.nightstand":
			name = "clock-outline"
		case t.Entity == "screen.energy" || t.Entity == "screen.energy_today":
			name = "lightning-bolt"
		case t.Entity == "screen.solar_today":
			name = "solar-power"
		}
	}
	if d == "screen" && state == "ok" && o.Sub == "" {
		p.Value = ""
	}
	p.Icon = name
	return p
}

// The initial o.icon is already resolved by the sender. Once a state
// message clears it explicitly, never resurrect the old glyph.
func (t Tile) shownIcon(o options) json.RawMessage {
	if len(t.Icon) != 0 {
		return t.Icon
	}
	return o.Icon
}

func (t Tile) shortcutTile() bool {
	return t.Entity == "screen.settings" || strings.HasPrefix(t.Entity, "screen.page_")
}

// The tap determines the open cue independently of the tile name and hold.
// A destination uses the committed page order, including detail pages
// that are absent from the chooser. Keep explicit titles and subtitles.
func (p *Placed) showShortcut(t Tile, o options, v *View, lang string) {
	auto := !p.Gone && (o.Sub == "" || o.Sub == "auto")
	if auto {
		p.Value = ""
	}
	unnamed := t.Name == "" && p.Name == t.Entity
	defaultIcon := p.Icon == "" && string(t.shownIcon(o)) != `"none"`
	if t.Entity == "screen.settings" {
		if unnamed {
			p.Name = locale.Text(lang, "settings")
		}
		if defaultIcon {
			p.Icon = "cog"
		}
		if p.Shortcut && auto {
			p.Value = locale.Text(lang, "tap_to_open")
		}
		return
	}
	page, ok := PageOf(t.Entity)
	if !ok || page >= len(v.Pages) {
		p.Shortcut = false
		if !o.isPress(t) {
			p.Taps, p.Passive = false, true
		}
		if unnamed {
			p.Name = locale.Text(lang, "tessera_unavailable")
		} else if auto && len(o.ButtonTap) == 0 {
			p.Value = locale.Text(lang, "tessera_unavailable")
		}
		return
	}
	number := fmt.Sprintf(locale.Text(lang, "web_deck_page_d"), page+1)
	if unnamed {
		p.Name = number
		if title := v.Pages[page].Title; p.Shortcut && title != "" {
			p.Name = title
		}
	}
	if !p.Shortcut {
		return
	}
	if defaultIcon {
		p.Icon = "arrow-right"
		if page == v.Home {
			p.Icon = "home"
		}
	}
	if auto && p.Name != number {
		p.Value = number
	}
}

// lit is whether a tile in this state is drawn lit, as Home Assistant colors one that is on.
func lit(domain, state string) bool {
	switch state {
	case "on", "open", "opening", "closing", "playing", "unlocked", "unlocking", "home", "cleaning", "active",
		"heat", "cool", "heat_cool", "auto", "dry", "fan_only", "triggered", "armed_home", "armed_away", "armed_night":
		return domain != "sensor" && domain != "person" || state == "home"
	}
	return false
}

// screenLanguage is the screen's Language setting, which a tile's words are in: empty is English.
var screenLanguage atomic.Pointer[string]

func init() {
	config.OnScreenLanguage(func(lang string) { screenLanguage.Store(&lang) })
}

func screenLang() string {
	if p := screenLanguage.Load(); p != nil {
		return *p
	}
	return ""
}

// words uses the automatic second line.
func (n NumberFormat) words(lang, domain, state string, a map[string]any) string {
	return n.tileWords(lang, domain, state, a, "")
}

// tileWords is what a tile says it is doing, in the screen's language.
func (n NumberFormat) tileWords(lang, domain, state string, a map[string]any, sub string) string {
	say := func(key string) string { return locale.Text(lang, key) }
	// What a scene, a script or a button says is what a tap does: its state is when it last ran.
	if state != "unavailable" {
		switch {
		case domain == "script" && state == "on":
			return say("tessera_running")
		case domain == "scene" || domain == "script":
			return say("tessera_tap_to_run")
		case domain == "button" || domain == "input_button":
			return say("tessera_tap_to_press")
		}
	}
	switch state {
	case "unavailable":
		return say("tessera_unavailable")
	case "unknown", "":
		return "—"
	}
	switch domain {
	case "remote":
		if activity := str(a, "current_activity"); state == "on" && activity != "" {
			return activity
		}
	case "sensor", "input_number", "number":
		unit := unitSuffix(str(a, "unit_of_measurement"))
		if domain == "sensor" {
			switch str(a, "device_class") {
			case "enum", "date", "timestamp":
				return state + unit
			}
		}
		return n.Label(state, unit)
	case "light":
		if b, ok := num(a, "brightness"); ok && state == "on" && b >= 0 && b <= 255 {
			return say("tessera_on") + " · " + n.Percent(int(b/255*100+0.5))
		}
	case "cover":
		if p, ok := coverPercent(a, "current_position"); ok && state == "open" {
			return say("tessera_open") + " · " + n.Percent(int(p+0.5))
		}
	case "fan":
		if p, ok := num(a, "percentage"); ok && state == "on" {
			return say("tessera_on") + " · " + n.Percent(int(p+0.5))
		}
	case "binary_sensor":
		return say(binaryKey(str(a, "device_class"), state == "on"))
	case "select", "input_select", "input_text", "text":
		// An option or a line of text the owner wrote: made readable (underscores to spaces, its first
		// letter capitalized, "eco_plus" to "Eco plus") but never translated, nor taken for a word of a
		// state that happens to be spelled the same ("dry", "away").
		return human(state)
	case "climate", "water_heater":
		return n.thermostatLine(lang, domain, state, a, sub)
	case "humidifier":
		// The slider and stepper have their own target. A missing measurement
		// must never turn that target into a room reading.
		if h := comfortNumber(a, "current_humidity", 0, 100); h != nil && (state == "on" || state == "off") {
			now, _ := locale.Climate(lang, "now")
			return stateWords(lang, domain, state) + " · " + now + " " + n.Label(trimNumber(*h), "%")
		}
	case "media_player":
		if title := str(a, "media_title"); title != "" && (state == "playing" || state == "paused") {
			if artist := str(a, "media_artist"); artist != "" {
				return title + " · " + artist
			}
			return title
		}
	case "weather":
		if t, ok := num(a, "temperature"); ok {
			return n.Label(trimNumber(t), str(a, "temperature_unit")) + " · " + locale.Sky(state, lang)
		}
		return locale.Sky(state, lang)
	}
	return stateWords(lang, domain, state)
}

// A thermostat's automatic line is its mode, its setpoint and the measured
// temperature. Tessera's show: option can select just part of that line.
func (n NumberFormat) thermostatLine(lang, domain, state string, a map[string]any, sub string) string {
	parts := []string{"mode", "target", "now"}
	if fields, ok := strings.CutPrefix(sub, "show:"); ok {
		parts = strings.Split(fields, ",")
	}
	var line []string
	if state == "off" || slices.Contains(parts, "mode") {
		mode, ok := locale.Climate(lang, state)
		if !ok {
			mode = human(state)
		}
		line = append(line, mode)
	}
	if state != "off" {
		if domain == "climate" && slices.Contains(parts, "action") {
			if action := str(a, "hvac_action"); action != "" {
				line = append(line, stateWords(lang, domain, action))
			}
		}
		if slices.Contains(parts, "target") {
			if target := n.thermostatTarget(domain, state, a); target != "" {
				line = append(line, target)
			}
		}
	}
	if slices.Contains(parts, "now") {
		if t := comfortNumber(a, "current_temperature", -273.15, 1000); t != nil {
			now, _ := locale.Climate(lang, "now")
			line = append(line, now+" "+n.Label(trimNumber(*t), "°"))
		}
	}
	return strings.Join(line, " · ")
}

// A thermostat can retain its last single setpoint while running a range.
// Never let that stale number stand in for a missing end of the range.
func (n NumberFormat) thermostatTarget(domain, state string, a map[string]any) string {
	minTemp, maxTemp := -273.15, 1000.0
	if v, ok := num(a, "min_temp"); ok {
		minTemp = max(minTemp, v)
	}
	if v, ok := num(a, "max_temp"); ok {
		maxTemp = min(maxTemp, v)
	}
	target := comfortNumber(a, "temperature", minTemp, maxTemp)
	if domain == "climate" {
		_, hasLow := a["target_temp_low"]
		_, hasHigh := a["target_temp_high"]
		bits, _ := comfortFeatures(a)
		if (hasLow || hasHigh) && (state == "heat_cool" || target == nil || bits&climateTarget == 0) {
			low := comfortNumber(a, "target_temp_low", minTemp, maxTemp)
			high := comfortNumber(a, "target_temp_high", minTemp, maxTemp)
			if low == nil || high == nil || *low > *high {
				return ""
			}
			return n.Label(trimNumber(*low), "") + "–" + n.Label(trimNumber(*high), "°")
		}
	}
	if target == nil {
		return ""
	}
	return n.Label(trimNumber(*target), "°")
}

// stateWords is a domain's state in lang's words (locale.State, which the drawn dashboard's tiles say
// too), or, for one the catalog has no word for (a state of an integration's own), Home Assistant's
// own word as it is written.
func stateWords(lang, domain, state string) string {
	if w, ok := locale.State(lang, domain, state); ok {
		return w
	}
	return human(state)
}

// binaryKey is the catalog key of an on or off sensor's state in the words its class has for them.
func binaryKey(class string, on bool) string {
	pick := func(yes, no string) string {
		if on {
			return yes
		}
		return no
	}
	switch class {
	case "door", "window", "garage_door", "opening":
		return pick("tessera_open", "tessera_closed")
	case "motion", "occupancy", "presence", "sound", "vibration":
		return pick("tessera_detected", "tessera_clear")
	case "moisture":
		return pick("tessera_wet", "tessera_dry")
	case "lock":
		return pick("tessera_unlocked", "tessera_locked")
	case "battery":
		return pick("tessera_low", "tessera_normal")
	case "connectivity":
		return pick("tessera_connected", "tessera_disconnected")
	case "problem":
		return pick("tessera_problem", "tessera_ok")
	case "smoke", "gas", "carbon_monoxide", "safety":
		return pick("tessera_detected", "tessera_clear")
	}
	return pick("tessera_on", "tessera_off")
}

// human is a state as words: "not_home" as "Not home". The first letter is a whole one, however many
// bytes it takes.
func human(state string) string {
	s := strings.ReplaceAll(state, "_", " ")
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// Percent spacing is applied by the layout's number format.
func unitSuffix(unit string) string {
	switch unit {
	case "", "%", "°":
		return unit
	}
	return " " + unit
}

// trimNumber is a number without a fraction it does not have: 21 for 21.0, 21.5 for 21.5.
func trimNumber(v float64) string {
	return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
}

// level is the level a finger sliding along the tile sets, if it has one.
func level(domain, state string, a map[string]any) *Level {
	switch domain {
	case "light":
		if !lampOf(a).Dim {
			return nil
		}
		v := 0.0
		if b, ok := num(a, "brightness"); state == "on" && ok && b >= 0 && b <= 255 {
			v = b / 255 * 100
		}
		return &Level{Kind: "brightness", Value: v, Min: 0, Max: 100, Step: 1}
	case "cover":
		// Doors and gates use the guarded open button. A slide cannot confirm an opening.
		if accessCover(a) {
			return nil
		}
		if p, ok := coverPercent(a, "current_position"); ok && feature(a, coverPosition, true) {
			return &Level{Kind: "position", Value: p, Min: 0, Max: 100, Step: 1}
		}
	case "humidifier":
		n, ok := num(a, "humidity")
		if !ok {
			return nil
		}
		low, _ := num(a, "min_humidity")
		high, ok := num(a, "max_humidity")
		if !ok {
			high = 100
		}
		step, _ := num(a, "target_humidity_step")
		if step <= 0 {
			step = 1
		}
		if high <= low {
			return nil
		}
		return &Level{Kind: "humidity", Value: n, Min: low, Max: high, Step: step}
	case "water_heater", "climate":
		if domain == "water_heater" && !feature(a, heaterTemperature, true) {
			return nil
		}
		t, ok := num(a, "temperature")
		if !ok || state == "off" {
			return nil
		}
		lo, hi, step := 7.0, 35.0, 0.5
		if v, ok := num(a, "min_temp"); ok {
			lo = v
		}
		if v, ok := num(a, "max_temp"); ok {
			hi = v
		}
		if v, ok := num(a, "target_temp_step"); ok && v > 0 {
			step = v
		}
		if hi <= lo {
			return nil // no range to slide along
		}
		return &Level{Kind: "temperature", Value: t, Min: lo, Max: hi, Step: step}
	case "fan":
		if !feature(a, fanSetSpeed, true) {
			return nil
		}
		p, ok := num(a, "percentage")
		if !ok {
			return nil
		}
		if state != "on" {
			p = 0
		}
		step, _ := num(a, "percentage_step")
		return &Level{Kind: "percentage", Value: p, Min: 0, Max: 100, Step: step}
	case "input_number", "number":
		v, err := strconv.ParseFloat(state, 64)
		lo, okLo := num(a, "min")
		hi, okHi := num(a, "max")
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || !okLo || !okHi || hi <= lo {
			return nil
		}
		step, _ := num(a, "step")
		return &Level{Kind: "value", Value: v, Min: lo, Max: hi, Step: step}
	}
	return nil
}

// withLevel is attributes with a level a finger set, to show it until Home Assistant says.
func withLevel(raw json.RawMessage, entity string, v float64) json.RawMessage {
	a := attrs(raw)
	switch domain(entity) {
	case "light":
		a["brightness"] = v / 100 * 255
	case "humidifier":
		a["humidity"] = v
	case "water_heater", "climate":
		a["temperature"] = v
	case "fan":
		a["percentage"] = v
	case "media_player":
		a["volume_level"] = v / 100
	}
	b, err := json.Marshal(a)
	if err != nil {
		return raw
	}
	return b
}

// The supported rows are fixed. Only the result belongs to an individual tile.
var drawnControls = map[string][]string{
	"climate":      {"setpoint", "mode"},
	"media_player": {"volume", "playback"},
	"cover":        {"buttons", "position", "tilt"},
	"timer":        {"buttons"}, "vacuum": {"buttons"},
	"number": {"stepper", "slider"}, "input_number": {"stepper", "slider"},
	"select": {"stepper"}, "input_select": {"stepper"},
	"water_heater": {"setpoint", "mode"},
	"humidifier":   {"setpoint", "mode", "slider", "toggle"},
	"automation":   {"run", "toggle"}, "switch": {"toggle"}, "remote": {"toggle"}, "input_boolean": {"toggle"},
	"scene": {"run"}, "script": {"run"}, "button": {"run"}, "input_button": {"run"},
	"light": {"brightness", "toggle", "presets"},
	"fan":   {"speed", "toggle"},
}

// controlRows are the rows a card's controls (its option, as the add-on resolved it for the card's
// size) come to, of those drawn here. A pair is its two rows.
func controlRows(domain, key string) []string {
	drawn := drawnControls[domain]
	if key == "" || len(drawn) == 0 {
		return nil
	}
	var rows []string
	switch key {
	case "setpoint_mode":
		rows = []string{"setpoint", "mode"}
	case "brightness_presets":
		rows = []string{"brightness", "presets"}
	case "volume_playback":
		rows = []string{"volume", "playback"}
	case "rooms", "routines", "map_rooms", "map", "floor", "floor_wood":
		if domain == "vacuum" {
			rows = []string{"buttons"}
		}
	case "buttons_tilt":
		rows = []string{"buttons", "tilt"}
	case "position_tilt":
		rows = []string{"position", "tilt"}
	default:
		rows = []string{key}
	}
	var out []string
	for _, r := range rows {
		if slices.Contains(drawn, r) {
			if out == nil {
				out = make([]string, 0, len(rows))
			}
			out = append(out, r)
		}
	}
	return out
}

// hasSheet is whether the screen has a card for an entity of this domain, the sheet a long press opens:
// a light's colors, a thermostat's controls, a player's music, a vacuum's keys.
func hasSheet(domain string) bool {
	switch domain {
	case "scene", "script", "button", "input_button", "automation", "sun", "lock":
		return true
	case "light", "fan", "climate", "media_player", "alarm_control_panel", "vacuum", "cover", "humidifier", "timer", "remote", "number", "input_number", "select", "input_select", "water_heater":
		return true
	}
	return false
}

// coverMark is what names a player's cover as it is now: the mark in the extras, which the add-on makes
// from the picture's address and changes with the picture, or where there is none the address in the
// attributes without its access token, which Home Assistant changes every few minutes while the
// picture stays. Empty without a picture.
func coverMark(a, x map[string]any) string {
	if m := str(x, "pic"); m != "" {
		return m
	}
	for _, key := range []string{"entity_picture_local", "entity_picture"} {
		pic := str(a, key)
		if pic == "" {
			continue
		}
		if u, err := url.Parse(pic); err == nil {
			q := u.Query()
			q.Del("token")
			u.RawQuery = q.Encode()
			return u.String()
		}
		return pic
	}
	return ""
}

// New optional fields can be absent on older senders. Ignore a malformed
// weekday, hour offset or precipitation amount without losing temperatures.
type dayWire struct {
	D string   `json:"d"`
	T string   `json:"t"`
	C string   `json:"c"`
	H *float64 `json:"h"`
	L *float64 `json:"l"`
	P *float64 `json:"p"`
	W any      `json:"w"`
	O any      `json:"o"`
	R any      `json:"r"`
}

// graph is a history's values, NaN for those that are null or not a number; none unless at least two
// are numbers, the fewest a line is drawn between.
func graph(raw json.RawMessage) []float64 {
	var h struct {
		Values []any `json:"values"`
	}
	if json.Unmarshal(raw, &h) != nil {
		return nil
	}
	out, numbers := make([]float64, len(h.Values)), 0
	for i, v := range h.Values {
		out[i] = math.NaN()
		if f, ok := v.(float64); ok && !math.IsInf(f, 0) {
			out[i] = f
			numbers++
		}
	}
	if numbers < 2 {
		return nil
	}
	return out
}

// days is the forecast in a weather tile's extras, as many days as came.
func days(raw json.RawMessage, lang string) []Day {
	var x struct {
		Days []dayWire `json:"days"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &x) != nil {
		return nil
	}
	return forecast(x.Days, false, lang)
}

func hours(raw json.RawMessage) []Day {
	var x struct{ Hours []dayWire }
	if json.Unmarshal(raw, &x) != nil {
		return nil
	}
	return forecast(x.Hours, true, "")
}

func forecast(items []dayWire, hourly bool, lang string) []Day {
	var out []Day
	for _, w := range items {
		d := Day{Name: w.D, Condition: w.C, Icon: weatherIcon(w.C)}
		if hourly {
			d.Name = w.T
			// The first running hour can still be yesterday's 23:00.
			// This is already HA's wall clock, independent of the panel zone.
			if o, ok := w.O.(float64); ok && o >= -1 && o < 7*24 && math.Trunc(o) == o {
				d.HourOffset, d.HasOffset = int(o), true
				d.Name = fmt.Sprintf("%02d:00", (d.HourOffset+24)%24)
			}
			if d.Name == "" {
				continue
			}
		} else if n, ok := w.W.(float64); ok && n >= 0 && n <= 6 && math.Trunc(n) == n {
			// Anchor the weekday on a Sunday solely for the locale lookup.
			d.Name = locale.ShortWeekday(time.Date(2000, 1, 2+int(n), 0, 0, 0, 0, time.UTC), lang)
		}
		if w.H != nil {
			d.High, d.HasHigh = *w.H, true
		}
		if w.L != nil {
			d.Low, d.HasLow = *w.L, true
		}
		if w.P != nil && *w.P >= 0 && *w.P <= 100 {
			d.Chance, d.HasChance = *w.P, true
		}
		if rain, ok := w.R.(float64); ok && rain >= 0 {
			d.Rain, d.HasRain = rain, true
		}
		if d.Condition != "" || d.HasHigh || d.HasLow || d.HasChance || d.HasRain {
			if out == nil {
				out = make([]Day, 0, len(items))
			}
			out = append(out, d)
		}
	}
	return out
}

// defaultIcon is a tile's icon when the layout names none: its domain's, by its class and state.
func defaultIcon(domain, state string, a map[string]any) string {
	on := state == "on"
	pick := func(yes, no string) string {
		if on {
			return yes
		}
		return no
	}
	switch domain {
	case "light":
		return pick("lightbulb", "lightbulb-off")
	case "switch", "input_boolean":
		return pick("toggle-switch", "toggle-switch-off")
	case "fan":
		return pick("fan", "fan-off")
	case "sensor":
		switch str(a, "device_class") {
		case "temperature":
			return "thermometer"
		case "humidity", "moisture":
			return "water-percent"
		case "battery":
			return "battery"
		case "power", "energy", "current", "voltage":
			return "flash"
		case "illuminance":
			return "brightness-5"
		case "pressure", "carbon_dioxide":
			return "gauge"
		}
		return "eye"
	case "binary_sensor":
		switch str(a, "device_class") {
		case "door", "garage_door", "opening":
			return pick("door-open", "door-closed")
		case "motion", "occupancy", "presence":
			return "motion-sensor"
		case "moisture":
			return "water-alert"
		}
		return pick("checkbox-marked-circle", "checkbox-blank-circle-outline")
	case "cover":
		return coverIcon(str(a, "device_class"), state)
	case "lock":
		if state == "locked" {
			return "lock"
		}
		return "lock-open-variant"
	case "climate":
		return "thermostat"
	case "water_heater":
		return "water-boiler"
	case "todo":
		return "format-list-checks"
	case "text", "input_text":
		return "form-textbox"
	case "image":
		return "image"
	case "remote":
		if state == "off" {
			return "remote-off"
		}
		return "remote"
	case "media_player":
		return "speaker"
	case "weather":
		return weatherIcon(state)
	case "person", "device_tracker":
		return "account"
	case "scene":
		return "palette"
	case "script":
		return "script-text"
	case "button", "input_button":
		return "gesture-tap-button"
	case "automation":
		return "robot"
	case "input_number", "number":
		return "ray-vertex"
	case "select", "input_select":
		return "format-list-bulleted"
	case "camera":
		return "video"
	case "sun":
		if state == "above_horizon" {
			return "weather-sunset-down"
		}
		if state == "below_horizon" {
			return "weather-sunset-up"
		}
		return "white-balance-sunny"
	case "vacuum":
		return "robot-vacuum"
	case "timer":
		return "timer-outline"
	case "humidifier":
		return "air-humidifier"
	case "alarm_control_panel":
		// Only a panel reporting armed_home should suggest a protected home.
		switch state {
		case "disarmed":
			return "shield-off"
		case "armed_home":
			return "shield-home"
		case "armed_away":
			return "shield-lock"
		case "armed_night":
			return "shield-moon"
		case "armed_vacation":
			return "shield-airplane"
		case "armed_custom_bypass":
			return "security"
		case "triggered":
			return "bell-ring"
		case "pending":
			return "shield-outline"
		case "arming", "disarming", "armed":
			return "shield"
		}
		return "help-circle-outline"
	case "calendar":
		return "calendar"
	}
	return "shape"
}

// weatherIcon is a weather condition's icon.
func weatherIcon(state string) string {
	switch state {
	case "sunny":
		return "weather-sunny"
	case "clear-night":
		return "weather-night"
	case "partlycloudy":
		return "weather-partly-cloudy"
	case "cloudy":
		return "weather-cloudy"
	case "rainy":
		return "weather-rainy"
	case "pouring":
		return "weather-pouring"
	case "snowy":
		return "weather-snowy"
	case "snowy-rainy":
		return "weather-snowy-rainy"
	case "fog":
		return "weather-fog"
	case "hail":
		return "weather-hail"
	case "lightning", "lightning-rainy":
		return "weather-lightning-rainy"
	case "windy", "windy-variant":
		return "weather-windy"
	}
	return "weather-partly-cloudy"
}
