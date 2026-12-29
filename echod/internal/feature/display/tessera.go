//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"image/draw"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"golang.org/x/image/font"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/feature/voice"
)

// The Tessera page: the layout the Tessera add-on sent (feature/tessera), drawn as the dashboard page
// when the Dashboard setting is Tessera. It is reached as any dashboard is - a swipe in from the left,
// dashboard_show, or in place of the clock when idle - so the screen's own edges, the idle return and
// "go home" keep working on it.
//
// A page is a top bar (its title, its items, the time), the grid of tiles, and a dot for each page along
// the foot. The tiles are the drawn dashboard's, in the device's own colors: a round badge with the
// icon, lit when the thing is on, the name, and what it is doing. A tap does what the tile is for, a
// finger sliding along a tile with a level sets it, and a swipe across the page goes to the next one.
// A long press opens the drawn dashboard's sheets - a light's colors, a thermostat's controls, a
// player's music - fed from the tiles' own states, which the add-on keeps up to date, and sending what
// is set as the device's own actions, as a tap does (tessSheets). A tap on a locked lock asks for a
// second before it unlocks. A tap on a vacuum opens a sheet the drawn dashboard does not have: start or
// pause, and back to its dock (vacuum_sheet.go).

// Sizes, in the Show 5's pixels as the rest of the package's are.
const (
	tessSide  = 12 // the outside margin
	tessGap   = 9  // between tiles
	tessBarH  = 46 // the top bar
	tessDotsH = 39 // the strip of page dots and arrows
	tessDot   = 7  // a dot's size
)

// tessSwipe is how far a finger goes across the page to turn it.
const tessSwipe = 80

// swatches are the backgrounds a layout may give a tile, as tints the card takes on.
var swatches = map[string]color.RGBA{
	"red":    {0xe5, 0x6b, 0x6f, 255},
	"orange": {0xf0, 0x9a, 0x50, 255},
	"yellow": {0xe8, 0xc5, 0x4a, 255},
	"green":  {0x6a, 0xb8, 0x6e, 255},
	"mint":   {0x5f, 0xc4, 0xa8, 255},
	"blue":   {0x5b, 0x9b, 0xe0, 255},
	"purple": {0x9c, 0x7c, 0xd8, 255},
	"pink":   {0xe0, 0x7c, 0xb4, 255},
	"gray":   {0x9a, 0x9a, 0x9a, 255},
}

// Include all thumbnails from the first frame of a Dock pull.
func (d *Display) tessDockActiveLocked() bool {
	return d.tessDock.group != 0 || d.dashDrag.down && d.dashDrag.dock != nil
}

// A context temporarily overrides the manual page, without changing its trail.
// Resolve both against the revision that actually supplied the tiles.
func (d *Display) tessFramePageLocked(s *scene, v tessera.View) (page int, home bool) {
	d.tessSyncLocked(v)
	if s.contextSeq != 0 {
		if e := d.contexts.find(s.contextSeq); e != nil {
			return e.resolve(v), false
		}
	}
	if d.tessIdleHomeDueLocked(v, s) {
		return v.Home, true
	}
	return d.tessPage, false
}

// Treat the last selected page as a hint. A layout replacement, navigation,
// idle return or new Dock gesture can change it while the receiver is busy.
// In that case one complete read covers any subsequent choice.
func (d *Display) tessScene(s *scene) {
	d.mu.Lock()
	page := d.tessPage
	if e := d.contexts.find(s.contextSeq); e != nil {
		page = e.index
	}
	if d.tessDockActiveLocked() {
		page = -1
	}
	d.mu.Unlock()

	v, on := tessera.CurrentPage(page)
	d.mu.Lock()
	target, home := d.tessFramePageLocked(s, v)
	if page >= 0 && (page != target || d.tessDockActiveLocked()) {
		d.mu.Unlock()
		v, on = tessera.Current()
		d.mu.Lock()
		target, home = d.tessFramePageLocked(s, v)
		page = -1
	}
	if target < 0 {
		s.contextSeq, target = 0, d.tessPage
	}
	// Apply an idle return only once we have the destination in hand.
	returned := home && d.tessReturnHomeLocked(v)
	if returned {
		v.Panel = nil
	}
	s.tessera, s.tessOn, s.tessPage, s.tessDockReady = v, on, target, page < 0
	s.dashAdjust, s.dashColor = d.dashAdjust, d.dashColor
	// Do not keep an old sheet over a replaced page. The same entity
	// can be present in several layouts with different input policies.
	var retired *alarmSheet
	if a := d.dashAlarm; a != nil && !a.opened.matches(v, s.tessPage, a.entity) {
		retired, d.dashAlarm = a, nil
	}
	if r := d.dashVacuum; r != nil && !r.opened.matches(v, s.tessPage, r.entity) {
		d.dashVacuum = nil
	}
	if m := d.dashMedia; m != nil && m.opened != nil && m.opened.tile > 0 {
		if _, ok := m.sourceTile(v, s.tessPage); !ok {
			d.dashMedia = nil
		}
	}
	if l := d.dashLibrary; l != nil && l.player != nil {
		if _, ok := l.player.sourceTile(v, s.tessPage); !ok {
			d.dashLibrary = nil
		}
	}
	d.mu.Unlock()
	retired.clear()
	if returned {
		tessera.CancelPending()
	}
}

func (src *sheetOrigin) matches(v tessera.View, page int, entity string) bool {
	if src == nil || src.tile == 0 {
		return true // native sheets and automatic alarm wake have no originating tile
	}
	if v.Rev == src.rev && page >= 0 && page < len(v.Pages) {
		for _, t := range v.Pages[page].Tiles {
			if t.I+1 == src.tile && t.Entity == entity && !t.Gone && !t.Passive {
				return true
			}
		}
	}
	return false
}

func (src *sheetOrigin) state(entity string) (string, map[string]any, bool) {
	if dashboard.Get().ActiveMode() != config.DashboardTessera {
		return "", nil, false
	}
	return tessera.SheetEntity(src.tile-1, entity, src.rev)
}

func (s *alarmSheet) panelNow() (dashboard.AlarmNow, bool) {
	if s.opened == nil {
		return alarmNow(s.entity)
	}
	state, a, ok := s.opened.state(s.entity)
	if !ok {
		return dashboard.AlarmNow{}, false
	}
	return dashboard.AlarmOf(s.entity, state, a), true
}

