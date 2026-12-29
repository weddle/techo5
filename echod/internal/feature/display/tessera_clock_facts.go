//go:build !dot && !spot

package display

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

type clockPeriod struct {
	name, detail string
	done         float64
}

type clockFact struct {
	name, value, note, icon string
}

type clockDetails struct {
	stamp, date, zone string
	periods           [4]clockPeriod
	facts             [9]clockFact
}

func clockOffset(seconds int) string {
	sign := "+"
	if seconds < 0 {
		sign = "-"
		seconds = -seconds
	}
	return fmt.Sprintf("UTC%s%02d:%02d", sign, seconds/3600, seconds%3600/60)
}

// A location may have no changes, half-hour changes, or entries that only
// change the zone name. Look at the recorded transitions, not fixed dates.
func clockChange(now time.Time) (time.Time, int) {
	_, offset := now.Zone()
	limit := now.AddDate(0, 0, 400)
	for t := now; t.Before(limit); {
		_, end := t.ZoneBounds()
		if end.IsZero() || !end.After(t) || end.After(limit) {
			break
		}
		_, after := end.Zone()
		if after != offset {
			return end, after
		}
		t = end
	}
	return time.Time{}, offset
}

// The same mean lunar month and January 2000 reference new moon as the
// Tessera clock. This is a phase estimate, not an astronomical ephemeris.
func clockLunar(now time.Time, lang string) clockFact {
	const month = 29.530588853 * 86400
	epoch := time.Date(2000, 1, 6, 18, 14, 0, 0, time.UTC)
	phase := float64(now.Unix()-epoch.Unix()) / month
	phase -= math.Floor(phase)
	lit := int(math.Round(50 * (1 - math.Cos(2*math.Pi*phase))))
	target, word := 0.5, tr("tessera_full_moon")
	if phase >= 0.5 {
		target, word = 1, tr("tessera_new_moon")
	}
	at := now.Add(time.Duration((target-phase)*month) * time.Second)
	icons := [8]string{"moon-new", "moon-waxing-crescent", "moon-first-quarter", "moon-waxing-gibbous", "moon-full", "moon-waning-gibbous", "moon-last-quarter", "moon-waning-crescent"}
	return clockFact{tr("tessera_moon"), fmt.Sprintf("%d%%", lit), word + " · " + locale.ShortMonthDay(at, lang), icons[int(phase*8+.5)%8]}
}

func clockSample(now, at time.Time) string {
	if at.IsZero() || at.After(now) {
		return "—"
	}
	elapsed := now.Sub(at)
	if elapsed < time.Minute {
		return tr("web_status_title")
	}
	if elapsed < time.Hour {
		return fmt.Sprintf(tr("ui_ago_min"), int(elapsed/time.Minute))
	}
	return fmt.Sprintf(tr("ui_ago_h"), int(elapsed/time.Hour))
}

func clockData(now, sample time.Time, h24 bool) clockDetails {
	lang := screenLang()
	y, m, d := now.Date()
	year := strconv.Itoa(y)
	day := now.YearDay()
	days := func(y int) int { return time.Date(y+1, 1, 0, 0, 0, 0, 0, time.UTC).YearDay() }
	count := days(y)
	length := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
	iso, week := now.ISOWeek()
	_, weeks := time.Date(iso, 12, 28, 0, 0, 0, 0, time.UTC).ISOWeek()
	weekday := (int(now.Weekday())+6)%7 + 1
	// Periods measure progress through the local calendar, even on a day
	// where the clocks change. Sunday is the last day of an ISO week.
	seconds := now.Hour()*3600 + now.Minute()*60 + now.Second()
	fraction := float64(seconds) / 86400
	left := (86400 - seconds) / 60
	yearLeft := fmt.Sprintf(tr("tessera_year_left"), count-day)
	if count-day == 1 {
		yearLeft = tr("tessera_day_left")
	}
	parts := [4]clockPeriod{
		{tr("today"), fmt.Sprintf(tr("ui_d_02d_left"), left/60, left%60), fraction},
		{tr("week"), fmt.Sprintf("%d / 7", weekday), (float64(weekday-1) + fraction) / 7},
		{locale.MonthYear(now, lang), fmt.Sprintf("%d / %d", d, length), (float64(d-1) + fraction) / float64(length)},
		{year, yearLeft, (float64(day-1) + fraction) / float64(count)},
	}

	name, offset := now.Zone()
	utc := clockOffset(offset)
	zone := utc
	if name != "" && name != utc {
		zone = name + " · " + utc
	}
	change := clockFact{tr("tessera_time_change"), tr("tessera_no_change"), utc, ""}
	if end, after := clockChange(now); !end.IsZero() {
		change.value = locale.ShortMonthDay(end, lang)
		change.note = utc + " → " + clockOffset(after)
	}
	leap := clockFact{tr("tessera_leap_year"), tr("firstrun_yes"), "366 " + tr("ui_days"), ""}
	if count != 366 {
		next := y + 1
		for days(next) != 366 {
			next++
		}
		leap.value, leap.note = tr("tessera_no"), tr("next")+" "+strconv.Itoa(next)
	}
	stamp := now.Format("3:04:05 PM")
	if h24 {
		stamp = now.Format("15:04:05")
	}
	date := locale.LongDate(now, lang) + " " + year
	if lang == "ja" {
		date = year + "年" + locale.LongDate(now, lang)
	}
	return clockDetails{stamp, date, zone, parts, [9]clockFact{
		{tr("week"), fmt.Sprintf("%d / %d", week, weeks), strconv.Itoa(iso), ""},
		{tr("tessera_year_day"), fmt.Sprintf("%d / %d", day, count), year, ""},
		{tr("month"), fmt.Sprintf("%d · Q%d", m, (m-1)/3+1), locale.MonthYear(now, lang), ""},
		leap,
		{tr("time_zone"), utc, name, ""},
		change,
		{tr("tessera_time_received"), clockSample(now, sample), "Home Assistant", ""},
		{tr("tessera_unix_time"), strconv.FormatInt(now.Unix(), 10), "1970-01-01 UTC", ""},
		clockLunar(now, lang),
	}}
}
