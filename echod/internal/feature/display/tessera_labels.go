//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-text/typesetting/segmenter"
	"golang.org/x/image/font"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Reuse the visible dashboard's ordinary frames. Never keep tile contents
// between frames or request a repaint just to move a label.
type tessLabelClock struct {
	rev         string
	page        int
	since, last time.Time
}

func (c *tessLabelClock) advance(s *scene, covered bool) {
	if covered || !s.showDash || s.dashMode != config.DashboardTessera || !s.tessOn ||
		s.tessPage < 0 || s.tessPage >= len(s.tessera.Pages) || s.dashAdjust.entity != "" {
		*c = tessLabelClock{}
		return
	}
	if c.last.IsZero() || s.now.Before(c.last) || s.now.Sub(c.last) > 3*time.Second ||
		c.rev != s.tessera.Rev || c.page != s.tessPage {
		*c = tessLabelClock{rev: s.tessera.Rev, page: s.tessPage, since: s.now}
	}
	c.last = s.now
	step := int(s.now.Sub(c.since) / (5 * time.Second))
	// Current builds new tile values for each scene. Do not change the
	// receiver's layout or labels on other pages.
	tiles := s.tessera.Pages[s.tessPage].Tiles
	for i := range tiles {
		tiles[i].Labels.Step = step
	}
}

// labelCut finds the last complete grapheme that fits an oversized word.
// Use the same Unicode segmenter as the display's bidirectional text.
func (r *paint) labelCut(f font.Face, text string, room int) int {
	if room <= 0 {
		return 0
	}
	if r.width(f, text) <= room {
		return len(text)
	}
	var seg segmenter.Segmenter
	if seg.InitWithString(text) != nil {
		return 0
	}
	it := seg.GraphemeIterator()
	ends := []int{0}
	for it.Next() {
		g := it.Grapheme()
		ends = append(ends, g.OffsetInBytes+g.LengthInBytes)
	}
	i := sort.Search(len(ends), func(i int) bool { return r.width(f, text[:ends[i]]) > room })
	return ends[max(0, i-1)]
}

// A break after a hyphen keeps both halves readable. Only move letters
// when the entire suffix still fits, even with a continuation mark.
func (r *paint) tessHyphenCut(f font.Face, word string, cut, spare int) int {
	i := strings.LastIndexAny(word[:cut], "-\u2010")
	if i <= 0 {
		return cut
	}
	before, _ := utf8.DecodeLastRuneInString(word[:i])
	_, n := utf8.DecodeRuneInString(word[i:])
	after, _ := utf8.DecodeRuneInString(word[i+n:])
	if (unicode.IsLetter(before) || unicode.IsMark(before)) && unicode.IsLetter(after) && r.width(f, word[i+n:]) <= spare {
		return i + n
	}
	return cut
}

// First try a static wrap at full width. Only overflow gets continuation
// marks. A disabled line keeps its prefix even while its neighbour advances.
func (r *paint) tessLabelLines(f font.Face, text string, room, rows int, scroll bool, step int) []string {
	if room <= 0 || rows <= 0 || text == "" {
		return nil
	}
	// The sender bounds ordinary labels at 80 bytes. Limit work even for
	// long custom attributes received from another sender.
	if len(text) > 384 {
		n := 384
		for n > 0 && !utf8.RuneStart(text[n]) {
			n--
		}
		text = text[:n] + "…"
		scroll = false
	}
	if r.width(f, text) <= room {
		return []string{text}
	}
	const more = "…"
	spare := room - r.width(f, more)
	if spare < 0 {
		return nil
	}
	// Break long compounds at whole graphemes. Never split a quantity
	// across pages where its tail could read as a different number.
	wrap := func(width, limit int) []string {
		var lines []string
		for _, part := range r.wrap(f, text, width) {
			for part != "" {
				n := r.labelCut(f, part, width)
				if n == 0 {
					return append(lines, more)
				}
				if n < len(part) {
					start, _ := utf8.DecodeRuneInString(strings.TrimLeft(part, "-+−"))
					if unicode.IsDigit(start) {
						return append(lines, part[:r.labelCut(f, part, width-r.width(f, more))]+more)
					}
					// Only the first line of a multiline label is always
					// free of continuation marks, even on a short last page.
					if len(lines) == 0 && rows > 1 && width < room &&
						strings.ContainsAny(part, "-\u2010") && r.width(f, part) <= room {
						n = len(part)
					} else if len(lines)%rows < rows-1 {
						n = r.tessHyphenCut(f, part, n, spare)
					}
				}
				lines = append(lines, part[:n])
				part = part[n:]
				if len(lines) == limit {
					return lines
				}
			}
		}
		return lines
	}
	lines := wrap(room, rows+1)
	if len(lines) <= rows {
		return lines
	}
	if !scroll || spare < 24 {
		line := lines[rows-1]
		lines[rows-1] = strings.TrimSpace(line[:r.labelCut(f, line, spare)]) + more
		return lines[:rows]
	}
	// Reserve the ellipsis before wrapping. Keep the last page full by
	// carrying over a line if needed, so adjacent labels stay put.
	lines = wrap(spare, 0)
	if len(lines) == 0 {
		return nil
	}
	pages := (len(lines) + rows - 1) / rows
	from := max(0, step) % pages * rows
	to := min(from+rows, len(lines))
	if to < len(lines) {
		lines[to-1] += more
	} else if from > 0 {
		from = to - rows
		lines[from] = more + lines[from]
	}
	return lines[from:to]
}

