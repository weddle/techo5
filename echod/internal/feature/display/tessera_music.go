//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"time"

	"golang.org/x/image/font"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Media controls have two distinct grips. The tall fader runs up the
// right edge of an inline card. The full player's volume runs across the
// bottom. The bars are never buttons on the surrounding tile.
func (r *paint) tessVolume(at image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, adj dashAdjusting, vertical bool) dashTile {
	level := dashboard.Adjust{Entity: t.Entity, Kind: "volume", Value: math.Round(t.Volume * 100), Max: 100, Step: 1}
	v := level.Value
	if adj.entity == t.Entity && adj.kind == "volume" {
		v = adj.value
	}
	track := at
	muteKey := t.Media != nil && t.Media.Controls != nil && t.Media.Controls.TileVolume && t.Media.Controls.HasMute
	if vertical {
		f := clamp01(v / 100)
		trackFill := lerp(card, p.accent, .2)
		glyph, fill := "volume-high", p.accent
		if t.Media != nil && t.Media.Muted {
			glyph, fill = "volume-off", p.sub
		}
		rad := float64(at.Dx()) * .29
		r.roundFill(at, rad, trackFill, trackFill)
		h := int(f*float64(at.Dy()) + .5)
		if h > 0 {
			lit := at
			lit.Min.Y = at.Max.Y - h
			r.roundFill(lit, min(rad, float64(h)/2), fill, fill)
			if h > at.Dx()/2 {
				size := max(2, at.Dx()/23)
				y := lit.Min.Y + size*3
				line := image.Rect(at.Min.X+at.Dx()/4, y, at.Max.X-at.Dx()/4, y+size)
				r.roundFill(line, float64(size)/2, p.bg, p.bg)
			}
		}
		if adj.entity == t.Entity && adj.kind == "volume" {
			label := tessBand(at, 33, 67)
			y := label.Min.Y + label.Dy()/2
			label.Min.Y, label.Max.Y = y-at.Dx()/3, y+at.Dx()/3
			r.roundFill(label, rad, card, card)
			r.tessLine(label, t.Numbers.Percent(int(v)), at.Dx()/3, true, p.text)
		} else {
			if muteKey {
				glyph = ""
			}
			r.tessFaderLabel(at, h, glyph, t.Numbers.Percent(int(v)), trackFill, fill)
		}
	} else if t.Media != nil && (!t.Media.Full || at.Dx() < 6*tessMinKey) {
		glyph := "volume-high"
		if t.Media.Muted {
			glyph = "volume-off"
		}
		if muteKey {
			glyph = ""
		}
		r.tessLevelBar(at, t, "volume", glyph, t.Numbers.Percent(int(v)), clamp01(v/100), p, card)
	} else {
		track = r.tessVolumeRail(at, t, p, card, v, !muteKey)
		at = track
	}
	return dashTile{r: at, ctl: "slider", tess: t.I + 1, entity: t.Entity, adjust: &level, tessVertical: vertical, tessTrack: track}
}

// Keep the speaker and reading on one solid colour, clear of the grip.
// The entire fader remains a single slider, without a separate mute key.
func (r *paint) tessFaderLabel(at image.Rectangle, h int, glyph, value string, empty, fill color.RGBA) {
	guard := max(10, at.Dx()/5)
	room := at.Dy()/2 - guard
	ground := empty
	if h >= at.Dy()/2 {
		at.Min.Y = at.Max.Y - h + guard
		ground = fill
	} else {
		at.Max.Y -= h
	}
	ink := rgb(0xffffff)
	if colorContrast(ink, ground) < 4.5 {
		ink = rgb(0)
	}
	if glyph == "" {
		r.tessLine(at, value, min(28, at.Dx()/3), true, ink)
		return
	}
	side := min(56, at.Dx()*3/5, room*2/3)
	// Size the pair for the tighter half so the reading stays visible
	// across the whole range. Keep at least 16 px for the number.
	if paired := min(side, room/2); at.Dx() >= 58 && paired/2 >= 16 {
		side = paired
		words := at
		at.Max.Y = at.Min.Y + at.Dy()/2 + side/5
		words.Min.Y, words.Max.Y = at.Max.Y, at.Max.Y+side*2/3
		at.Min.Y = at.Max.Y - side
		r.tessLine(words, value, side/2, true, ink)
	}
	r.tessKeyIcon(glyph, at, side, ink)
}

