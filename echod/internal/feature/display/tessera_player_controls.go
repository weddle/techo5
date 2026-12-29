//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The manager's tint is optional. Keep the selected theme and readable
// labels if the cover's colours would conflict with the theme's text.
func playerGround(m *tessera.Playback, p dashPal) color.RGBA {
	normal := lerp(p.bg, p.accent, .13)
	if m == nil || m.Tint[0].A == 0 || m.Tint[1].A == 0 {
		return normal
	}
	ground := lerp(m.Tint[0], m.Tint[1], .5)
	for i := 0; i < 6; i++ {
		if colorContrast(ground, p.text) >= 4.5 && colorContrast(ground, p.sub) >= 3 && colorContrast(ground, p.accent) >= 3 {
			return ground
		}
		ground = lerp(ground, normal, .33)
	}
	return normal
}

func playerParts(items []dashTile) []mediaZone {
	var out []mediaZone
	for _, item := range items {
		kind := mediaPartNone
		switch item.ctl {
		case "prev":
			kind = mediaPartPrev
		case "play":
			kind = mediaPartPlay
		case "next":
			kind = mediaPartNext
		case "slider":
			kind = mediaPartVolume
		default:
			continue
		}
		out = append(out, mediaZone{r: item.r, kind: kind})
	}
	return out
}

