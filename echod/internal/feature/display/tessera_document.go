//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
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

// Short values use the usual entity layout. Get the literal string from
// the protected document so a subtitle cannot replace a password mask.
func (r *paint) tessShortNote(b image.Rectangle, t tessera.Placed, p dashPal, rows []tessera.TextRow) bool {
	full := t.FullPage && b.Dx() >= 135 && b.Dy() >= 126
	if !full && t.Rows > 1 || len(rows) != 1 || len(rows[0].Cells) != 1 || len(rows[0].Cells[0]) != 1 {
		return false
	}
	t.Value = rows[0].Cells[0][0].Text
	px := min(44, max(16, r.s(18), min(b.Dx(), b.Dy())/10))
	if full {
		px = min(44, max(18, min(b.Dx(), b.Dy())/9))
	}
	// The regular value line uses nine tenths of the title face. Long
	// notes need the full width below the heading and the document pager.
	if f := r.textFacePx(false, px*9/10); f == nil || r.width(f, t.Value) > b.Dx()-8 {
		return false
	}
	if full {
		r.tessFullSummary(b, t, p, p.card)
	} else {
		r.tessEntityRow(b, t, p, p.card)
	}
	return true
}

// tessDocument fits the first rows on the tile. Its local detail shows all
// the rows, using the same paging keys as a choice panel.
func (r *paint) tessDocument(b image.Rectangle, t tessera.Placed, p dashPal, page int) (int, int) {
	doc := t.Face.Document
	if doc == nil || b.Empty() {
		return 0, 1
	}
	detail := page >= 0
	page = max(0, page)
	if !detail && t.Entity != "screen.text" {
		if !doc.Failed && !doc.Waiting && r.tessShortNote(b, t, p, doc.Rows) {
			return 0, 1
		}
		h := min(max(32, r.s(52)), b.Dy()/3, 92)
		header := image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+h)
		header = r.tessHeadingBadge(header, t, p)
		t.Value = ""
		r.tessEntityWords(header, t, min(32, max(12, r.s(18))), false, p.text, p.sub)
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
	// Center short values. Begin a longer note immediately below its heading.
	if !detail && (t.Entity == "screen.text" || len(rows) == 1) && end-start < per {
		y += (b.Dy() - (end-start)*step) / 2
	}
	for i, row := range rows[start:end] {
		rect := image.Rect(b.Min.X, y, b.Max.X, y+step)
		ink := p.text
		icon := ""
		switch row.Kind {
		case "li":
			icon = "circle-small"
		case "h", "th":
			ink = p.accent
		}
		if icon != "" {
			r.mdiIconIn(icon, image.Rect(rect.Min.X, y, rect.Min.X+step, y+step), r.unscale(step*3/4), ink)
			rect.Min.X += step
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