// Show the stored level even when muted. The player can replace the
// speaker icon with a separate mute key outside this slider.
func (r *paint) tessVolumeRail(at image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, v float64, speaker bool) image.Rectangle {
	side := min(at.Dy(), at.Dx()/6)
	if !speaker {
		side = min(at.Dy(), max(24, side))
	}
	glyph, ink, fill := "volume-high", p.text, p.accent
	if t.Media != nil && t.Media.Muted {
		glyph, ink, fill = "volume-off", p.sub, p.sub
	}
	track := at
	if speaker {
		icon := at
		icon.Max.X = icon.Min.X + side
		r.tessKeyIcon(glyph, icon, side*2/3, ink)
		track.Min.X = icon.Max.X
	}
	label := at
	label.Min.X = label.Max.X - min(at.Dx()/4, side*3/2)
	r.tessLine(label, t.Numbers.Percent(int(v)), min(28, side/2), true, p.text)
	track.Min.X += side / 4
	track.Max.X = label.Min.X - side/4
	mid := at.Min.Y + at.Dy()/2
	thick := max(2, side/7)
	bar := image.Rect(track.Min.X, mid-thick, track.Max.X, mid+thick)
	x := bar.Min.X + int(clamp01(v/100)*float64(max(0, bar.Dx()-1)))
	base := lerp(card, p.accent, .2)
	r.roundFill(bar, float64(thick), base, base)
	r.roundFillClip(bar, float64(thick), x, fill)
	handle := min(side/4, thick*2)
	r.roundFill(image.Rect(x-handle, mid-handle, x+handle, mid+handle), float64(handle), ink, ink)
	return track
}

func (r *paint) tessTransport(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, center bool) []dashTile {
	d := min(b.Dy(), (b.Dx()-6)*10/33)
	if d < 16 {
		return nil
	}
	gap := min(max(3, d/8), (b.Dx()-3*d)/2)
	w := 3*d + 2*gap
	x := b.Min.X
	if center {
		x += (b.Dx() - w) / 2
	}
	mid := b.Min.Y + b.Dy()/2
	var zones []dashTile
	for _, k := range newInlineRow(t, "playback").keys {
		id := k.ID
		ink, fill := p.text, lerp(card, p.sub, .15)
		side := d
		if k.Disabled {
			id = "disabled:" + id
			ink = lerp(fill, p.sub, .5)
		} else if id == "play" {
			fill, ink = p.accent, p.bg
		}
		if center && k.ID != "play" {
			side = d * 3 / 4
		}
		key := image.Rect(x+(d-side)/2, mid-side/2, x+(d-side)/2+side, mid-side/2+side)
		r.roundFill(key, float64(side)/2, fill, fill)
		r.tessKeyIcon(k.Icon, key, side*3/5, ink)
		zones = append(zones, dashTile{r: image.Rect(x, mid-d/2, x+d, mid-d/2+d), entity: t.Entity, tess: t.I + 1, ctl: id})
		x += d + gap
	}
	return zones
}

const tessTrackPairHeight = 40

func tessTrackText(m *tessera.Playback) (string, string) {
	title, artist := m.Title, m.Artist
	if title == "" {
		switch {
		case artist != "":
			title, artist = artist, ""
		case m.Album != "":
			title = m.Album
		default:
			title = m.State
		}
	}
	if m.Album != "" && m.Album != title && m.Album != artist {
		if artist != "" {
			artist += " · "
		}
		artist += m.Album
	}
	return title, artist
}