// A wide card can keep the sleeve beside the player. In portrait the
// sleeve moves above the track, leaving both horizontal sliders intact.
func (r *paint) playerDeck(b image.Rectangle, t tessera.Placed, p dashPal, ground color.RGBA, v *mediaView, now time.Time) []mediaZone {
	c := t.Media.Controls
	var out []mediaZone
	key := func(box image.Rectangle, kind int, icon string, on bool) {
		ink, fill := p.text, p.card
		if on {
			ink, fill = p.bg, p.accent
		}
		r.roundFill(box, float64(box.Dy())/2, fill, fill)
		r.tessKeyIcon(icon, box, box.Dy()*3/5, ink)
		out = append(out, mediaZone{kind: kind, r: box, scope: c.Scope})
	}
	gap := max(3, min(b.Dx(), b.Dy())/40)
	inset := max(0, (b.Dx()-max(660, b.Dy()*2))/2)
	b.Min.X += inset
	b.Max.X -= inset
	sideBySide := b.Dx() >= 530 && b.Dx()*3 >= b.Dy()*5
	if sideBySide {
		b.Min.X += gap
		w := min(b.Dx()*41/100, b.Dy()*4/5)
		art := b
		art.Max.X = art.Min.X + w
		r.tessSleeve(art, t, p, ground)
		b.Min.X = art.Max.X + gap*3
		b.Max.X -= gap
	}
	h := min(b.Dy(), max(430, b.Dx()*2))
	if sideBySide {
		h = min(h, 590)
	}
	b.Min.Y += (b.Dy() - h) / 2
	b.Max.Y = b.Min.Y + h
	bottom := func(height int) image.Rectangle {
		row := b
		row.Min.Y = row.Max.Y - height
		b.Max.Y = row.Min.Y - gap
		return row
	}
	// Keep the existing slider's own grouped-speaker rules. The +/- pair
	// appears only when the player also offers separate volume steps.
	if t.Volume >= 0 || c.Step || c.HasMute {
		row := bottom(min(68, max(32, h/9), b.Dx()/6))
		if c.Step {
			lo, hi := row, row
			lo.Max.X = lo.Min.X + row.Dy()
			hi.Min.X = hi.Max.X - row.Dy()
			key(lo, mediaPartQuieter, "volume-minus", false)
			key(hi, mediaPartLouder, "volume-plus", false)
			row.Min.X, row.Max.X = lo.Max.X+gap, hi.Min.X-gap
		}
		// Keep mute distinct from volume steps, group volume and track
		// transport. Only this key can ask to unmute the player.
		glyph := "volume-high"
		if t.Media.Muted {
			glyph = "volume-off"
		}
		if c.HasMute {
			button := row
			if t.Volume < 0 {
				button.Min.X += (row.Dx() - row.Dy()) / 2
			}
			button.Max.X = button.Min.X + row.Dy()
			key(button, mediaPartMute, glyph, t.Media.Muted)
			if !t.Media.Muted {
				out[len(out)-1].index = 1
			}
			row.Min.X = button.Max.X + gap
		} else if t.Volume < 0 {
			r.tessKeyIcon(glyph, row, row.Dy()/2, p.text)
		}
		if t.Volume >= 0 {
			rail := r.tessVolumeRail(row, t, p, ground, math.Round(t.Volume*100), !c.HasMute)
			out = append(out, mediaZone{kind: mediaPartVolume, r: rail})
		}
	}
	if playerOff(t) {
		if power := playerPowerKeys(c); len(power) != 0 {
			buttons := bottom(min(92, max(44, h/5)))
			out = append(out, r.playerPowerRow(buttons, c, p)...)
		}
	} else if c.HasShuffle || c.Repeat != "" || playerTransport(t.Media) {
		controls := bottom(min(104, max(38, h/5), b.Dx()/5))
		d := max(30, controls.Dy()*3/4)
		mid := controls.Min.Y + controls.Dy()/2
		dist := min(controls.Dx()/2-d, controls.Dy()*2)
		left := controls.Min.X + controls.Dx()/2 - dist - d
		right := controls.Min.X + controls.Dx()/2 + dist
		if c.HasShuffle {
			key(image.Rect(left, mid-d/2, left+d, mid-d/2+d), mediaPartShuffle, "shuffle", c.Shuffle)
		}
		if c.Repeat != "" {
			icon := "repeat"
			if c.Repeat == "one" {
				icon = "repeat-once"
			}
			key(image.Rect(right, mid-d/2, right+d, mid-d/2+d), mediaPartRepeat, icon, c.Repeat != "off")
		}
		controls.Min.X, controls.Max.X = left+d+gap, right-gap
		if playerTransport(t.Media) {
			out = append(out, playerParts(r.tessTransport(controls, t, p, ground, true))...)
		}
	}
	if elapsed, ok := t.Media.Elapsed(now, t.On); ok {
		row := bottom(min(56, max(28, h/11)))
		if v.seekScope == c.Scope {
			elapsed = v.seekTime
		}
		track := r.tessTimeline(row, t.Media, elapsed, p, ground)
		if c.Seek {
			x := track.Min.X + int(int64(track.Dx()-1)*int64(elapsed)/int64(t.Media.Duration))
			y := track.Min.Y + track.Dy()/2
			handle := min(11, track.Dy()/4)
			r.roundFill(image.Rect(x-handle, y-handle, x+handle, y+handle), float64(handle), p.accent, p.accent)
			out = append(out, mediaZone{kind: mediaPartSeek, r: track, index: t.Media.Duration, scope: c.Scope})
		}
	} else if !t.Media.UntimedSince.IsZero() && b.Dy() > 128 && b.Dx() > 210 {
		// Reserve the space up front so the Source key never shifts
		// under a finger when the playback mark appears.
		row := bottom(min(56, max(28, h/11)))
		if t.Media.Untimed(now) {
			r.tessUntimed(row, p, ground, true)
		}
	}
	if !sideBySide {
		if b.Dy() >= 163 {
			art := b
			art.Max.Y -= min(180, max(86, b.Dy()/3))
			r.tessSleeve(art, t, p, ground)
			b.Min.Y = art.Max.Y + gap
		} else if b.Dx() >= 218 && b.Dy() >= 54 {
			art := b
			art.Max.X = art.Min.X + min(b.Dx()/4, b.Dy())
			r.tessSleeve(art, t, p, ground)
			b.Min.X = art.Max.X + gap
		}
	}
	if b.Dy() > 202 {
		b.Min.Y += (b.Dy() - 202) / 2
		b.Max.Y = b.Min.Y + 202
	}
	out = r.playerStatus(&b, t.Media, p, out)
	r.tessTrackWords(b, t, p, true)
	return out
}

// The receiver checks the frame again at dispatch. None of these commands
// go to the separate Music Assistant target or its active group.
var playerControl = tessera.PlayerControl

func (z mediaZone) position(x int) int {
	limit := z.index
	if z.kind == mediaPartOutputVolume {
		limit = 100
	}
	return int(math.Round(float64(limit) * clamp01(float64(x-z.r.Min.X)/float64(max(1, z.r.Dx()-1)))))
}

// The local page keys need the same press and release protection as
// receiver-backed commands, but never carry a receiver grant.
func (z mediaZone) playerKey() bool {
	return z.scope != 0 || z.kind == mediaPartSpeakerTurn || z.kind == mediaPartFavoriteTurn
}

