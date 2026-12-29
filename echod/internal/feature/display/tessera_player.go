//go:build !dot && !spot

package display

import (
	"image"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func (m *mediaSheet) sourceTile(v tessera.View, page int) (tessera.Placed, bool) {
	if page >= 0 && page < len(v.Pages) {
		for _, t := range v.Pages[page].Tiles {
			if t.Entity != m.entity || t.Gone || t.Media == nil {
				continue
			}
			if src := m.opened; src != nil && src.tile > 0 && (src.rev != v.Rev || t.I+1 != src.tile || t.Passive) {
				continue
			}
			return t, true
		}
	}
	return tessera.Placed{}, false
}

// Recheck a pressed key against the live player, including a release
// delivered after a feature update or a replacement of the layout.
func (m *mediaSheet) canUse(kind int) bool {
	if kind == mediaPartDone {
		return true
	}
	if m.opened == nil || m.sourceScope != 0 && kind != mediaPartSource && kind != mediaPartSourcePage {
		return false
	}
	t, ok := tessera.CurrentPlayer(m.opened.tile-1, m.entity, m.opened.rev)
	if !ok {
		return false
	}
	if m.outputScope != 0 {
		return kind >= mediaPartOutputPage && kind <= mediaPartOutputVolume
	}
	if t.Media.Following {
		switch kind {
		case mediaPartOutputs, mediaPartFolders, mediaPartBack, mediaPartBrowse, mediaPartExpand, mediaPartTurn, mediaPartRetry:
			return true
		}
		return false
	}
	switch kind {
	case mediaPartTurnOn:
		return t.Media.Controls != nil && t.Media.Controls.TurnOn
	case mediaPartTurnOff:
		return t.Media.Controls != nil && t.Media.Controls.TurnOff
	case mediaPartPrev:
		return t.Media.Previous
	case mediaPartPlay:
		return t.Media.Play
	case mediaPartNext:
		return t.Media.Next
	case mediaPartVolume:
		return t.Volume >= 0
	}
	return true
}

const (
	playerHAFolders = "Home Assistant"
	playerMALibrary = "Music Assistant"
)

// Keep both names at the same size, or both as icons.
func (r *paint) playerLibrarySize(space, height int) (width, caption int) {
	for _, px := range [...]int{28, 24, 22, 20, 18, 16} {
		if px > height*2/5 {
			continue
		}
		face := r.textFacePx(true, px)
		if face == nil {
			continue
		}
		w := height + max(r.width(face, playerHAFolders), r.width(face, playerMALibrary))
		if w <= space {
			return w, px
		}
	}
	return height, 0
}

// The Tessera detail page reuses the same controls and media actions as
// the inline player. The optional Music Assistant lists are a separate
// surface. Grouping a speaker is never a source-selection shortcut.
func (r *renderer) tessPlayer(v *mediaView, layout tessera.View, page int, now time.Time) {
	if v == nil {
		r.setMedia(nil, image.Rectangle{})
		return
	}
	m, n := v.sheet, v.now
	t, ok := m.sourceTile(layout, page)
	if !ok {
		if m.opened != nil && m.opened.tile > 0 {
			r.setMedia(nil, image.Rectangle{})
			return
		}
		t = tessera.Placed{Entity: m.entity, Name: n.Name, Volume: n.Volume, State: n.State, On: n.Playing(), Media: &tessera.Playback{Title: n.Title, Artist: n.Artist, State: stateWord(n.State), Previous: true, Play: true, Next: true}}
	}
	if m.outputScope != 0 {
		r.tessSpeakers(v, t)
		return
	}
	if v.folder != nil {
		r.tessBrowse(v.folder, m, t.Media.Outputs)
		return
	}
	if m.volume >= 0 && t.Volume >= 0 {
		t.Volume = m.volume
	}
	if !t.Media.Following {
		t.Controls = []string{"playback", "volume"}
	}
	p := r.tessPalette()
	ground := playerGround(t.Media, p)
	p.card = lerp(ground, p.text, .09)
	fillCanvas(r.dst, ground)
	pad := min(32, max(5, min(r.w, r.h)/60))
	b := r.dst.Rect.Inset(pad)
	h := min(102, max(43, min(r.h*12/100, r.w/6)))
	var zones []mediaZone
	library := !t.Media.Following && m.sourceScope == 0 && m.lists.MusicAssistant && m.lists.Target != ""
	folders := m.sourceScope == 0 && !m.options && v.browsable
	options := !t.Media.Following && m.sourceScope == 0 && !m.options && (len(m.lists.Speakers) > 0 || len(m.lists.Favorites) > 0 || m.problem != "")
	// Reserve one complete header slot for the output selector, even with
	// both libraries, options and separate assumed-state power keys.
	var power []int
	if m.opened != nil && m.opened.tile > 0 && !m.options && m.sourceScope == 0 && !playerOff(t) {
		power = playerPowerKeys(t.Media.Controls)
	}
	slots := 2 + len(power)
	for _, visible := range []bool{library, folders, options} {
		if visible {
			slots++
		}
	}
	h = min(h, (b.Dx()-2*pad)/slots)
	head := b
	head.Max.Y = head.Min.Y + h
	r.roundFill(head, float64(h)/2, p.card, p.card)
	width, caption := h, 0
	if library || folders {
		// Reserve Back and a third of the header for the padded title.
		space := head.Dx() - (1+len(power))*h - max(120, head.Dx()/3)
		if options {
			space -= h
		}
		if library && folders {
			space /= 2
		}
		width, caption = r.playerLibrarySize(space, h)
	}
	key := func(box image.Rectangle, id int, icon, name string) {
		fill := lerp(p.card, p.text, .12)
		a := box.Inset(max(2, h/19))
		r.roundFill(a, float64(a.Dy())/2, fill, fill)
		if name != "" && caption > 0 {
			text := a
			a.Max.X = a.Min.X + a.Dy()*3/4
			text.Min.X, text.Max.X = a.Max.X, text.Max.X-h/6
			r.tessLabel(text, name, caption, true, p.text, false)
		}
		r.tessKeyIcon(icon, a, a.Dy()/2, p.text)
		zones = append(zones, mediaZone{r: box, kind: id})
	}
	label := head
	back := head
	back.Max.X = back.Min.X + h
	key(back, mediaPartDone, "arrow-left", "")
	label.Min.X += h + pad
	for _, kind := range power {
		button := label
		button.Min.X = button.Max.X - h
		r.playerPowerKey(button.Inset(max(2, h/19)), kind, t.Media.Controls.Assumed || len(power) > 1, p, false)
		zones = append(zones, mediaZone{r: button, kind: kind, scope: t.Media.Controls.Scope})
		label.Max.X -= h
	}
	if library {
		lib := label
		lib.Min.X = lib.Max.X - width
		key(lib, mediaPartLibrary, "playlist-music", playerMALibrary)
		zones[len(zones)-1].id = m.lists.Target
		label.Max.X -= width
	}
	if folders {
		lib := label
		lib.Min.X = lib.Max.X - width
		key(lib, mediaPartFolders, "folder-music", playerHAFolders)
		label.Max.X -= width
	}
	if options {
		settings := label
		settings.Min.X = settings.Max.X - h
		key(settings, mediaPartOptions, "speaker-multiple", "")
		label.Max.X -= h
	}
	label.Max.X -= pad
	// Center against the screen only if the balanced title area fits.
	margin := max(label.Min.X, r.w-label.Max.X)
	if r.w-2*margin > h*3 {
		label.Min.X, label.Max.X = margin, r.w-margin
	}
	title := t.Name
	if m.sourceScope != 0 {
		title = tr("web_deck_source")
	} else if title == "" {
		title = n.Name
	}
	if outputs := t.Media.Outputs; outputs != nil && m.sourceScope == 0 && !m.options {
		if len(outputs.Rows) != 0 {
			box := r.outputChip(label, outputs, p)
			zones = append(zones, mediaZone{kind: mediaPartOutputs, r: box, scope: outputs.Scope})
		} else {
			r.tessLine(label, outputs.Title, min(40, h/2), true, p.text)
		}
	} else {
		r.tessLine(label, title, min(40, h/2), true, p.text)
	}
	b.Min.Y = head.Max.Y + pad
	pages, speakers := 0, 0
	if m.sourceScope != 0 {
		zones = append(zones, r.playerSourceMenu(b, m, t.Media.Controls, p)...)
	} else if m.options && t.Media.Following {
		r.tessLine(b, tr("tessera_unavailable"), 32, true, p.sub)
	} else if m.options {
		var extra []mediaZone
		extra, pages, speakers = r.tessMusicChoices(b, m, p)
		// mediaIdentity reads the first zone before and after a hold.
		zones[0].id = m.choicesID()
		zones = append(zones, extra...)
	} else {
		if m.loading && b.Dy() >= 258 {
			status := b
			status.Max.Y = status.Min.Y + min(38, b.Dy()/12)
			r.tessLine(status, mediaWord(3), status.Dy()*2/3, false, p.sub)
			b.Min.Y = status.Max.Y
		}
		if t.Media.Controls != nil && m.opened != nil && m.opened.tile > 0 {
			zones = append(zones, r.playerDeck(b, t, p, ground, v, now)...)
		} else {
			w := min(b.Dx(), max(min(b.Dx(), 380), b.Dx()*2/3))
			b.Min.X += (b.Dx() - w) / 2
			b.Max.X = b.Min.X + w
			zones = append(zones, playerParts(r.tessPlayerBody(b, t, p, ground, dashAdjusting{}, now))...)
		}
	}
	for i := range zones {
		zones[i].player = m.opened
		if m.sourceScope != 0 {
			zones[i].id = "sources:" + strconv.Itoa(m.sourcePage)
		}
	}
	if z, ok := r.pressPart(zones, r.dst.Rect); ok && mediaPartActs(z, m) {
		r.pressOnPart(z.r, p)
	}
	r.zmu.Lock()
	r.mediaPages, r.mediaSpeakerPages = pages, speakers
	r.mediaZones, r.mediaCard = zones, r.dst.Rect
	r.zmu.Unlock()
}

func (m *mediaSheet) choicesID() string {
	return "choices:" + strconv.Itoa(m.speakerPage) + ":" + strconv.Itoa(m.page)
}

// A grouped speaker uses horizontal drag for volume and may fill an
// entire page. Always provide a separate paging target in the header.
func (r *renderer) tessMusicChoices(body image.Rectangle, m mediaSheet, p dashPal) ([]mediaZone, int, int) {
	var zones []mediaZone
	gap := min(20, max(4, min(body.Dx(), body.Dy())/40))
	choices := func(box image.Rectangle, heading string, kind, region, n, page int) int {
		if n == 0 || box.Empty() {
			return 0
		}
		top := box
		top.Max.Y = box.Min.Y + min(64, max(36, box.Dy()/6))
		box.Min.Y = top.Max.Y + gap
		cols := min(4, max(1, box.Dx()/235))
		rows := min(5, max(1, box.Dy()/63))
		per := rows * cols
		pages := (n + per - 1) / per
		page = min(max(0, page), pages-1)
		if pages > 1 {
			turn := mediaPartFavoriteTurn
			if kind == mediaPartSpeaker {
				turn = mediaPartSpeakerTurn
			}
			side := min(top.Dy(), max(36, top.Dx()/6))
			count := top
			count.Max.X -= side
			count.Min.X = count.Max.X - min(106, top.Dx()/4, side*2)
			x := count.Min.X - side
			top.Max.X = x - gap
			r.tessLine(count, strconv.Itoa(page+1)+" / "+strconv.Itoa(pages), min(26, side/2), true, p.sub)
			for _, dir := range []int{-1, 1} {
				target := page + dir
				if target < 0 || target >= pages {
					continue
				}
				left, icon := x, "chevron-left"
				if dir > 0 {
					left, icon = count.Max.X, "chevron-right"
				}
				y := top.Min.Y + (top.Dy()-side)/2
				button := image.Rect(left, y, left+side, y+side)
				r.roundFill(button, float64(side)/2, p.card, p.card)
				r.tessKeyIcon(icon, button, side*2/3, p.text)
				zones = append(zones, mediaZone{r: button, kind: turn, index: target, id: m.choicesID()})
			}
		}
		r.tessLabel(top, heading, min(32, top.Dy()/2), true, p.text, false)
		w := (box.Dx() + gap) / cols
		h := min((box.Dy()+gap)/rows, 116)
		for i := page * per; i < min(n, (page+1)*per); i++ {
			j := i - page*per
			x, y := box.Min.X+j%cols*w, box.Min.Y+j/cols*h
			at := image.Rect(x, y, x+w-gap, y+h-gap)
			var name, icon string
			var active bool
			level := -1.
			if kind == mediaPartSpeaker {
				sp := m.lists.Speakers[i]
				name, icon, active = sp.Name, "speaker", m.grouped[sp.Entity]
				level = m.speakerVolume(sp.Entity)
				if active {
					icon = "check-circle"
				}
			} else {
				name, icon = m.lists.Favorites[i].Name, "heart-outline"
				active = m.lit == i && time.Now().Before(m.litUntil)
			}
			fill, ink := p.card, p.text
			if active {
				fill, ink = p.accent, p.bg
			}
			rad := float64(min(22, at.Dy()/3))
			r.roundFill(at, rad, fill, fill)
			if level >= 0 {
				r.roundFillClip(at, rad, at.Min.X+int(float64(at.Dx())*clamp01(level)), lerp(fill, ink, .13))
			}
			label := at.Inset(max(2, gap/2))
			if label.Dx() > 112 {
				s := min(label.Dx()/4, label.Dy(), 58)
				mark := label
				mark.Max.X = mark.Min.X + s
				r.tessKeyIcon(icon, mark, s*2/3, ink)
				label.Min.X = mark.Max.X + gap/2
			}
			r.tessLabel(label, name, min(30, label.Dy()*2/3), true, ink, false)
			zones = append(zones, mediaZone{r: at, kind: kind, index: i})
		}
		zones = append(zones, mediaZone{r: box, kind: region})
		return pages
	}
	speakers, favorites := body, body
	if len(m.lists.Speakers) > 0 && len(m.lists.Favorites) > 0 {
		if body.Dy() < 240 && body.Dx() > 460 {
			speakers.Max.X -= body.Dx()/2 + gap
			favorites.Min.X = speakers.Max.X + 2*gap
		} else {
			speakers.Max.Y -= body.Dy()/2 + gap
			favorites.Min.Y = speakers.Max.Y + 2*gap
		}
	}
	groups := choices(speakers, mediaWord(1), mediaPartSpeaker, mediaPartSpeakerPage, len(m.lists.Speakers), m.speakerPage)
	favs := choices(favorites, mediaWord(0), mediaPartFavorite, mediaPartPage, len(m.lists.Favorites), m.page)
	if groups+favs == 0 {
		word := mediaWord(4)
		if m.problem != "" {
			word = tr("tessera_unavailable")
		}
		if m.problem == mediaWord(10) {
			word = mediaWord(10)
		}
		r.tessLine(body, word, 32, false, p.sub)
	}
	return zones, favs, groups
}