// A playback-only row has no fader to report the saved level. Fit it
// after choosing the player name and type size, without removing track
// text or splitting a localized percentage across lines.
func (r *paint) tessPlaybackCaption(t tessera.Placed, face font.Face, width, rows int, lines []string) []string {
	m := t.Media
	if len(lines) == 0 || !playerTransport(m) || !m.Auto || m.Following || t.Gone || t.Passive || t.Confirm || t.NoInline ||
		!(t.Volume >= 0 && t.Volume <= 1) || !m.Full && (t.Rows != 1 || t.Cols < 2) {
		return lines
	}
	level := t.Numbers.Percent(int(math.Round(t.Volume * 100)))
	if m.Muted {
		level = tr("ui_muted") + " · " + level
	}
	// Keep an artist together below the title. Never split a title on
	// punctuation that might be part of its name.
	if rows >= 2 && m.Artist != "" && len(m.Title)+len(m.Artist) <= 384 &&
		t.Value == m.Title+" · "+m.Artist && r.width(face, m.Artist) <= width {
		if first := m.Title + " · " + level; r.width(face, first) <= width {
			return []string{first, m.Artist}
		}
		if rows >= 3 && r.width(face, m.Title) <= width && r.width(face, level) <= width {
			return []string{m.Title, m.Artist, level}
		}
	}
	last := len(lines) - 1
	if joined := lines[last] + " · " + level; r.width(face, joined) <= width {
		lines[last] = joined
	} else if rows > len(lines) && r.width(face, level) <= width {
		lines = append(lines, level)
	}
	return lines
}

func (r *paint) tessTrackWords(b image.Rectangle, t tessera.Placed, p dashPal, center bool) {
	if t.Media == nil || b.Empty() {
		return
	}
	title, artist := tessTrackText(t.Media)
	px := min(54, max(18, b.Dx()/10), b.Dy()*2/3)
	if center && b.Dy() <= 116 {
		px = min(px, 40)
	}
	// Wrap long names at grapheme boundaries before scaling the entire
	// title down. A short title and byline should stay together.
	if b.Dy() >= 60 {
		name := r.textFacePx(true, min(32, px))
		sub := r.textFacePx(false, min(22, max(12, px*2/3)))
		if name != nil && sub != nil && (r.width(name, title) > b.Dx() || r.width(sub, artist) > b.Dx()) {
			// Only the header should carry the playback level.
			t.Name, t.Value, t.Media = title, artist, nil
			r.tessEntityWords(b, t, min(36, px), center, p.text, p.sub)
			return
		}
	}
	if artist != "" && b.Dy() >= tessTrackPairHeight {
		height := min(b.Dy(), max(42, px*9/4))
		b.Min.Y += (b.Dy() - height) / 2
		b.Max.Y = b.Min.Y + height
		r.tessLabel(tessBand(b, 55, 100), artist, min(32, px*2/3), false, p.sub, center)
		b = tessBand(b, 0, 55)
	}
	r.tessLabel(b, title, px, true, p.text, center)
}

// The sender omits the content type. Give an untimed track an empty
// rail with no knob, clock or seek target. On a player that already
// names the state, mark playback without repeating the same word.
func (r *paint) tessUntimed(b image.Rectangle, p dashPal, card color.RGBA, hasStatus bool) {
	mid := b.Min.Add(b.Max).Div(2)
	half := min(88, b.Dx()/4)
	ink := tessLegible(p.accent, card, p)
	if hasStatus {
		w := max(2, min(5, b.Dy()/8))
		half = 8 * w
		for i, scale := range [...]int{3, 6, 4, 7, 3} {
			x, h := mid.X+(i-2)*w*2, w*scale/2
			r.roundFill(image.Rect(x-w/2, mid.Y-h, x+(w+1)/2, mid.Y+h), float64(w)/2, ink, ink)
		}
	} else {
		label := image.Rect(mid.X-half+6, b.Min.Y, mid.X+half-6, b.Max.Y)
		r.tessLine(label, mediaWord(6), min(22, max(14, b.Dx()/18)), true, ink)
	}
	dim := lerp(card, p.sub, .36)
	r.roundFill(image.Rect(b.Min.X, mid.Y-2, mid.X-half, mid.Y+2), 2, dim, dim)
	r.roundFill(image.Rect(mid.X+half, mid.Y-2, b.Max.X, mid.Y+2), 2, dim, dim)
}