func (s *vacuumSheet) robotNow() (vacuumNow, bool) {
	if s.opened == nil {
		return vacuumState(s.entity)
	}
	state, a, ok := s.opened.state(s.entity)
	if !ok {
		return vacuumNow{}, false
	}
	v := vacuumOf(s.entity, state, a)
	v.fromTile = true
	v.Features, v.run, v.other = tessera.VacuumTransport(state, a)
	v.battery, _ = a["techo5_vacuum_battery"].(string)
	if state != "" && state != "unknown" && state != "unavailable" {
		v.mode, _ = a["techo5_vacuum_mode"].(string)
		v.autoLevels, _ = a["techo5_vacuum_auto"].(bool)
	}
	v.charging, _ = a["techo5_vacuum_charging"].(bool)
	if len(s.picks) == 0 {
		v.options, _ = a["techo5_vacuum_options"].(bool)
	}
	// A room selection must never turn into a whole-house Start.
	if len(s.picks) != 0 && (v.run == "vacuum.start" || v.run == "vacuum.turn_on") {
		v.run = ""
	}
	return v, true
}

// tessSheets is the Tessera page's side of the sheets: what an entity is doing, from the tile that
// shows it, as the add-on last sent it, and what is set sent as the device's own action, as a tap on a
// tile is. The drawn dashboard's own connection to Home Assistant is not there to use: it is opened
// for the drawn page alone, with a token the Tessera page does not need.
type tessSheets struct{}

// sheetSource is where a sheet reads what its entity is doing and sends what is set: the drawn
// dashboard, or the Tessera page.
type sheetSource interface {
	ClimateNow(entity string) (dashboard.ClimateNow, bool)
	FanNow(entity string) (dashboard.FanNow, bool)
	LightColor(entity string) (dashboard.LightColor, bool)
	MediaNow(entity string) (dashboard.MediaNow, bool)
	Tap(a dashboard.Action)
	SetClimate(entity string, low, high float64)
	SetHVACMode(entity, mode string)
	SetPresetMode(entity, preset string)
	AlarmNow(entity string) (dashboard.AlarmNow, bool)
	Alarm(entity, service, code string)
	VacuumState(entity string) (string, map[string]any, bool)
}

// sheets is the source of the dashboard shown: the sheets go with the page they open over (#931).
func sheets() sheetSource {
	if dashboard.Get().ActiveMode() == config.DashboardTessera {
		return tessSheets{}
	}
	return dashboard.Get()
}

func (tessSheets) ClimateNow(entity string) (dashboard.ClimateNow, bool) {
	state, a, ok := tessera.Entity(entity)
	if !ok || tesseraDomain(entity) != "climate" {
		return dashboard.ClimateNow{}, false
	}
	return dashboard.ClimateOf(entity, state, a), true
}

func (tessSheets) FanNow(entity string) (dashboard.FanNow, bool) {
	state, a, ok := tessera.Entity(entity)
	if !ok || tesseraDomain(entity) != "fan" {
		return dashboard.FanNow{}, false
	}
	return dashboard.FanOf(entity, state, a), true
}

func (tessSheets) AlarmNow(entity string) (dashboard.AlarmNow, bool) {
	state, a, ok := tessera.Entity(entity)
	if !ok || tesseraDomain(entity) != "alarm_control_panel" {
		return dashboard.AlarmNow{}, false
	}
	return dashboard.AlarmOf(entity, state, a), true
}

func (tessSheets) VacuumState(entity string) (string, map[string]any, bool) {
	state, a, ok := tessera.Entity(entity)
	if !ok || tesseraDomain(entity) != "vacuum" {
		return "", nil, false
	}
	return state, a, true
}

// Alarm sends an alarm panel's service with the code, when there is one, by a call that is logged
// without its data.
func (tessSheets) Alarm(entity, service, code string) {
	data := map[string]any{}
	if code != "" {
		data["code"] = code
	}
	tessera.CallSecret(entity, service, data)
}

func (tessSheets) LightColor(entity string) (dashboard.LightColor, bool) {
	state, a, ok := tessera.Entity(entity)
	if !ok || tesseraDomain(entity) != "light" {
		return dashboard.LightColor{}, false
	}
	c := dashboard.LightColorOf(entity, state, a)
	return c, c.Some()
}

func (tessSheets) MediaNow(entity string) (dashboard.MediaNow, bool) {
	state, a, ok := tessera.Entity(entity)
	if !ok || tesseraDomain(entity) != "media_player" {
		return dashboard.MediaNow{}, false
	}
	return dashboard.MediaOf(entity, state, a), true
}

// Tap runs a sheet's action. A player's play or pause, next and back go where the drawn dashboard's
// go: to Music Assistant's player of the same name while it plays there, which reaches every speaker
// grouped in, worked out off the finger's goroutine.
func (tessSheets) Tap(a dashboard.Action) {
	if a.Service == "" {
		return
	}
	_, named := a.Data["entity_id"]
	for _, service := range tessKeys {
		if a.Service == service && !named && a.Entity != "" {
			go func() { tessera.Call(tessRoute(a.Entity), a.Service, a.Data) }()
			return
		}
	}
	tessera.Call(a.Entity, a.Service, a.Data)
}

func (tessSheets) SetClimate(entity string, low, high float64) {
	data := map[string]any{"temperature": low}
	if high > 0 {
		data = map[string]any{"target_temp_low": low, "target_temp_high": high}
	}
	tessera.Call(entity, "climate.set_temperature", data)
}

func (tessSheets) SetHVACMode(entity, mode string) {
	tessera.Call(entity, "climate.set_hvac_mode", map[string]any{"hvac_mode": mode})
}

func (tessSheets) SetPresetMode(entity, preset string) {
	tessera.Call(entity, "climate.set_preset_mode", map[string]any{"preset_mode": preset})
}

// tessSheet opens one of the remaining shared dashboard sheets.
func (d *Display) tessSheet(tile *dashTile) bool {
	entity := tile.entity
	src := &sheetOrigin{tile: tile.tess, rev: tile.tessRev}
	switch tesseraDomain(entity) {
	case "media_player":
		return d.openMediaAt(entity, src)
	case "alarm_control_panel":
		return d.openAlarmAt(entity, src)
	case "vacuum":
		return d.openVacuumAt(entity, src)
	}
	return false
}

// tessSheetViews fills in the sheets that are up over the Tessera page, for a frame.
func (d *Display) tessSheetViews(s *scene) {
	if s.dashColor != nil {
		d.lampFrame(s)
	}
	s.dashMedia = d.mediaViewNow()
	s.dashClimate = d.climateViewNow()
	s.dashFan = d.fanViewNow()
	s.dashAlarm = d.alarmViewNow()
	s.dashVacuum = d.vacuumViewNow()
	s.dashLibrary = d.libraryViewNow()
}

