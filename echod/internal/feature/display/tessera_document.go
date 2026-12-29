//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// Use the drawn dashboard's native word wrapping and font metrics. HA has
// already parsed the template. Table cells and short styled lines keep their
// original runs; longer paragraphs flow across lines and detail pages.
func (r *paint) tessRows(rows []tessera.TextRow, mf markedFaces, width, step int) []tessera.TextRow {
	var out []tessera.TextRow
	for _, row := range rows {
		if len(row.Cells) != 1 || row.Kind == "th" || row.Kind == "t" {
			out = append(out, row)
			continue
		}
		room := width
		if row.Kind != "h" && row.Kind != "p" {
			room -= step
		}
		if row.Due != nil {
			room -= min(width/3, step*4)
		}
		var runs []dashboard.TextRun
		used := 0
		for _, s := range row.Cells[0] {
			bold := s.Tone == 1 || row.Kind == "h"
			f := mf.body
			if bold {
				f = mf.bold
			}
			used += r.width(f, s.Text)
			runs = append(runs, dashboard.TextRun{Text: s.Text, Bold: bold})
		}
		if used <= room || room <= step {
			out = append(out, row)
			continue
		}
		for i, line := range r.wrapRuns(mf, runs, room) {
			part := row
			if i > 0 && row.Kind != "h" {
				part.Kind, part.Due = "p", nil
			}
			var cell []tessera.TextRun
			for _, word := range line {
				tone := 0
				if len(runs) == 1 {
					tone = row.Cells[0][0].Tone
				} else if word.bold {
					tone = 1
				}
				cell = append(cell, tessera.TextRun{Tone: tone, Text: word.s})
			}
			part.Cells = [][]tessera.TextRun{cell}
			out = append(out, part)
		}
	}
	return out
}

// tessDocument fits the first rows on the tile. Its local detail shows all
// the rows, using the same paging keys as a choice panel.
func (r *paint) tessDocument(b image.Rectangle, t tessera.Placed, p dashPal, now time.Time, page int) (int, int) {
	doc := t.Face.Document
	if doc == nil || b.Empty() {
		return 0, 1
	}
	detail := page >= 0
	page = max(0, page)
	if !detail && t.Entity != "screen.text" {
		h := min(max(18, r.s(30)), b.Dy()/3)
		header := image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+h)
		title := t.Name
		if tesseraDomain(t.Entity) == "todo" && !doc.Waiting && !doc.Failed {
			title += " · " + t.Value
		}
		r.tessLine(header, title, r.s(23), true, p.accent)
		b.Min.Y += h + max(2, r.s(4))
	}
	if doc.Failed || doc.Waiting || len(doc.Rows) == 0 {
		s := "—"
		switch {
		case doc.Failed:
			s = tr("tessera_unavailable")
		case doc.Waiting:
			s = tr("ui_loading")
		case t.Entity == "screen.text":
			return 0, 1
		case tesseraDomain(t.Entity) == "todo":
			s = t.Value
		}
		r.tessLine(b, s, r.s(24), false, p.sub)
		return 0, 1
	}
	px := max(12, r.s(22))
	if detail {
		px = max(14, r.s(26))
	} else {
		px = min(px, max(12, b.Dy()/max(2, min(6, len(doc.Rows)+1))))
	}
	mf := markedFaces{body: r.textFacePx(false, px), bold: r.textFacePx(true, px)}
	if mf.body == nil || mf.bold == nil {
		return 0, 1
	}
	step, asc := r.lineStep(mf.body)
	step = max(step, asc+mf.body.Metrics().Descent.Ceil()+1)
	rows := r.tessRows(doc.Rows, mf, b.Dx(), step)
	per := max(1, b.Dy()/step)
	pages := max(1, (len(rows)+per-1)/per)
	page = min(page, pages-1)
	start := page * per
	end := min(start+per, len(rows))
	if step > b.Dy() {
		return page, pages
	}
	y := b.Min.Y
	if !detail && end-start < per {
		y += (b.Dy() - (end-start)*step) / 2
	}
	for i, row := range rows[start:end] {
		rect := image.Rect(b.Min.X, y, b.Max.X, y+step)
		ink := p.text
		icon := ""
		switch row.Kind {
		case "li", "task":
			icon = "circle-small"
		case "done":
			ink, icon = p.sub, "check"
		case "late":
			ink, icon = tessLegible(swatches["red"], p.card, p), "clock-alert-outline"
		case "h", "th":
			ink = p.accent
		}
		if icon != "" {
			r.mdiIconIn(icon, image.Rect(rect.Min.X, y, rect.Min.X+step, y+step), r.unscale(step*3/4), ink)
			rect.Min.X += step
		}
		if row.Due != nil && rect.Dx() > step*7 {
			when := locale.ShortDate(now.AddDate(0, 0, *row.Due), screenLang())
			w := min(rect.Dx()/3, step*4)
			r.tessLine(image.Rect(rect.Max.X-w, y, rect.Max.X, y+step), when, px-2, false, ink)
			rect.Max.X -= w
		}
		if !detail && pages > 1 && i == end-start-1 {
			n := "+" + strconv.Itoa(len(rows)-end)
			w := r.width(mf.body, n) + max(2, r.s(6))
			if rect.Dx() > w*2 {
				r.tessLine(image.Rect(rect.Max.X-w, y, rect.Max.X, y+step), n, px, false, p.sub)
				rect.Max.X -= w
			}
		}
		for col, cell := range row.Cells {
			left := rect.Min.X + rect.Dx()*col/len(row.Cells)
			right := rect.Min.X + rect.Dx()*(col+1)/len(row.Cells)
			if col+1 < len(row.Cells) {
				right -= r.s(6)
			}
			for _, run := range cell {
				if right <= left {
					break
				}
				face := mf.body
				if run.Tone == 1 || row.Kind == "h" || row.Kind == "th" {
					face = mf.bold
				}
				c := tessTone(run.Tone, ink, p)
				label := r.fit(face, run.Text, right-left)
				r.text(face, label, left, y+asc, c)
				left += r.width(face, label)
				if label != run.Text {
					break
				}
			}
		}
		y += step
	}
	return page, pages
}

func tessTone(tone int, ink color.RGBA, p dashPal) color.RGBA {
	switch tone {
	case 2:
		return tessLegible(swatches["green"], p.card, p)
	case 3:
		return tessLegible(swatches["red"], p.card, p)
	case 4:
		return p.accent
	}
	return ink
}