// Return the rail by itself. A seekable player card uses it for touch;
// the inline tile and all other players keep a read-only timeline.
func (r *paint) tessTimeline(b image.Rectangle, m *tessera.Playback, elapsed int, p dashPal, card color.RGBA) image.Rectangle {
	left := libDuration(elapsed)
	if elapsed == 0 {
		left = "0:00"
	}
	w := min(104, b.Dx()/5, max(48, b.Dy()*3))
	size := min(22, max(14, b.Dx()/18))
	r.tessLine(image.Rect(b.Min.X, b.Min.Y, b.Min.X+w, b.Max.Y), left, size, false, p.sub)
	r.tessLine(image.Rect(b.Max.X-w, b.Min.Y, b.Max.X, b.Max.Y), libDuration(m.Duration), size, false, p.sub)
	y := b.Min.Y + b.Dy()/2
	bar := image.Rect(b.Min.X+w+4, y-2, b.Max.X-w-4, y+2)
	dimmed := lerp(card, p.sub, .36)
	r.roundFill(bar, 2, dimmed, dimmed)
	r.roundFillClip(bar, 2, bar.Min.X+int(int64(bar.Dx())*int64(elapsed)/int64(m.Duration)), p.accent)
	return image.Rect(bar.Min.X, b.Min.Y, bar.Max.X, b.Max.Y)
}

func tessSleeveBox(b image.Rectangle) image.Rectangle {
	d := min(b.Dx(), b.Dy())
	x, y := b.Min.X+(b.Dx()-d)/2, b.Min.Y+(b.Dy()-d)/2
	return image.Rect(x, y, x+d, y+d)
}

func (r *paint) tessEmptySleeve(art image.Rectangle, p dashPal, card color.RGBA) {
	d := art.Dx()
	r.roundFill(art, float64(d)/11, lerp(card, p.accent, .25), lerp(card, p.accent, .08))
	r.tessKeyIcon("music-note", art, d/2, p.accent)
}

func (r *paint) tessSleeve(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	if min(b.Dx(), b.Dy()) < 24 {
		return
	}
	art := tessSleeveBox(b)
	if img := tessCovers.frame(t.Entity, t.Cover, art.Size()); img != nil {
		draw.Draw(r.dst, art, img, image.Point{}, draw.Src)
		r.roundPicture(art, float64(art.Dx())/11, card)
		return
	}
	if t.Media != nil && t.Media.Title == "" {
		icon := "speaker"
		if playerOff(t) {
			icon = "power"
		}
		fill := lerp(card, p.sub, .12)
		r.roundFill(art, float64(art.Dx())/11, fill, fill)
		r.tessKeyIcon(icon, art, min(96, art.Dx()/3), p.sub)
		return
	}
	r.tessEmptySleeve(art, p, card)
}