// tesseraPage draws the Tessera page over the whole panel.
func (r *paint) tesseraLayout(v tessera.View, on bool, page int, adj dashAdjusting, now time.Time, status image.Rectangle) {
	// Some Panel canvases are wider than a Show 5. The normal width-based
	// scale can otherwise consume the whole height with the bar and dots.
	// Keep the parent's scale immutable for the touch goroutine.
	if r.sNum > 2*r.h && r.sDen == drawnFor {
		p := r.tessPaint(2 * r.h)
		p.tesseraLayout(v, on, page, adj, now, status)
		if p.footAt != 0 {
			r.footControls(p.footAt)
		}
		r.setDash(p.dash())
		return
	}
	pal := r.tessPalette()
	fillCanvas(r.dst, pal.bg)
	fc := r.faces()
	if !on || len(v.Pages) == 0 {
		msg := tr("ui_tess_waiting")
		if !on {
			msg = tr("ui_tess_turn_on")
		}
		lines := r.wrapLines(fc.label, msg, r.w*2/3)
		y := r.h/2 - len(lines)*r.s(36)/2
		for _, line := range lines {
			y += r.s(36)
			r.text(fc.label, line, (r.w-r.width(fc.label, line))/2, y, pal.sub)
		}
		r.setDash(nil, r.h)
		return
	}
	if v.Panel != nil {
		if feedback := v.Panel.Tile.Feedback; feedback != tessera.ActionNone {
			defer func() {
				keys, _ := r.dash()
				r.tessAction(r.dst.Bounds(), feedback, pal, keys)
			}()
		}
		if v.Panel.Tile.CoverInfo != nil {
			r.tessWindowCard(v.Panel, v.Rev, adj, pal, now)
			return
		}
		if r.tessInformation(v.Panel, v.Rev, pal, now) {
			return
		}
		r.tessPanel(v.Panel, v.Rev, adj, pal)
		return
	}
	page = min(max(page, 0), len(v.Pages)-1)
	p := v.Pages[page]
	var zones []dashTile

	// The top bar: a way back on a detail page, the page's title, its items, and the time.
	side := r.s(tessSide)
	bar := image.Rect(0, 0, r.w, r.tessBarHeight())
	basePalette := pal
	pal = r.tessPlaceBar(bar, p.Sections, pal)
	header := r.tessBarFace(true, 24)
	base := bar.Min.Y + bar.Dy()/2
	x := side
	if p.Excluded && (len(v.Pages) == 1 || v.Navigation.HideButtons) || !p.Excluded && p.HomeControl && !v.Navigation.HideHome && page != v.Home {
		back := image.Rect(0, 0, max(tessMinKey, side+r.s(48)), bar.Max.Y)
		icon, ctl := "home", "page-home"
		if p.Excluded {
			icon, ctl = "chevron-left", "page-back"
		}
		mark := image.Rect(side-r.s(6), bar.Min.Y, side+r.s(38), bar.Max.Y)
		if mark.Dx() < 18 {
			mark = back
		}
		r.mdiIconIn(icon, mark, max(30, r.unscale(18)), pal.text)
		zones = append(zones, dashTile{r: back, page: v.Home + 1, ctl: ctl})
		x = max(tessMinKey, x+r.s(44))
	}
	// The centered microphone or connection indicator belongs to the
	// device, not this page. Keep the header clear of it on both sides.
	right := r.w - side
	titleEnd, itemStart := right, 0
	edge := 0
	if len(zones) != 0 {
		edge = zones[0].r.Max.X
	}
	if occupied := status.Intersect(bar); !occupied.Empty() {
		titleEnd = occupied.Min.X - side
		itemStart = occupied.Max.X + side
		zones = append(zones, dashTile{r: occupied, ctl: "bar-info", tessRev: v.Rev})
	}
	if v.FeedStale {
		// The device may still have an HA connection while the manager
		// is absent. Do not present a saved reading as freshly reported.
		x = max(x, edge)
		if label := r.tessFeedNotice(bar, x, titleEnd, pal); !label.Empty() {
			zones = append(zones, dashTile{r: label, ctl: "bar-info", tessRev: v.Rev})
			x = label.Max.X + side
			edge = label.Max.X
		}
	}
	title := p.Title
	if title == "" {
		title = v.Title
	}
	if width := max(16, r.s(28)); p.Icon != "" && x+width <= titleEnd {
		r.mdiIconIn(p.Icon, image.Rect(x, bar.Min.Y, x+width, bar.Max.Y), max(24, r.unscale(16)), pal.accent)
		x += max(19, r.s(34))
	}
	// Older layouts left the clock to the client. A page with its own
	// list of items controls whether a clock appears at all.
	clock := !p.BarSet
	for _, it := range p.Bar {
		clock = clock && !barClock(it)
	}
	// From the right: the time, then the layout's items backwards, so that they read in its order towards
	// the title, as many as fit beside it and the gap after the last one. A title longer than half of the bar gives way, not the items.
	least := min(x+r.width(header, title)+r.s(16)+r.s(22), r.w/2)
	var order []tessera.BarItem
	if clock {
		order = append(order, tessera.BarItem{Kind: "clock", Clock24h: v.Clock24h})
	}
	for i := len(p.Bar) - 1; i >= 0; i-- {
		order = append(order, p.Bar[i])
	}
	// Without a title the layout's items start at the left, where it would stand; the time stays right,
	// a clock the layout names among them too, so it is placed first and never lost to a wide item.
	left := title == ""
	if left {
		order = order[:len(order)-len(p.Bar)]
		for i := len(p.Bar) - 1; i >= 0; i-- {
			if barClock(p.Bar[i]) {
				order = append(order, p.Bar[i])
			}
		}
	}
	least = max(least, edge, itemStart)
	drawItem := func(it tessera.BarItem, start, end int) {
		r.barItem(it, end, base, pal, now, true)
		if end > start && (it.Link != nil || !barClock(it)) {
			padding := min(r.s(10), r.s(22)/2)
			key := image.Rect(max(edge, start-padding), bar.Min.Y, min(r.w, end+padding), bar.Max.Y)
			if link := it.Link; link != nil {
				zones = append(zones, dashTile{r: key, ctl: "bar-card", tess: link.Tile + 1, entity: link.Entity, tessRev: v.Rev, tessBar: link})
			} else {
				// A reading without a link is still occupied. Tapping it
				// must not invoke the blank-space Assist gesture.
				zones = append(zones, dashTile{r: key, ctl: "bar-info", tessRev: v.Rev})
			}
		}
	}
	for _, it := range order {
		w := r.barItem(it, right, base, pal, now, false)
		if right-w < least {
			break
		}
		drawItem(it, right-w, right)
		right -= w + r.s(22)
	}
	// When the stale notice and system pill leave only a few letters,
	// keep an unadorned title whole in the unused space on the right.
	if v.FeedStale && itemStart > 0 && p.Icon == "" && !left {
		width := r.width(header, title) + r.s(16)
		if width > titleEnd-x && width <= right-itemStart {
			x, titleEnd = right-width, right
		}
	}
	right = min(right, titleEnd)
	if left {
		at := x
		for _, it := range p.Bar {
			if barClock(it) {
				continue
			}
			w := r.barItem(it, right, base, pal, now, false)
			if at+w > right {
				break
			}
			drawItem(it, at, at+w)
			at += w + r.s(22)
		}
	}
	if room := right - x - r.s(16); room > 0 {
		r.text(header, r.fit(header, title, room), x, base+tessMidline(header), pal.text)
	}

	pal = basePalette
	foot, zones := r.tessFooter(v, page, pal, zones)

	// The grid: the cells share what is between the bar and the foot.
	grid := r.tessGrid(v.Columns, v.Rows, foot)
	if grid.width <= 0 || grid.height <= 0 {
		r.setDash(zones, r.h)
		return
	}
	paints := map[int]*paint{r.sNum: r}
	sections := r.tessSections(grid, p.Sections, pal)
	places, grounds := r.tessPlaces(grid, p, pal)
	for j, t := range p.Tiles {
		if t.Entity == "screen.text" && t.Face != nil && t.Face.Document != nil && t.Face.Document.EmptyTemplate {
			switch {
			case v.FeedStale:
				t.Gone, t.Passive, t.Value = true, true, tr("tessera_unavailable")
			case t.PressGrant != 0 && t.Taps && !t.Passive:
				// A separately authorized button still needs a visible name.
				t.Face, t.Value = nil, ""
			default:
				// Keep the cells reserved without a card, a detail target
				// or a gap that could start a voice turn.
				box, _ := tessSectionCell(grid, sections, t, pal)
				if slot, ok := places[j]; ok {
					box = slot.box
				}
				zones = append(zones, dashTile{r: box, tessRev: v.Rev})
				continue
			}
		}
		if slot, ok := places[j]; ok {
			zones = append(zones, r.tessPlace(slot, t, v.Rev, adj, now)...)
			continue
		}
		box, theme := tessSectionCell(grid, sections, t, pal)
		scale := r.tessScale(box)
		cell := paints[scale]
		if cell == nil {
			cell = r.tessPaint(scale)
			paints[scale] = cell
		}
		if cell != r {
			theme.rad = cell.sf(16)
		}
		// A tile's controls go first, for a finger on one to find it rather than the tile.
		controls := cell.tessTile(box, t, theme, adj, now)
		cell.tessAction(box, t.Feedback, theme, controls)
		for i := range controls {
			controls[i].tessRev = v.Rev
		}
		zones = append(zones, controls...)
		body := tessZone(box, t, v.Rev)
		if t.Robot.Floor() && (t.Rows > 1 || t.FullPage) && !t.Passive && !v.FeedStale {
			bounds := planFloor(box, t, now).floorBounds
			body.tessFloor = &bounds
		}
		// A tile with separate controls leaves its title free for swiping.
		// A simple level tile still uses the whole face as its slider.
		if len(controls) != 0 {
			body.adjust = nil
		}
		zones = append(zones, body)
	}
	zones = append(zones, grounds...)
	// No scroll: the page is what fits.
	for i := range zones {
		if zones[i].page > 0 {
			zones[i].tessRev = v.Rev
		}
	}
	r.setDash(zones, r.h)
}

