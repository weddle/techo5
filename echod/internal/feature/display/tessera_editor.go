//go:build !dot && !spot

package display

import (
	"image"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Reuse the screen's letter rows. Tessera has its own punctuation and
// page controls, separate from Wi-Fi and streamed dashboards.
func (r *paint) tessEditor(e *tessera.Editor, top int, pal dashPal, todo bool, key func(image.Rectangle, string, string, string, bool)) {
	width := min(r.w, 1080)
	gap := min(8, max(0, (width-240)/22), r.h/70)
	pitch := (width - gap) / 10
	left := (r.w - 10*pitch + gap) / 2
	h := min(88, (r.h-top-gap)/6)
	y := r.h - 4*h
	field := image.Rect(left, top, left+10*pitch-gap, y-gap)
	if todo && !e.Renaming && e.HasTaskSuggestions() && field.Dy() >= 56+gap {
		choices := e.TaskSuggestions()
		count := min(len(choices), 3, max(1, field.Dx()/160))
		height := min(64, field.Dy()/2-gap)
		if count > 0 {
			width := (field.Dx()+gap)/count - gap
			for i, c := range choices[:count] {
				x := field.Min.X + i*(width+gap)
				chip := image.Rect(x, field.Max.Y-height, x+width, field.Max.Y)
				key(chip, c.Value, "", c.Label, false)
			}
		}
		field.Max.Y -= height + gap
	}
	r.roundFill(field, float64(min(12, field.Dy()/3)), pal.card, pal.card)
	if todo && e.Value == "" {
		hint := tr("web_calendar_add")
		if e.Renaming {
			hint = tr("name")
		}
		if e.Sent {
			hint = tr("camera_button_sent")
		}
		r.tessLabel(field.Inset(max(5, gap)), hint, min(32, field.Dy()/2), false, pal.sub, false)
	} else {
		r.tessEditField(field.Inset(max(4, gap)), e, pal)
	}
	at := func(row, col, n int) image.Rectangle {
		x := left + col*pitch
		return image.Rect(x, y+row*h, x+n*pitch-gap, y+(row+1)*h-gap)
	}
	sym, more := "123", "#+="
	rows := keyRowsLetters
	if e.Symbols {
		sym = "abc"
		rows = []string{"1234567890", "-_.,!?@#/", `():;'"`}
		if e.Signs {
			more = "123"
			rows = []string{"+-*/=<>%&|", "[]{}~^\\`$", tessera.EditorMarks}
		}
	}
	for row, word := range rows {
		if e.Shifted && !e.Symbols {
			word = upper(word)
		}
		letters := []rune(word)
		start := (10 - len(letters)) / 2
		for i, c := range letters {
			box := at(row, start+i, 1)
			if row == 1 {
				box = box.Add(image.Pt(pitch/2, 0))
			}
			key(box, "edit:key:"+string(c), "", string(c), false)
		}
		if row == 2 {
			if e.Symbols {
				key(at(row, 0, start), "edit:signs", "", more, false)
			} else {
				key(at(row, 0, 1), "edit:shift", "arrow-up-bold", "", e.Shifted)
			}
			key(at(row, start+len(letters), 10-start-len(letters)), "edit:del", "backspace", "", false)
		}
	}
	key(at(3, 0, 2), "edit:sym", "", sym, e.Symbols)
	key(at(3, 2, 1), "edit:left", "arrow-left", "", false)
	key(at(3, 3, 3), "edit:key: ", "keyboard-space", "", false)
	key(at(3, 6, 1), "edit:right", "arrow-right", "", false)
	if todo {
		icon := "plus"
		if e.Renaming {
			icon = "check"
		}
		key(at(3, 7, 3), "edit:save", icon, "", e.Valid)
	} else {
		key(at(3, 7, 1), "edit:key:\n", "keyboard-return", "", false)
		key(at(3, 8, 2), "edit:save", "check", "", e.Valid)
	}
}

// Wrap without trimming whitespace and keep the insertion point visible.
func (r *paint) tessEditField(b image.Rectangle, e *tessera.Editor, pal dashPal) {
	size := min(32, max(14, r.s(26)), b.Dy()/2)
	f := r.textFacePx(false, size)
	if f == nil {
		return
	}
	step, asc := r.lineStep(f)
	step = max(step, asc+f.Metrics().Descent.Ceil()+1)
	if step > b.Dy() {
		return
	}
	value := e.Value[:e.Cursor] + "|" + e.Value[e.Cursor:]
	cursor, lineStart := 0, 0
	var lines []string
	for i, ch := range value {
		if ch == '\n' || r.width(f, value[lineStart:i+len(string(ch))]) > b.Dx() {
			lines = append(lines, value[lineStart:i])
			lineStart = i
			if ch == '\n' {
				lineStart++
			}
		}
		if i == e.Cursor {
			cursor = len(lines)
		}
	}
	lines = append(lines, value[lineStart:])
	per := max(1, b.Dy()/step)
	start := max(0, cursor-per+1)
	for i, line := range lines[start:min(len(lines), start+per)] {
		r.text(f, line, b.Min.X, b.Min.Y+asc+i*step, pal.text)
	}
}