func (r *paint) tessPlayerBody(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, adj dashAdjusting, now time.Time) []dashTile {
	var zones []dashTile
	h := b.Dy()
	beside := t.Media.Full && b.Dx() >= 420 && b.Dx() >= 2*h
	if beside {
		art := b
		art.Max.X = art.Min.X + min(h, b.Dx()/3)
		r.tessSleeve(art, t, p, card)
		b.Min.X = art.Max.X + max(8, h/9)
	}
	if playerVolume(t) && slices.Contains(t.Controls, "volume") {
		height := min(68, max(28, h*11/100), h/4)
		at := b
		at.Min.Y = at.Max.Y - height
		zones = append(zones, r.playerTileVolume(at, t, p, card, adj, false)...)
		b.Max.Y = at.Min.Y - max(2, h/48)
	}
	if slices.Contains(t.Controls, "playback") && playerTransport(t.Media) {
		height := min(104, max(35, h*15/100), b.Dy()/2)
		at := b
		at.Min.Y = at.Max.Y - height
		zones = append(zones, r.tessTransport(at, t, p, card, true)...)
		b.Max.Y = at.Min.Y - max(2, h/48)
	}
	if b.Dy() > 128 && b.Dx() > 210 {
		row := b
		row.Min.Y = row.Max.Y - min(40, h/10)
		if elapsed, ok := t.Media.Elapsed(now, t.On); ok {
			r.tessTimeline(row, t.Media, elapsed, p, card)
			b.Max.Y = row.Min.Y
		} else if !t.Media.UntimedSince.IsZero() {
			// Reserve the row during the grace period to keep the
			// sleeve at the same size when the status appears.
			if t.Media.Untimed(now) {
				r.tessUntimed(row, p, card, t.Media.Full)
			}
			b.Max.Y = row.Min.Y
		}
	}
	text := b
	if !beside && b.Dy() >= 115 {
		// Keep both lines when rounding the space below the sleeve.
		text.Min.Y = text.Max.Y - min(108, max(tessTrackPairHeight, b.Dy()*34/100))
		art := b
		art.Max.Y = text.Min.Y - max(4, h/36)
		r.tessSleeve(art, t, p, card)
	} else if !beside && b.Dx() >= 152 && b.Dy() >= 38 {
		art := b
		art.Max.X = art.Min.X + min(b.Dy(), b.Dx()/4)
		r.tessSleeve(art, t, p, card)
		text.Min.X = art.Max.X + 6
	}
	r.tessTrackWords(text, t, p, true)
	return zones
}

// A stacked placeholder leaves one third of the height for metadata.
// On a shorter card keep that space for wrapping if either line is long.
func (r *paint) tessPlaceholderFits(b image.Rectangle, m *tessera.Playback) bool {
	if b.Dy() >= 150 {
		return true
	}
	if b.Dy()/3 < tessTrackPairHeight {
		return false
	}
	title, artist := tessTrackText(m)
	name, sub := r.textFacePx(true, 18), r.textFacePx(false, 14)
	return name != nil && sub != nil && r.width(name, title) <= b.Dx() && r.width(sub, artist) <= b.Dx()
}