// tessLightColor is a lit light's own color: Placed.Color, else its white's from Kelvin. False for a
// tile that is not a lit light, or a light that sends neither, which keeps the theme's accent.
func tessLightColor(t tessera.Placed) (color.RGBA, bool) {
	if !t.On || t.Gone {
		return color.RGBA{}, false
	}
	if t.Color.A != 0 {
		return t.Color, true
	}
	if t.Kelvin > 0 {
		return kelvinRGB(t.Kelvin), true
	}
	if t.HS != nil {
		return lerp(color.RGBA{255, 255, 255, 255}, hueRGB(t.HS[0]), t.HS[1]/100), true
	}
	return color.RGBA{}, false
}

// tessLegible is c stepped toward the theme's words until it reads at 3:1 on card, as a theme's accent
// does: a deep blue light on a dark theme, or a white one on a light theme, would hardly show.
func tessLegible(c, card color.RGBA, pal dashPal) color.RGBA {
	for i := 0; i < 10 && colorContrast(c, card) < 3; i++ {
		c = lerp(c, pal.text, 0.2)
	}
	return c
}

// tessTile draws one tile and returns exactly the controls it drew.
func (r *paint) tessTile(b image.Rectangle, t tessera.Placed, pal dashPal, adj dashAdjusting, now time.Time) []dashTile {
	card := pal.card
	if c, ok := swatches[t.Background]; ok {
		card = lerp(pal.card, c, 0.24)
	}
	if t.Confirm {
		card = lerp(pal.card, swatches["red"], 0.3)
	}
	if t.Button != nil && !t.Gone {
		r.tessButton(b, t, pal, card)
		return nil
	}
	// A light that is on is drawn in its own color, its card leaning a little to it as a drawn tile's
	// does; a reading on a swatch in the swatch's color. Each is kept readable on the card.
	light, isLight := tessLightColor(t)
	if isLight {
		card = lerp(card, light, tileOnTint)
	}
	r.card(b, pal.rad, card)
	if isLight {
		// The light's color stands in for the accent on this tile: its icon, bar, switch and controls.
		pal.active = tessLegible(light, card, pal)
		pal.accent = pal.active
	}
	if skinPack() == nil {
		r.roundStroke(b, pal.rad, 1, lerp(card, pal.text, .09))
	}
	// A binary sensor that is on (connected, open, moving) has no switch to say so: an outline says it.
	if t.On && !t.Gone && tesseraDomain(t.Entity) == "binary_sensor" {
		edge := pal.active
		if sw, ok := swatches[t.Background]; ok {
			edge = tessLegible(sw, card, pal)
		}
		r.roundStroke(b, pal.rad, r.sf(2), edge)
	}
	if t.Plugin != "" {
		r.tessPlugin(b, t, pal, card, now)
		return nil
	}
	if t.Face != nil && !t.Gone && !t.Confirm {
		if zones, drawn := r.tessFace(b, t, pal, card, now); drawn {
			return zones
		}
	}
	if t.Picture && !t.Gone && tessImageEntity.MatchString(t.Entity) {
		if shot := tessCams.frame(t.Entity, b.Size(), t.Whole, t.Refresh); shot != nil {
			draw.Draw(r.dst, b, shot, image.Point{}, draw.Src)
			if !t.Bare {
				fc := r.faces()
				fadeFoot(r.dst, b)
				r.text(fc.label, r.fit(fc.label, t.Name, b.Dx()-2*r.s(cardPad)), b.Min.X+r.s(cardPad), b.Max.Y-r.s(12), color.RGBA{255, 255, 255, 255})
			}
			r.roundPicture(b, pal.rad, pal.bg)
			return nil
		}
		// Until the first snapshot comes, the tile as any other: its icon and name.
	}
	// A player's cover behind its words, on a tile with the room (tessera_cover.go).
	over, c, covered := r.tessCoverTile(b, t, pal)
	if covered {
		pal, card = over, c
	}
	if t.Media != nil {
		if zones, ok := r.tessMediaTile(b, t, pal, card, adj, now, covered); ok {
			return zones
		}
		if t.Media.Auto && len(t.Controls) == 0 {
			t.Value = t.Media.State
		}
	}

	if t.Robot.Floor() && (t.Rows > 1 || t.FullPage) {
		return r.tessFloor(b, planFloor(b, t, now), t, pal, card)
	}
	if keys, ok := r.tessCompactKeys(b, t, pal, card, adj, tessControlRows(t), now); ok {
		return keys
	}
	if t.Face != nil && !t.Confirm && !t.Gone {
		switch t.Face.Kind {
		case "timer":
			t.Value = tessTimerCaption(t, now)
		case "glow":
			r.tessGlow(b, t, pal, card, adj)
			return nil
		case "window":
			if t.Face.Window != nil && b.Dy() >= 72 {
				pad := max(4, min(b.Dy(), b.Dx())/18)
				win := b.Inset(pad)
				win.Min.Y += min(win.Dy()/2, max(29, min(72, b.Dy()/3)))
				r.tessWindow(win, t, pal, card, now, adj)
				b.Max.Y = win.Min.Y
			}
		}
	}
	if l := t.Level; l != nil && !t.NoInline && l.Max > l.Min && !t.Confirm && !t.Gone && adj.entity == t.Entity && adj.kind == l.Kind {
		f := tessFrac(adj.value, l.Min, l.Max)
		edge := b.Min.X + int(float64(b.Dx())*f)
		r.roundFillClip(b, r.cardRadius(b, pal.rad), edge, lerp(card, pal.active, .25))
		t.Value = tessLevelLabel(t, dashboard.Adjust{Kind: l.Kind}, adj.value)
	}
	// Current weather and an explicit forecast may both receive days.
	// A wide span alone is not an instruction to replace the reading.
	if tesseraDomain(t.Entity) == "weather" && !t.Gone && !t.Confirm && r.tessWeatherTile(b, t, pal, card) {
		return nil
	}
	r.tessSummary(b, t, pal, card, adj)
	return nil
}
func tessBaselineGap(top, bottom font.Face, planned int) int {
	return max(planned, top.Metrics().Descent.Ceil()+bottom.Metrics().Ascent.Ceil()+1)
}