// Normal wrapping leaves an oversized word on a line of its own. If a
// modest reduction can keep the word intact, avoid a lone trailing letter.
func (r *paint) tessTightWord(f font.Face, text string, room int) bool {
	if len(text) > 384 {
		return false
	}
	for _, line := range r.wrap(f, text, room) {
		if w := r.width(f, line); w > room && w-room <= room/4 {
			return true
		}
	}
	return false
}

// tessEntityWords returns the top of the block so a full-page badge
// can sit above it even when either label wraps.
func (r *paint) tessEntityWords(b image.Rectangle, t tessera.Placed, px int, center bool, text, subtle color.RGBA) int {
	return r.tessHeadingWords(b, t, px, center, text, subtle, false)
}

func (r *paint) tessHeadingWords(b image.Rectangle, t tessera.Placed, px int, center bool, text, subtle color.RGBA, fitValue bool) int {
	// Glyph ink can overhang its measured advance by a pixel on either
	// edge. Leave room for that ink as well as the measured string.
	inset := min(b.Dx()/8, max(2, px/10))
	b.Min.X += inset
	b.Max.X -= inset
	name, value, paging := t.Name, t.Value, t.Labels
	if t.Gone || t.Confirm {
		paging = tessera.LabelPaging{}
	}
	if name == "" || b.Dy() < 31 && (t.Gone || t.Confirm) {
		name, value, paging.Name = value, "", paging.Value
	}
	if b.Dy() < 31 {
		value = ""
	}
	for _, size := range [...]int{44, 40, 36, 32, 28, 26, 24, 22, 20, 18, 16, 14, 12} {
		if size > px {
			continue
		}
		title, sub := r.textFacePx(true, size), r.textFacePx(false, max(12, size*9/10))
		if title == nil || sub == nil {
			continue
		}
		height := func(f font.Face) int { m := f.Metrics(); return m.Ascent.Ceil() + m.Descent.Ceil() + 1 }
		th, sh := height(title), height(sub)
		if value == "" {
			sh = 0
		}
		left := b.Dy() + 1 - th - sh
		if left < 0 {
			continue
		}
		longName := len(name) > 384 || r.width(title, name) > b.Dx()
		longValue := len(value) > 384 || value != "" && r.width(sub, value) > b.Dx()
		// Prefer wrapping to making an entire row tiny for one long word.
		if size > max(16, px*4/5) {
			if longName && (left < th || r.tessTightWord(title, name, b.Dx())) ||
				longValue && (left < sh || r.tessTightWord(sub, value, b.Dx())) {
				continue
			}
		}
		top, bottom := 1, 1
		if longName && left >= th {
			top++
			left -= th
		}
		if longValue && left >= sh {
			bottom++
			left -= sh
		}
		if longName && left >= th {
			top++
		}
		// A larger stacked heading should not cost the end of a custom
		// name. Fit both labels before falling back to their usual paging.
		if center && size > max(16, px/2) && tessPlainIdentity(t) {
			if longName && len(name) <= 384 && len(r.wrap(title, name, b.Dx())) > top ||
				longValue && len(value) <= 384 && len(r.wrap(sub, value, b.Dx())) > bottom {
				continue
			}
		}
		names := r.tessLabelLines(title, name, b.Dx(), top, paging.Name, paging.Step)
		values := r.tessLabelLines(sub, value, b.Dx(), bottom, paging.Value, paging.Step)
		// A wrapped name can consume the spare line beside the badge.
		// Keep a pixel for overhang at the right, then try the next
		// size before clipping a measured target.
		if fitValue && longValue && len(value) <= 384 && len(values) > 0 && strings.HasSuffix(values[len(values)-1], "…") {
			if r.width(sub, value) <= b.Dx()+inset-1 {
				values = []string{value}
			} else if size > 12 {
				continue
			}
		}
		// A locale can put a space before the percent sign. Keep the
		// whole reading together when it fits after the status separator.
		if t.AutoCaption && len(values) == 2 && values[1] == "%" {
			if state, level, ok := strings.Cut(value, " · "); ok && r.width(sub, state+" ·") <= b.Dx() && r.width(sub, level) <= b.Dx() {
				values[0], values[1] = state+" ·", level
			}
		}
		if t.Media != nil && sh > 0 && len(t.Controls) == 1 && t.Controls[0] == "playback" {
			rows := (b.Dy() + 1 - th*len(names)) / sh
			values = r.tessPlaybackCaption(t, sub, b.Dx(), rows, values)
		}
		y := b.Min.Y + (b.Dy()+1-th*len(names)-sh*len(values))/2
		first := y
		draw := func(f font.Face, lines []string, h int, ink color.RGBA) {
			for _, line := range lines {
				x := b.Min.X
				if center {
					x += (b.Dx() - r.width(f, line)) / 2
				}
				r.text(f, line, x, y+f.Metrics().Ascent.Ceil(), ink)
				y += h
			}
		}
		draw(title, names, th, text)
		draw(sub, values, sh, subtle)
		return first
	}
	if t.Confirm || t.Gone {
		name = t.Value
	}
	r.tessLabel(b, name, px, true, text, center)
	return b.Min.Y
}
