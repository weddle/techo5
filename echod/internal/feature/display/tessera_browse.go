//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Keep manager folders independent from the native Music Assistant queue.
// A manager item has no URL or usable media ID on this device. Only the
// receiver can turn a visible row into a scoped selection.
func (d *Display) browseTap(m *mediaSheet, z mediaZone, hold bool) bool {
	var action tessera.BrowseAction
	switch z.kind {
	case mediaPartFolders:
		action = tessera.BrowseRoot
	case mediaPartBack:
		action = tessera.BrowseBack
	case mediaPartTurn:
		action = tessera.BrowseStep
	case mediaPartRetry:
		action = tessera.BrowseRetry
	case mediaPartExpand:
		action = tessera.BrowseInside
	case mediaPartBrowse:
		action = tessera.BrowseChoose
		if hold {
			action = tessera.BrowseInside
		}
	default:
		return false
	}
	if m == nil || z.player == nil || z.player != m.opened || m.browser == nil {
		return true
	}
	id, err := strconv.ParseUint(z.id, 10, 32)
	if err != nil && action != tessera.BrowseRoot {
		return true
	}
	m.browser.Move(uint32(id), action, z.index)
	d.wake()
	return true
}

func browseHeader(w, h int) (pad, height int) {
	return max(5, min(w, h)/60), min(94, max(43, min(h*12/100, w/6)))
}

// Manager folders carry names and icons. Give each a readable line
// and a separate target for opening a playable folder. Keep four
// choices on even the smallest square and cap a view at one packet.
func browseGrid(w, h int) (int, int) {
	pad, bar := browseHeader(w, h)
	cols := min(5, max(1, (w+24)/300))
	available := h - bar - 3*pad
	pitch := min(125, max(64, min(w, h)/8)) + pad
	rows := min(48/cols, max((4+cols-1)/cols, (available+pad)/pitch))
	return cols, rows
}

func browseCapacity(w, h int) int {
	cols, rows := browseGrid(w, h)
	return cols * rows
}

// The manager pages by bytes. One packet can fill several screens.
// Only the first and last packet tell us the absolute item positions.
// In between, show the packet and the range within it.
func browsePosition(f *tessera.BrowsePage, step int) string {
	first, last := f.First+1, min(f.First+step, len(f.Items))
	if f.Page > 0 {
		if f.Page+1 < f.Pages {
			return fmt.Sprintf("%d/%d · %d–%d", f.Page+1, f.Pages, first, last)
		}
		offset := f.Count - len(f.Items)
		first, last = first+offset, last+offset
	}
	if first == last {
		return fmt.Sprintf("%d / %d", first, f.Count)
	}
	return fmt.Sprintf("%d–%d / %d", first, last, f.Count)
}

// Space only the rows we can show. The packet and swipe step stay fixed
// even when a short final group needs fewer columns or larger targets.
func libraryCell(b image.Rectangle, n, cols, gap, w, h, i int) image.Rectangle {
	rows := (n + cols - 1) / cols
	row, col := i/cols, i%cols
	used := min(cols, n-row*cols)
	x := b.Min.X + (b.Dx()+gap-used*(w+gap))/2 + col*(w+gap)
	y := b.Min.Y + (b.Dy()+gap-rows*(h+gap))/2 + row*(h+gap)
	return image.Rect(x, y, x+w, y+h)
}

// Categories and pictured groups can put the class symbol above
// the title. The picture bit describes the manager's catalogue only.
// A dense page keeps compact rows and the very same page step.
func browseCovers(b image.Rectangle, items []tessera.BrowseItem, gap int) (cols, w, h int) {
	pictured, folders := false, len(items) >= 4
	for _, e := range items {
		pictured = pictured || e.Pictured
		folders = folders && e.Expand && !e.Play
	}
	if !pictured && !folders {
		return 0, 0, 0
	}
	extent := min(280, max(144, min(b.Dx(), b.Dy())/3))
	cols = max(1, (b.Dx()+gap)/(extent+gap))
	rows := (len(items) + cols - 1) / cols
	cols = (len(items) + rows - 1) / rows
	w = min(320, (b.Dx()+gap)/cols-gap)
	h = min(340, w*6/5, (b.Dy()+gap)/rows-gap)
	if folders {
		w = min(410, (b.Dx()+gap)/cols-gap)
		h = min(260, w, h)
	}
	if w < 136 || h < 132 || h*5 < w*3 {
		return 0, 0, 0
	}
	return cols, w, h
}