// tessControlRows are the rows of controls of t that can be drawn with what the tile says: a level for
// a setpoint or a slider, modes for a mode row, a volume for a player's.
func tessControlRows(t tessera.Placed) []string {
	var out []string
	for _, row := range t.Controls {
		switch {
		case row == "presets" && len(t.Presets) == 0:
		case row == "mode" && len(t.Modes) == 0:
		case row == "volume" && t.Volume < 0:
		case row == "stepper" && len(t.Choices) == 0 && t.Level == nil:
		case row == "tilt" && t.Tilt == nil && len(t.Keys[row]) == 0:
		case (row == "toggle" || row == "run" || row == "buttons" || row == "tilt-buttons") && len(t.Keys[row]) == 0:
		case row == "slider" && t.Level == nil:
		case row == "setpoint" && t.Level == nil && (t.Comfort == nil || t.Comfort.Stepper == nil):
		case (row == "brightness" || row == "position" || row == "speed") && t.Level == nil:
		default:
			out = append(out, row)
		}
	}
	return out
}

// tessControl draws one row of a tile's controls in a, and says where its keys and slider are: a
// player's back, play or pause and next; a cover's open, stop and close; a thermostat's step down and
// up around what it is set to, or its modes; a level as a bar a finger slides. k is the tile's scale.
func (r *paint) tessControl(row string, a image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA, adj dashAdjusting, k float64) []dashTile {
	sc := func(n int) int { return int(float64(n)*k + 0.5) }
	zone := func(at image.Rectangle, ctl string) dashTile {
		return dashTile{r: at, entity: t.Entity, tess: t.I + 1, ctl: ctl}
	}
	key := lerp(card, pal.sub, 0.16)
	button := func(at image.Rectangle, icon string, lit, disabled bool) {
		c, ic := key, pal.text
		if disabled {
			ic = lerp(key, pal.text, .38)
		} else if lit {
			c, ic = pal.accent, pal.bg
		}
		r.roundFill(at, float64(min(at.Dx(), at.Dy()))/2, c, c)
		r.tessKeyIcon(icon, at, min(r.s(sc(28)), min(at.Dx(), at.Dy())*3/4), ic)
	}
	keys := func(list []tessera.ControlKey) []dashTile {
		gap := tessKeyGap(a, len(list))
		w := min((a.Dx()-gap*(len(list)-1))/len(list), a.Dy()*2)
		x := a.Min.X + (a.Dx()-len(list)*w-(len(list)-1)*gap)/2
		var zones []dashTile
		for _, k := range list {
			at := image.Rect(x, a.Min.Y, x+w, a.Max.Y)
			switch {
			case !k.Disabled && row == "buttons" && tesseraDomain(t.Entity) == "vacuum":
				r.robotButton(at, k, pal, card)
			case !k.Disabled && row == "run" && k.ID == "run":
				r.tessRunKey(at, t.Entity, key, pal.text)
			case !k.Disabled && row == "toggle" && k.ID == "power" && (t.State == "on" || t.State == "off"):
				r.tessPowerKey(at, k.Lit, pal, key)
			default:
				button(at, k.Icon, k.Lit, k.Disabled)
			}
			id := k.ID
			if k.Disabled {
				// Consume this touch even if a new state enables the key
				// before the finger lifts. Never fall through to the tile.
				id = "disabled:" + id
			}
			zones = append(zones, zone(at, id))
			x += w + gap
		}
		return zones
	}
	if a.Dx() < 1 || a.Dy() < 1 {
		return nil
	}
	if list := t.Keys[row]; len(list) > 0 {
		return keys(list)
	}
	switch row {
	case "presets":
		return r.tessPresetKeys(a, t, pal, card)
	case "playback":
		return keys(newInlineRow(t, row).keys)
	case "setpoint", "stepper":
		if row == "setpoint" && t.Comfort != nil && t.Comfort.Stepper != nil {
			return r.tessClimateStep(a, t, pal, card, button)
		}
		// Kept together: the steps either side of the number, not at the far ends of a page.
		if extra := a.Dx() - a.Dy()*7; extra > 0 {
			a.Min.X, a.Max.X = a.Min.X+extra/2, a.Max.X-extra/2
		}
		if a.Dx() >= 132 && a.Dy() >= 36 {
			track := lerp(card, pal.sub, .075)
			r.roundFill(a, float64(min(a.Dx(), a.Dy()))/2, track, track)
			a = a.Inset(min(5, a.Dy()/16))
		}
		w := min(a.Dy()*3/2, max(min(tessMinKey, a.Dx()/3), a.Dx()/4))
		down, up := image.Rect(a.Min.X, a.Min.Y, a.Min.X+w, a.Max.Y), image.Rect(a.Max.X-w, a.Min.Y, a.Max.X, a.Max.Y)
		padding := min(10, max(1, a.Dx()/32))
		space := image.Rect(down.Max.X+padding, a.Min.Y, up.Min.X-padding, a.Max.Y)
		prev, next := "down", "up"
		var label string
		if len(t.Choices) > 0 && row == "stepper" {
			disabled := len(t.Choices) < 2
			button(down, "chevron-left", false, disabled)
			button(up, "chevron-right", false, disabled)
			prev, next, label = tessChoiceStep(t)
		} else if l := t.Level; l != nil {
			button(down, "minus", false, false)
			button(up, "plus", false, false)
			v := l.Value
			if adj.entity == t.Entity && adj.kind == l.Kind {
				v = adj.value
			}
			if l.Kind == "temperature" {
				// Keep the reported step precision. Omit the degree symbol
				// first if even the smallest face would clip the value.
				label = t.Numbers.Label(comfortNumber(v), "°")
				if r.width(r.textFacePx(true, 12), label) > space.Dx() {
					label = t.Numbers.Label(comfortNumber(v), "")
				}
			} else {
				label = tessLevelLabel(t, dashboard.Adjust{Kind: l.Kind}, v)
			}
		} else {
			return nil
		}
		r.tessOptionText(space, label, min(88, a.Dy()*3/4), true, pal.text)
		return []dashTile{zone(down, prev), zone(up, next)}
	case "mode":
		if len(t.Modes) == 0 {
			return nil
		}
		gap := tessKeyGap(a, len(t.Modes))
		n := len(t.Modes)
		w := (a.Dx() - gap*(n-1)) / n
		if w < 1 {
			return nil
		}
		labels := make([]string, n)
		for j, m := range t.Modes {
			if tesseraDomain(t.Entity) == "climate" {
				labels[j] = climateWord(m)
			} else {
				labels[j] = comfortModeWord(m)
			}
		}
		px := min(32, a.Dy()*5/12)
		var widths []int
		if tesseraDomain(t.Entity) == "climate" {
			widths, px = r.tessClimateWidths(labels, w, gap, px)
		}
		var zones []dashTile
		x := a.Min.X
		for j, m := range t.Modes {
			pad := min(gap, w/8)
			if widths != nil {
				w, pad = widths[j], min(6, gap)
			}
			at := image.Rect(x, a.Min.Y, x+w, a.Max.Y)
			x = at.Max.X + gap
			r.tessModeKey(at, m, labels[j], pad, px, t, pal, card)
			zones = append(zones, zone(at, "mode:"+m))
		}
		return zones
	}
	// A level: a bar the width of the row, filled to where it is.
	l := dashboard.Adjust{Entity: t.Entity}
	icon := "brightness-6"
	switch row {
	case "volume":
		l.Kind, l.Value, l.Max, l.Step, icon = "volume", math.Round(t.Volume*100), 100, 1, "volume-high"
	case "tilt":
		if t.Tilt == nil {
			return nil
		}
		l.Kind, l.Value, l.Min, l.Max, l.Step, icon = t.Tilt.Kind, t.Tilt.Value, t.Tilt.Min, t.Tilt.Max, t.Tilt.Step, "blinds"
	default:
		if t.Level == nil {
			return nil
		}
		l.Kind, l.Value, l.Min, l.Max, l.Step = t.Level.Kind, t.Level.Value, t.Level.Min, t.Level.Max, t.Level.Step
		icon = map[string]string{"position": "window-shutter-open", "speed": "fan"}[row]
		switch l.Kind {
		case "value":
			icon = "tune"
		case "humidity":
			icon = "water-percent"
		default:
			if icon == "" {
				icon = "brightness-6"
			}
		}
	}
	v := l.Value
	if adj.entity == t.Entity && adj.kind == l.Kind {
		v = adj.value
	}
	if l.Max <= l.Min {
		return nil
	}
	if row == "position" || row == "tilt" {
		z := zone(a, "slider")
		z.adjust = &l
		z.tessTrack = r.tessWindowRail(a, t, row, v, pal, card)
		return []dashTile{z}
	}
	if l.Kind == "brightness" && t.Lamp != nil {
		z := zone(a, "slider")
		z.adjust = &l
		z.tessTrack = r.tessBrightnessBar(a, t, pal, card, adj)
		return []dashTile{z}
	}
	frac := tessFrac(v, l.Min, l.Max)
	if l.Kind == "value" || l.Kind == "humidity" || l.Kind == "percentage" {
		label := tessLevelLabel(t, l, v)
		if l.Kind == "percentage" && t.Fan != nil && !t.On && !(adj.entity == t.Entity && adj.kind == l.Kind) {
			icon, label = "fan-off", fanWord("off")
		}
		r.tessLevelBar(a, t, l.Kind, icon, label, frac, pal, card)
	} else {
		r.roundFill(a, float64(a.Dy())/2, key, key)
		r.roundFillClip(a, float64(a.Dy())/2, a.Min.X+int(float64(a.Dx())*frac), lerp(card, pal.active, 0.55))
		pad := max(2, min(a.Dy()/6, a.Dx()/12))
		text := a
		text.Min.X += pad
		text.Max.X -= pad
		if a.Dx() >= 76 {
			side := min(a.Dy(), a.Dx()/3)
			r.tessKeyIcon(icon, image.Rect(text.Min.X, a.Min.Y, text.Min.X+side, a.Max.Y), side/2, pal.text)
			text.Min.X += side
		}
		r.tessLine(text, tessLevelLabel(t, l, v), min(32, a.Dy()/2), true, pal.text)
	}
	z := zone(a, "slider")
	z.adjust = &l
	return []dashTile{z}
}

