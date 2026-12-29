//go:build !dot && !spot

package display

import (
	"image"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The strip takes over one held gesture only. Its cells aren't normal
// dashboard buttons. Sliding over a different keyboard key cannot type it.
func newAccentStrip(key image.Rectangle, width int, letters string) accentStrip {
	n := utf8.RuneCountInString(letters)
	w := min(width/n, max(32, min(88, key.Dx()+8)))
	h := min(80, max(32, key.Dy()+6))
	left := max(0, min(width-w*n, (key.Min.X+key.Max.X-w*n)/2))
	bottom := key.Min.Y - 3
	return accentStrip{letters: letters, box: image.Rect(left, bottom-h, left+w*n, bottom), at: key.Min.Add(key.Max).Div(2)}
}

func (s accentStrip) choice(at image.Point) rune {
	if !at.In(s.box) {
		return 0
	}
	letters := []rune(s.letters)
	return letters[(at.X-s.box.Min.X)*len(letters)/s.box.Dx()]
}

func (r *paint) drawAccentStrip(s *accentStrip, pal dashPal) {
	if s == nil {
		return
	}
	r.roundFill(s.box.Inset(-3).Intersect(image.Rect(0, 0, r.w, r.h)), 8, pal.bg, pal.bg)
	pick := s.choice(s.at)
	w := s.box.Dx() / utf8.RuneCountInString(s.letters)
	b := s.box
	for _, letter := range s.letters {
		b.Max.X = b.Min.X + w
		face, ink := pal.card, pal.text
		if letter == pick {
			face, ink = pal.accent, pal.bg
		}
		r.roundFill(b.Inset(1), 6, face, face)
		r.tessLine(b, string(letter), min(44, b.Dy()*2/3), true, ink)
		b.Min.X += w
	}
}

// Like remote holds, bind the gesture to the original physical screen,
// keyboard and finger. A drag clears the ordinary pressed tint, so keep
// the finger sequence even after the highlight moves onto the strip.
func (d *Display) accentActive(h *heldAccent, now time.Time) bool {
	p := d.pageShown
	return h.choose != nil && h.seq == d.pressSeq && h.page == p && h.lang == screenLang() && now.Sub(h.since) < pressMax &&
		p.dash && p.dashSheet && p.phase == "idle" && d.on && d.dashShowing && d.dashHolds &&
		!d.sheet && !d.drawer && !p.ring && !p.call && !p.pin && !p.alert && !p.pairing && !p.ask && !p.videoAsk && !p.camera && !p.saver
}

func (d *Display) tessAccentHold(t *dashTile) bool {
	if !t.tessPanel || !strings.HasPrefix(t.ctl, "edit:key:") {
		return false
	}
	if !t.tessCurrent() || d.panelActive() || d.cardAt(t.r.Min.Add(t.r.Max).Div(2)) {
		return false
	}
	lang := screenLang()
	letters, choose := tessera.HoldLetter(t.tess-1, t.entity, t.tessRev, t.ctl, lang)
	if choose == nil {
		return false
	}
	d.showAccents(t, lang, letters, choose)
	return true
}

func (d *Display) showAccents(t *dashTile, lang, letters string, choose func(rune)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	press := d.press
	h := &heldAccent{strip: newAccentStrip(t.r, d.r.w, letters), lang: lang, since: press.since, page: press.page, seq: press.seq, choose: choose}
	if d.dashDrag.tile == t && press.set && press.down && d.accentActive(h, time.Now()) {
		d.dashDrag.accent = h
		d.wake()
	}
}

func (d *Display) accentFrame(s *scene, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	dr := &d.dashDrag
	h := dr.accent
	s.dashAdjust.accent = nil
	if h == nil {
		return
	}
	p := s.tessera.Panel
	if !d.accentActive(h, now) || p == nil || p.Editor == nil || dr.tile == nil || p.Tile.Entity != dr.tile.entity || p.Tile.I+1 != dr.tile.tess || s.tessera.Rev != dr.tile.tessRev {
		h.choose = nil
		return
	}
	strip := h.strip
	s.dashAdjust.accent = &strip
}

func (d *Display) tessAccentRelease(x, y int) bool {
	d.mu.Lock()
	dr := d.dashDrag
	h := dr.accent
	if h == nil {
		d.mu.Unlock()
		return false
	}
	d.dashDrag = drawnDrag{}
	valid := dr.down && dr.held && d.accentActive(h, time.Now())
	d.mu.Unlock()
	d.wake()
	pos := image.Pt(x, y)
	letter := h.strip.choice(pos)
	if valid && letter != 0 && dr.tile.sameTessZone(d.tileAt(dr.at.X, dr.at.Y)) && dr.tile.tessCurrent() &&
		!d.colorOpen() && !d.panelActive() && !d.pressRefused(pos, h.page) {
		h.choose(letter)
	}
	return true
}
