//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"strconv"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/segmenter"
	"golang.org/x/image/font"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Measure each run in its own face. A heading stays bold even where a
// different color is requested.
func tessRunFace(mf markedFaces, kind string, tone int) font.Face {
	if kind == "h" && mf.h1 != nil {
		return mf.h1
	}
	if kind == "h" || tone == 1 {
		return mf.bold
	}
	return mf.body
}

func (r *paint) tessCellWidth(mf markedFaces, kind string, cell []tessera.TextRun) int {
	w := 0
	for _, run := range cell {
		w += r.width(tessRunFace(mf, kind, run.Tone), run.Text)
	}
	return w
}

// Template emphasis can start or end inside a word. Find breaks in the
// whole string, then take the corresponding bytes of the original runs.
// The manager supplies at most four runs per cell.
func (r *paint) tessWrapCell(mf markedFaces, kind string, cell []tessera.TextRun, room int) [][]tessera.TextRun {
	var lines [][]tessera.TextRun
	if len(cell) == 1 {
		run := cell[0]
		for _, text := range r.wrapLines(tessRunFace(mf, kind, run.Tone), run.Text, room) {
			lines = append(lines, []tessera.TextRun{{Text: text, Tone: run.Tone}})
		}
		return lines
	}
	var buf strings.Builder
	for _, run := range cell {
		buf.WriteString(run.Text)
	}
	text := buf.String()
	var seg segmenter.Segmenter
	if seg.InitWithString(text) != nil {
		return [][]tessera.TextRun{cell}
	}
	span := func(start, end int) []tessera.TextRun {
		end = start + len(strings.TrimRightFunc(text[start:end], unicode.IsSpace))
		var line []tessera.TextRun
		for _, run := range cell {
			n := len(run.Text)
			if start < n && end > start {
				run.Text = run.Text[start:min(n, end)]
				line = append(line, run)
			}
			start, end = max(0, start-n), end-n
		}
		return line
	}
	var line []tessera.TextRun
	start := 0
	it := seg.LineIterator()
	for it.Next() {
		part := it.Line()
		end := part.OffsetInBytes + part.LengthInBytes
		next := span(start, end)
		if len(line) != 0 && r.tessCellWidth(mf, kind, next) > room {
			lines = append(lines, line)
			start = part.OffsetInBytes
			next = span(start, end)
		}
		line = next
	}
	if len(line) != 0 {
		lines = append(lines, line)
	}
	return lines
}

// HA has already parsed the template. Keep tables on one row and use
// the same wrapped lines for the tile and its detail pages.
func (r *paint) tessRows(rows []tessera.TextRow, mf markedFaces, width, step int) []tessera.TextRow {
	var out []tessera.TextRow
	for _, row := range rows {
		if len(row.Cells) != 1 || row.Kind == "th" || row.Kind == "t" {
			out = append(out, row)
			continue
		}
		room := width
		if row.Kind == "li" {
			room -= step
		}
		cell := row.Cells[0]
		if room <= step || r.tessCellWidth(mf, row.Kind, cell) <= room {
			out = append(out, row)
			continue
		}
		for i, line := range r.tessWrapCell(mf, row.Kind, cell, room) {
			part := row
			if i > 0 && row.Kind == "li" {
				part.Kind = "indent"
			}
			part.Cells = [][]tessera.TextRun{line}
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
	template := t.Entity == "screen.text"
	if template {
		// Give headings a little more weight and height when the same
		// line box can hold them. Keep page boundaries stable.
		if h := r.textFacePx(true, px+px/10); h != nil && h.Metrics().Ascent.Ceil()+h.Metrics().Descent.Ceil() < step {
			mf.h1 = h
		}
	}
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
	// Only a one-line helper value is centered beneath an entity badge.
	if !detail && !template && len(rows) == 1 && end-start < per {
		y += (b.Dy() - (end-start)*step) / 2
	}
	for i, row := range rows[start:end] {
		rect := image.Rect(b.Min.X, y, b.Max.X, y+step)
		ink := p.text
		base := y + asc
		if template {
			switch row.Kind {
			case "h":
				base = y + step/2 + tessMidline(tessRunFace(mf, row.Kind, 0))
			case "p", "li", "indent":
				ink = p.sub
			case "th":
				ink = p.accent
			}
		}
		if row.Kind == "li" || row.Kind == "indent" {
			if row.Kind == "li" {
				r.mdiIconIn("circle-small", image.Rect(rect.Min.X, y, rect.Min.X+step, y+step), r.unscale(step*3/4), ink)
			}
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
				face := tessRunFace(mf, row.Kind, run.Tone)
				if row.Kind == "th" {
					face = mf.bold
				}
				c := tessTone(run.Tone, ink, p)
				label := r.fit(face, run.Text, right-left)
				if r.width(face, label) > right-left {
					break
				}
				r.text(face, label, left, base, c)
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
	case 1:
		return p.text
	case 2:
		return tessLegible(swatches["green"], p.card, p)
	case 3:
		return tessLegible(swatches["red"], p.card, p)
	case 4:
		return p.accent
	}
	return ink
}