// tessFrac is how far v is from lo to hi, from 0 to 1: 0 for a value that is not a number, which would
// otherwise come to any width at all.
func tessFrac(v, lo, hi float64) float64 {
	f := (v - lo) / (hi - lo)
	if math.IsNaN(f) {
		return 0
	}
	return min(max(f, 0), 1)
}

func tesseraDomain(entity string) string {
	for i := range len(entity) {
		if entity[i] == '.' {
			return entity[:i]
		}
	}
	return entity
}

// tessTap is a tap on the Tessera page: a tile does what it is for, a dot or the way back goes to its
// page, and a tap on none of them starts a voice turn, as a tap on the clock does while Tap on the clock
// is Assist.
func (d *Display) tessTap(x, y int) {
	t, sheet, ok := d.tessTarget(x, y)
	if !ok {
		return
	}
	if sheet {
		d.colorTap(x, y)
		return
	}
	d.tessTapZone(t)
}

func (d *Display) tessTapZone(t *dashTile) {
	if d.tessDockTap(t, time.Now()) {
		return
	}
	if tessera.PanelOpen() {
		if t != nil && t.tessPanel && t.tessCurrent() {
			if t.tessGrant != 0 && tesseraDomain(t.entity) == "cover" {
				tessera.CoverControl(t.tess-1, t.entity, t.tessRev, t.tessGrant, t.ctl, 0)
			} else if strings.HasPrefix(t.ctl, "edit:") {
				if tesseraDomain(t.entity) == "todo" {
					tessera.EditTask(t.tess-1, t.entity, t.tessRev, t.ctl, t.tessGrant)
				} else {
					tessera.Edit(t.tess-1, t.entity, t.tessRev, t.ctl)
				}
			} else if t.tessRange != nil {
				t.tessRange.Press(t.tess-1, t.entity, t.tessRev, t.ctl)
			} else if strings.HasPrefix(t.ctl, "panel-") {
				tessera.PanelNav(t.tess-1, t.entity, t.tessRev, t.ctl)
			} else {
				d.tessControl(t.tess-1, t.entity, t.ctl)
			}
			d.wake()
		}
		return
	}
	switch {
	case t == nil:
		if config.Get().Screen.ClockTap == "" {
			tessAssist()
		}
	case t.page > 0:
		d.tessNavigate(t.page-1, t.tessRev, t.ctl == "page-back")
	case t.tess > 0 && !t.tessCurrent():
		return // the active layout or this tile changed after the frame
	case t.tessBar != nil:
		d.mu.Lock()
		page := d.tessPage
		d.mu.Unlock()
		if t.tessBar.Open(page) {
			if t.tessBar.Detail {
				d.tessDetail(t)
			}
			d.wake()
		}
	case t.tess > 0 && t.ctl == consoleArc:
		return // only a deliberate turn of the dial can set a level
	case t.tess > 0 && t.ctl == consoleMore:
		d.tessDetail(t) // a lock has only this local, non-mutating key
	case t.tess > 0 && strings.HasPrefix(t.ctl, consoleKey):
		tessera.ConsoleControl(t.tess-1, t.entity, t.tessRev, t.tessGrant, strings.TrimPrefix(t.ctl, consoleKey), 0)
		d.wake()
	case t.tess > 0 && tesseraDomain(t.entity) == "media_player" && strings.HasPrefix(t.ctl, "tile:"):
		playerControl(t.tess-1, t.entity, t.tessRev, t.tessGrant, t.ctl, 0)
		d.wake()
	case t.tess > 0 && strings.HasPrefix(t.ctl, "edit:"):
		tessera.Task(t.tess-1, t.entity, t.tessRev, t.ctl, t.tessGrant)
		d.wake()
	case t.tessRange != nil:
		t.tessRange.Press(t.tess-1, t.entity, t.tessRev, t.ctl)
	case t.tess > 0 && t.ctl == tessMore:
		d.tessDetail(t)
	case t.tess > 0 && t.entity == "screen.energy" && strings.HasPrefix(t.ctl, "energy:"):
		if tessera.OpenEnergy(t.tess-1, t.entity, t.tessRev, t.tessGrant, strings.TrimPrefix(t.ctl, "energy:")) {
			d.wake()
		}
	case t.tess > 0 && t.ctl == "vacuum-rooms" && tesseraDomain(t.entity) == "vacuum":
		d.tessRobotSheet(t)
	case t.tess > 0 && t.ctl == "vacuum-routines" && tesseraDomain(t.entity) == "vacuum":
		if tessera.OpenPanel(t.tess-1, t.entity, t.tessRev) {
			d.wake()
		}
	case t.tess > 0 && t.ctl != "":
		d.tessControl(t.tess-1, t.entity, t.ctl)
	case t.tess > 0 && d.tessManager(t, false):
		return
	case t.tess > 0 && strings.HasPrefix(t.entity, "plugin:"):
		plugin, _, _ := strings.Cut(strings.TrimPrefix(t.entity, "plugin:"), ".")
		if tessPluginTap(plugin) {
			d.wake()
		}
	case t.tess > 0 && isTessPage(t.entity):
		p, _ := tessera.PageOf(t.entity)
		d.tessGo(p)
	case t.tess > 0 && t.entity == "screen.settings":
		d.askFirst(func() { d.showSheet(true) })
	case t.tess > 0 && tesseraDomain(t.entity) == "camera":
		slog.Info("tessera camera", "entity", t.entity)
		go home.Get().ShowCamera(t.entity, cameraScreenTime())
	case t.tess > 0:
		if tessera.TapShown(t.tess-1, t.entity, t.tessRev, t.tessService) {
			d.tessDetail(t)
		}
	}
}