func (r *paint) tessMediaTile(box image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, adj dashAdjusting, now time.Time, covered bool) ([]dashTile, bool) {
	m := t.Media
	if m == nil || t.Confirm || t.Gone {
		return nil, false
	}
	pad := max(4, min(r.s(11), min(box.Dx(), box.Dy())/14))
	b := box.Inset(pad)
	if b.Dx() < 88 || b.Dy() < 58 {
		return nil, false
	}
	head := t
	if m.Auto {
		head.Value = m.State
	}
	if playerOff(t) {
		return r.playerDormant(b, head, p, card), true
	}
	if m.Full && b.Dy() >= 136 && b.Dx() >= 140 {
		// Bound extreme Panels as one composition, keeping the title,
		// sleeve and controls within reach of each other.
		x := max(0, (b.Dx()-max(660, 2*b.Dy()))/2)
		y := max(0, (b.Dy()-max(500, 2*b.Dx()))/2)
		b = image.Rect(b.Min.X+x, b.Min.Y+y, b.Max.X-x, b.Max.Y-y)
		if m.Auto && m.Title == "" && m.Artist == "" && m.Album == "" {
			head.Value = ""
		}
		label := b
		label.Max.Y = label.Min.Y + min(72, max(28, b.Dy()/6))
		zones := r.playerTileHeader(label, head, p, card)
		b.Min.Y = label.Max.Y + pad/2
		// Keep compact players at full width for the sleeve and byline.
		size := min(b.Dx(), max(320, b.Dx()*3/4, b.Dy()))
		b.Min.X += (b.Dx() - size) / 2
		b.Max.X = b.Min.X + size
		return append(zones, r.tessPlayerBody(b, t, p, card, adj, now)...), true
	}
	volume := slices.Contains(t.Controls, "volume") && playerVolume(t)
	play := slices.Contains(t.Controls, "playback") && playerTransport(m)
	if !volume && !play && t.Display != "cover" && t.Cols < 2 && t.Rows < 2 {
		return nil, false
	}
	if (t.Rows < 2 || b.Dy() < 116) && (volume || play) {
		// Keep the center of a single wide row on the card body.
		row := b
		switch {
		case b.Dx() >= 196 && (t.Rows < 2 || b.Dx() >= 2*b.Dy()):
			row.Min.X += b.Dx() * 53 / 100
			h := min(84, max(32, b.Dy()*2/5))
			if volume && play {
				h = min(b.Dy(), 2*h+pad/2)
			}
			row.Min.Y += (b.Dy() - h) / 2
			row.Max.Y = row.Min.Y + h
			b.Max.X = row.Min.X - pad
		case volume && play:
			return nil, false
		default:
			row.Min.Y = row.Max.Y - min(68, max(tessMinKey, b.Dy()*2/5))
			b.Max.Y = row.Min.Y - pad/2
		}
		zones := r.playerTileHeader(b, t, p, card)
		if play {
			keys := row
			if volume {
				keys.Min.Y += (row.Dy() + pad/2) / 2
				row.Max.Y = keys.Min.Y - pad/2
			}
			zones = append(zones, r.tessTransport(keys, t, p, card, false)...)
		}
		if volume {
			zones = append(zones, r.playerTileVolume(row, t, p, card, adj, false)...)
		}
		return zones, true
	}
	var zones []dashTile
	// The combined card needs enough extra width for a fader plus
	// its gutter. Keep narrower cards on two horizontal rows.
	extra := max(min(80, box.Dy()/3), (box.Dx()+6)/7)
	standing := volume && play && t.Volume >= 0 && b.Dx() >= 146 && box.Dx()-box.Dy() >= extra
	if standing {
		w := min(128, max(35, b.Dx()/6), b.Dx()/4, b.Dy()/2)
		at := b
		at.Min.X = at.Max.X - w
		zones = append(zones, r.playerTileVolume(at, t, p, card, adj, true)...)
		b.Max.X = at.Min.X - pad
	}
	height := min(max(32, r.s(64)), b.Dy()/4, 92)
	if play {
		keys := b
		keys.Min.Y = keys.Max.Y - height
		zones = append(zones, r.tessTransport(keys, t, p, card, volume && !standing)...)
		b.Max.Y = keys.Min.Y - pad/2
	}
	if volume && !standing {
		at := b
		at.Min.Y = at.Max.Y - height
		zones = append(zones, r.playerTileVolume(at, t, p, card, adj, false)...)
		b.Max.Y = at.Min.Y - pad/2
	}
	label := b
	label.Max.Y = label.Min.Y + min(max(28, r.s(48)), max(24, b.Dy()*39/100))
	if (play || volume) && m.Auto && m.Title != "" {
		head.Value = ""
	}
	zones = append(zones, r.playerTileHeader(label, head, p, card)...)
	b.Min.Y = label.Max.Y + pad/2
	// A cover tile has already asked for its full-bleed artwork. While
	// waiting or if there is none, reuse the player's placeholder without
	// requesting a second size. Leave small tiles room for both lines.
	center := false
	if t.Display == "cover" && !covered && m.Title != "" && r.tessPlaceholderFits(b, m) {
		art := b
		if b.Dx() >= 320 && b.Dx() >= b.Dy()*3/2 {
			art.Max.X = art.Min.X + min(b.Dy(), b.Dx()*2/5)
			b.Min.X = art.Max.X + max(pad, art.Dx()/12)
		} else {
			center = true
			lines := min(108, b.Dy()/3)
			spare := max(0, (b.Dy()-lines-pad-b.Dx())/2)
			art.Min.Y += spare
			b.Max.Y -= spare
			b.Min.Y = b.Max.Y - lines
			art.Max.Y = b.Min.Y - pad
		}
		r.tessEmptySleeve(tessSleeveBox(art), p, card)
	}
	height = min(140, b.Dy())
	b.Min.Y += (b.Dy() - height) / 2
	b.Max.Y = b.Min.Y + height
	if m.Title != "" || m.Artist != "" || m.Album != "" {
		r.tessTrackWords(b, t, p, center)
	}
	return zones, true
}