// When the native lists arrive, one library button can move into the
// other's place. Pin the header key itself, leaving volume drags alone.
func (z mediaZone) playerPress() bool {
	return z.playerKey() || z.player != nil && z.player.tile > 0 &&
		(z.kind == mediaPartLibrary || z.kind == mediaPartFolders || z.kind == mediaPartOptions)
}

func (d *Display) playerTap(m *mediaSheet, z mediaZone, at image.Point) {
	if m == nil || z.player == nil || m.opened != z.player || z.player.tile <= 0 || !at.In(z.r) {
		return
	}
	if m.outputScope != 0 || z.kind == mediaPartOutputs {
		d.playerOutput(m, z, at)
		return
	}
	if m.options {
		d.editMedia(func(n *mediaSheet) {
			if n.opened != z.player || !n.options || n.choicesID() != z.id {
				return
			}
			switch z.kind {
			case mediaPartSpeakerTurn:
				n.speakerPage = z.index
			case mediaPartFavoriteTurn:
				n.page = z.index
			}
		})
		d.wake()
		return
	}
	if z.scope == 0 {
		return
	}
	if m.sourceScope != 0 {
		d.playerSourceAction(m, z)
		return
	}
	key := ""
	value := 0
	switch z.kind {
	case mediaPartInputs:
		d.editMedia(func(n *mediaSheet) {
			if n.opened == m.opened && !n.options && n.sourceScope == 0 {
				n.sourceScope, n.sourcePage = z.scope, 0
			}
		})
		d.wake()
		return
	case mediaPartTurnOn:
		key = "turn_on"
	case mediaPartTurnOff:
		key = "turn_off"
	case mediaPartSeek:
		key, value = "seek", z.position(at.X)
	case mediaPartShuffle:
		key = "shuffle"
	case mediaPartRepeat:
		key = "repeat"
	case mediaPartLouder:
		key = "volume_up"
	case mediaPartMute:
		key, value = "mute", z.index
	case mediaPartQuieter:
		key = "volume_down"
	default:
		return
	}
	playerControl(z.player.tile-1, m.entity, z.player.rev, z.scope, key, value)
	d.wake()
}

// A seek previews locally while held. Leaving the rail cancels it, and
// a replacement frame cannot turn the original contact into another key.
func (d *Display) playerHold(x, y int) bool {
	if d.r == nil {
		return false
	}
	z, _, _ := d.r.mediaAt(x, y)
	if !z.playerPress() {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if m := d.dashMedia; m == nil || d.dashLibrary != nil || m.opened != z.player {
		return false
	}
	dr := &d.dashDrag
	dr.playerKey = &z
	dr.down = image.Pt(x, y).In(z.r)
	if z.kind == mediaPartSeek || z.kind == mediaPartOutputVolume {
		dr.value = float64(z.position(x))
		d.wake()
	}
	return true
}

func (d *Display) playerMove(x, y int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	dr := &d.dashDrag
	z := dr.playerKey
	if z == nil {
		return false
	}
	dr.down = dr.down && image.Pt(x, y).In(z.r)
	if z.kind == mediaPartSeek || z.kind == mediaPartOutputVolume {
		dr.value = float64(z.position(x))
		d.wake()
	}
	return true
}

func (d *Display) playerRelease(x, y int) bool {
	d.mu.Lock()
	dr, m := d.dashDrag, d.dashMedia
	if dr.playerKey == nil {
		// A release from the background, a former sheet or a second
		// release is never a tap on a newly drawn command.
		check := m != nil && d.dashLibrary == nil && dr.slider == nil && d.r != nil
		d.mu.Unlock()
		if check {
			if z, _, _ := d.r.mediaAt(x, y); z.playerPress() {
				d.mu.Lock()
				d.dashDrag = drawnDrag{}
				d.mu.Unlock()
				return true
			}
		}
		return false
	}
	d.dashDrag = drawnDrag{}
	blocked := d.dashLibrary != nil
	d.mu.Unlock()
	d.wake()
	if !dr.down || blocked || d.r == nil {
		return true
	}
	if z, _, ok := d.r.mediaAt(x, y); ok && z == *dr.playerKey {
		if z.playerKey() {
			d.playerTap(m, z, image.Pt(x, y))
		} else {
			d.mediaTap(x, y)
		}
	}
	return true
}