// isTessPage is whether a tile is Tessera's "go to page" one.
func isTessPage(entity string) bool {
	_, ok := tessera.PageOf(entity)
	return ok
}

// tessAssist starts a voice turn, or answers or ends the one under way, where there are microphones to
// take one; a variable for the tests.
var tessAssist = func() {
	if hasMicrophone() {
		voice.Get().Action()
	}
}

// tessRoute is the player a play or pause, next or back on a player go to: Music Assistant's while it
// plays there, as on the drawn dashboard. A variable so that a test asks no Home Assistant.
var tessRoute = dashboard.TransportTo

// tessKeys are a player's keys, by the controls' names for them.
var tessKeys = map[string]string{"prev": "media_player.media_previous_track", "play": "media_player.media_play_pause",
	"next": "media_player.media_next_track"}

// tessControl is a tap on one of tile i's controls. A player's keys go where the drawn dashboard's do,
// worked out off the finger's goroutine.
func (d *Display) tessControl(i int, entity, ctl string) {
	if service, ok := tessKeys[ctl]; ok && tessera.MediaKeys(i, entity, ctl) {
		slog.Info("tessera control", "entity", entity, "service", service)
		go func() { tessera.Call(tessRoute(entity), service, nil) }()
		return
	}
	tessera.Control(i, entity, ctl)
}

// tessHold is a finger coming down on the Tessera page; what it does is decided as it moves.
func (d *Display) tessHold(x, y int) {
	t, sheet, ok := d.tessTarget(x, y)
	if !ok {
		return
	}
	if sheet {
		if d.playerHold(x, y) {
			return
		}
		d.drawnHold(x, y) // the sheet's, as on the drawn dashboard
		d.keepLampKey(x, y)
		return
	}
	clock := d.tessClockPanel()
	d.mu.Lock()
	d.dashDrag.clockPanel = clock
	d.dashDrag.at, d.dashDrag.tile, d.dashDrag.down = image.Pt(x, y), t, true
	d.tessHistoryTouch(t, x)
	d.mu.Unlock()
}