func (r *renderer) tessBrowse(f *tessera.BrowsePage, m mediaSheet, outputs *tessera.SpeakerMenu) {
	p := r.tessPalette()
	fillCanvas(r.dst, p.bg)
	id := strconv.FormatUint(uint64(f.ID), 10)
	pad, h := browseHeader(r.w, r.h)
	b := r.dst.Rect.Inset(pad)
	bar := b
	bar.Max.Y = bar.Min.Y + h
	b.Min.Y = bar.Max.Y + pad
	r.roundFill(bar, float64(h)/2, p.card, p.card)
	var zones []mediaZone
	add := func(rect image.Rectangle, kind, index int) {
		zones = append(zones, mediaZone{r: rect, kind: kind, index: index, player: m.opened, id: id})
	}
	key := func(rect image.Rectangle, icon string, kind, index int) {
		a := rect.Inset(max(2, rect.Dy()/20))
		bg := lerp(p.card, p.text, .11)
		r.roundFill(a, float64(a.Dy())/2, bg, bg)
		r.tessKeyIcon(icon, a, a.Dy()/2, p.text)
		add(rect, kind, index)
	}
	// Keep the folder and visible range legible beside two arrows and
	// the output picker on narrow panels.
	side := min(h, max(33, bar.Dx()/7))
	left := bar
	left.Min.Y += (h - side) / 2
	left.Max = left.Min.Add(image.Pt(side, side))
	key(left, "arrow-left", mediaPartBack, 0)
	title := bar
	title.Min.X = left.Max.X + pad
	cols, rows := browseGrid(r.w, r.h)
	step := cols * rows
	heading := f.Title
	if heading == "" {
		heading = libWord(libWordLibrary)
	}
	next := f.First+step < len(f.Items) || f.Page+1 < f.Pages
	previous := f.First > 0 || f.Page > 0
	paged := !f.Loading && !f.Failed && (next || previous)
	if paged {
		arrow := left.Add(image.Pt(bar.Dx()-side, 0))
		if next {
			key(arrow, "chevron-right", mediaPartTurn, step)
		}
		if previous {
			if next {
				arrow = arrow.Sub(image.Pt(side, 0))
			}
			key(arrow, "chevron-left", mediaPartTurn, -step)
		}
		title.Max.X = arrow.Min.X
	}
	title.Max.X -= pad
	if outputs != nil && len(outputs.Rows) > 0 {
		slot := title
		slot.Min.X = slot.Max.X - min(380, max(side, title.Dx()/3))
		box := r.outputChip(slot, outputs, p)
		zones = append(zones, mediaZone{r: box, kind: mediaPartOutputs, player: m.opened, scope: outputs.Scope, id: id})
		title.Max.X = slot.Min.X - pad
	}
	margin := max(title.Min.X, r.w-title.Max.X)
	if r.w-2*margin > 3*h {
		title.Min.X, title.Max.X = margin, r.w-margin
	}
	var position string
	if paged {
		position = browsePosition(f, step)
	}
	r.tessLibraryTitle(title, heading, playerHAFolders, position, p)
	switch {
	case f.Loading, f.Failed, len(f.Items) == 0:
		message, icon := libWord(libWordEmpty), "playlist-remove"
		if f.Loading {
			message, icon = libWord(libWordLoading), "timer-sand"
		} else if f.Failed {
			message, icon = tr("tessera_unavailable"), "cloud-off-outline"
		}
		height := min(82, max(36, b.Dy()/6))
		center := b.Min.Add(b.Max).Div(2)
		y := center.Y - height
		if f.Failed {
			y -= (height + pad) / 2
		}
		symbol := image.Rect(center.X-height/2, y, center.X+(height+1)/2, y+height)
		r.tessKeyIcon(icon, symbol, height*4/5, p.sub)
		r.tessLine(image.Rect(b.Min.X, symbol.Max.Y, b.Max.X, y+2*height), message, min(36, height*2/3), false, p.sub)
		if f.Failed {
			width := min(360, b.Dx()*4/5)
			y += 2*height + pad
			retry := image.Rect(center.X-width/2, y, center.X+(width+1)/2, y+height)
			r.roundFill(retry, float64(height)/2, p.accent, p.accent)
			r.tessLine(retry.Inset(pad), tr("drawer_try_again"), min(32, height*2/3), true, p.bg)
			add(retry, mediaPartRetry, 0)
		}
	default:
		count := min(step, len(f.Items)-f.First)
		if count <= 0 {
			break
		}
		rows = (count + cols - 1) / cols
		cols = (count + rows - 1) / rows
		gap := pad + pad/3
		w := min(480, (b.Dx()+gap)/cols-gap)
		height := min(160, w*9/16, (b.Dy()+gap)/rows-gap)
		covers, cw, ch := browseCovers(b, f.Items[f.First:f.First+count], gap)
		if covers != 0 {
			cols, w, height = covers, cw, ch
		}
		for pos := range count {
			i := f.First + pos
			e := f.Items[i]
			box := libraryCell(b, count, cols, gap, w, height, pos)
			primary, open := r.tessBrowseRow(box, e, p, covers != 0)
			if !primary.Empty() {
				add(primary, mediaPartBrowse, i)
			}
			if !open.Empty() {
				add(open, mediaPartExpand, i)
			}
		}
	}
	if z, ok := r.pressPart(zones, r.dst.Rect); ok {
		r.pressOnPart(z.r, p)
	}
	r.setMedia(zones, r.dst.Rect)
}
