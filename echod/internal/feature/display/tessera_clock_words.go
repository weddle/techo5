//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

type clockWord struct {
	text string
	on   bool
}

// Build a stable English layout from TECHO5's native spoken-time
// vocabulary. Each word has its own place, including separate occurrences
// of "five" and "ten" in the minute and hour banks. Four lights count the
// extra minutes after the last five-minute boundary.
func clockWordPairs(now time.Time) ([11][2]clockWord, int) {
	var rows [11][2]clockWord
	residual := now.Minute() % 5
	mark := now.Add(-time.Duration(residual) * time.Minute)
	spoken := locale.SayTime(mark, "en")
	say := func(h, m int) locale.SaidTime {
		return locale.SayTime(time.Date(2000, 1, 1, h, m, 0, 0, time.UTC), "en")
	}
	count := func(m int) clockWord {
		name := say(1, m).Count
		first, second, _ := strings.Cut(spoken.Count, "-")
		return clockWord{name, name == first || name == second}
	}
	rows[0] = [2]clockWord{{spoken.Intro, true}, count(30)}
	rows[1] = [2]clockWord{count(20), count(5)}
	rows[2] = [2]clockWord{count(10), count(15)}
	past, to := say(1, 5).Link, say(1, 55).Link
	rows[3] = [2]clockWord{{past, spoken.Link == past}, {to, spoken.Link == to}}
	hour := spoken.Hour
	if mark.Minute() == 0 {
		// Treat noon and midnight as twelve in the number rows.
		hour = say(mark.Hour(), 5).Hour
	}
	for i := 0; i < 12; i++ {
		name := say(i+1, 5).Hour
		rows[4+i/2][i%2] = clockWord{name, name == hour}
	}
	_, oclock, _ := strings.Cut(say(1, 0).Hour, " ")
	rows[10][0] = clockWord{oclock, mark.Minute() == 0}
	return rows, residual
}

func (r *paint) tessWordField(b image.Rectangle, p dashPal, card color.RGBA, now time.Time) bool {
	if lang := screenLang(); lang != "" && lang != "en" {
		return false
	}
	const columns = 13
	const lines = 11
	pitch := min(b.Dx()/columns, b.Dy()/lines)
	if pitch < 15 {
		return false
	}
	px := min(96, pitch*9/10)
	px -= px % 2
	face := r.textFacePx(true, px)
	if face == nil || r.width(face, "W") > pitch {
		return false
	}
	// Slightly wider column spacing uses the available room on a tablet.
	dx := min(b.Dx()/columns, pitch*5/4)
	x := b.Min.X + (b.Dx()-columns*dx)/2 + dx/2
	y := b.Min.Y + (b.Dy()-lines*pitch)/2 + pitch/2
	rows, remaining := clockWordPairs(now)
	for _, row := range rows {
		if len(row[0].text)+len(row[1].text) > columns {
			return false
		}
	}
	muted := lerp(card, p.text, .19)
	mid := tessMidline(face)
	for row, tokens := range rows {
		var letters [columns]byte
		var lit [columns]bool
		for i, pair := range tokens {
			word := strings.ToUpper(pair.text)
			left := 0
			if i == 1 {
				left = columns - len(word)
			}
			for j := range len(word) {
				letters[left+j] = word[j]
				lit[left+j] = pair.on
			}
		}
		for i, cell := range letters {
			cx, cy := x+i*dx, y+row*pitch
			c := muted
			if row == lines-1 && i >= columns-4 {
				if i < columns-4+remaining {
					c = p.accent
				}
				r.aaDisc(float64(cx), float64(cy), float64(pitch)/5, c)
				continue
			}
			if cell == 0 {
				const filler = "CLOCKTIME"
				cell = filler[(row*5+i*7)%len(filler)]
			}
			if lit[i] {
				c = p.text
			}
			s := string(cell)
			r.text(face, s, cx-r.width(face, s)/2, cy+mid, c)
		}
	}
	return true
}