// tessMove is the finger moving: along a tile with a level, the level follows it; across anything else,
// the page follows when it lifts.
func (d *Display) tessMove(x, y int) {
	if d.colorOpen() {
		if d.playerMove(x, y) || d.lampNumberDrag(x, y, false) || d.cancelLampSlide(x, y) {
			return
		}
		d.drawnMove(x, y)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	dr := &d.dashDrag
	if dr.releaseKey != nil && dr.tile != nil && !image.Pt(x, y).In(dr.tile.r) {
		// Crossing the boundary ends the hold even if it started
		// just one pixel inside. Moving back cannot restart it.
		dr.moved = true
		return
	}
	if dr.accent != nil {
		dr.accent.strip.at = image.Pt(x, y)
		d.wake()
		return
	}
	if dr.tile != nil && dr.tile.ctl == consoleArc {
		d.tessDialMove(dr, image.Pt(x, y))
		return
	}
	if d.tessHistoryTouch(dr.tile, x) {
		return
	}
	dx, dy := x-dr.at.X, y-dr.at.Y
	if abs(dx) > holdStill || abs(dy) > holdStill {
		dr.moved = true
	}
	threshold := d.r.s(slideStart)
	horizontal := abs(dx) > threshold && abs(dx) > abs(dy)
	vertical := dr.tile != nil && dr.tile.adjust != nil && dr.tile.tessVertical
	alongY := vertical && abs(dy) > threshold && abs(dy) > abs(dx)
	if !dr.sliding && !dr.scrolling && (horizontal || alongY) {
		if dr.tile != nil && dr.tile.adjust != nil && (alongY || !vertical) {
			dr.sliding = true
			dr.at = image.Pt(x, y) // ignore the initial slack on relative sliders
		} else {
			dr.scrolling = true // a swipe across the page
		}
		// A hold that opened no sheet is a slide or a swipe now: its lift acts, and nothing is pressed.
		dr.held = false
		d.press = pressState{}
	}
	if dr.sliding {
		a := dr.tile.adjust
		dr.value = dr.tile.tessSlide(dr.at, x, y)
		d.dashAdjust = dashAdjusting{entity: a.Entity, kind: a.Kind, value: dr.value}
	}
}

// tessRelease is the finger lifting: a slide sets its level, and a swipe far enough turns to the next
// page or the one before, of those the dots show. A finger that stayed put until it was a long press
// opened the tile's sheet then (tileHeld), and lifts on nothing.
func (d *Display) tessRelease(x, y int) {
	if d.tessAccentRelease(x, y) {
		return
	}
	if d.playerRelease(x, y) || d.lampNumberDrag(x, y, true) || d.cancelLampKey(x, y) {
		return
	}
	if d.colorOpen() {
		d.drawnRelease(x, y)
		return
	}
	d.mu.Lock()
	dr := d.dashDrag
	d.dashDrag = drawnDrag{}
	d.dashAdjust = dashAdjusting{}
	page := d.tessPage
	d.mu.Unlock()
	switch {
	case dr.releaseKey != nil:
		dr.releaseKey()
	case dr.held:
	case dr.tile != nil && dr.tile.ctl == consoleArc:
		d.tessDialRelease(dr, image.Pt(x, y))
	case dr.tile != nil && strings.HasPrefix(dr.tile.ctl, consoleKey):
		// Keys take taps only. A drag, even a slight one, does nothing.
	case dr.sliding && dr.tile != nil && dr.tile.adjust != nil && dr.tile.tessCurrent():
		if !dr.tile.tessTrack.Empty() {
			dr.value = dr.tile.tessSlide(dr.at, x, y)
		}
		if t := dr.tile; t.tessPanel && t.tessGrant != 0 && tesseraDomain(t.entity) == "cover" {
			tessera.CoverControl(t.tess-1, t.entity, t.tessRev, t.tessGrant, t.adjust.Kind, dr.value)
			break
		}
		slog.Info("tessera slide", "entity", dr.tile.adjust.Entity, "to", dr.value)
		tessera.Adjust(dr.tile.tess-1, dr.tile.entity, dr.tile.adjust.Kind, dr.value)
	case dr.scrolling && dr.tile != nil && dr.tile.tessPanel && tesseraDomain(dr.tile.entity) == "todo":
		if dx := dr.at.X - x; dx >= max(34, min(100, d.r.s(tessSwipe))) && dx > 2*abs(y-dr.at.Y) && y >= dr.tile.r.Min.Y && y < dr.tile.r.Max.Y {
			d.tessTaskOptions(dr.tile, dr.at)
		}
	case dr.scrolling && dr.clockPanel != nil:
		if abs(x-dr.at.X) > d.r.s(tessSwipe) {
			d.tessClockTurn(dr.clockPanel, x < dr.at.X)
		}
	case dr.scrolling && !tessera.PanelOpen() && abs(x-dr.at.X) > d.r.s(tessSwipe):
		v, _ := tessera.Pages()
		if v.Navigation.NoSwipes || page < 0 || page >= len(v.Pages) || v.Pages[page].Excluded || dr.tile != nil && dr.tile.tessRev != v.Rev {
			break
		}
		step := 1
		if x > dr.at.X {
			step = -1
		}
		if next, ok := turnPage(v, page, step); ok {
			d.tessNavigate(next, v.Rev, false)
		}
	case d.wanderedTap(dr, x, y) && dr.tile.sameTessZone(d.tileAt(dr.at.X, dr.at.Y)):
		d.tessTapZone(dr.tile)
	}
	d.wake()
}

// turnPage steps among the pages shown by the dots, optionally looping at either end. A
// detail page turns to the home page's neighbors as if it were the home page.
func turnPage(v tessera.View, page, step int) (int, bool) {
	var shown []int
	at := -1
	for i, p := range v.Pages {
		if p.Excluded {
			continue
		}
		if i == page || page >= 0 && page < len(v.Pages) && v.Pages[page].Excluded && i == v.Home {
			at = len(shown)
		}
		shown = append(shown, i)
	}
	next := at + step
	if v.Navigation.Loop && at >= 0 && len(shown) > 1 {
		next = (next + len(shown)) % len(shown)
	}
	if at < 0 || next < 0 || next >= len(shown) {
		return 0, false
	}
	return shown[next], true
}

// setpointText picks the face and text for a setpoint that has room pixels between the keys: the
// face steps down while the number is wider than that, then the degree sign goes, and only last the
// decimal, since a rounded 21.5 reads 22 and a tap on + to 22 would then seem to do nothing. A number
// that fits is drawn as before, at size.
func (r *paint) setpointText(v float64, size, room int) (font.Face, string) {
	tenths := strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
	forms := []string{tenths + "°", tenths, strconv.FormatFloat(math.Round(v), 'f', -1, 64)}
	var face font.Face
	var s string
	for _, s = range forms {
		for sz := size; sz >= max(size*6/10, 1); sz -= max(size/10, 1) {
			face = r.textFace(true, sz)
			if face == nil || r.width(face, s) <= room {
				return face, s
			}
		}
	}
	return face, s
}

// confirmLabel is what the button on a tile asking to be sure says the second tap does: a cover
// opens, a lock unlocks.
func confirmLabel(entity string) string {
	if tesseraDomain(entity) == "cover" {
		return tr("ui_open")
	}
	return tr("ui_unlock")
}
