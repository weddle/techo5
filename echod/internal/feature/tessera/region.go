package tessera

import (
	"strconv"
	"strings"
)

// NumberFormat belongs to one rendered layout. A second screen, preview or
// newer begin must never change an existing view's labels. The zero value
// leaves numbers and unit spacing exactly as the caller supplied them.
type NumberFormat struct {
	group, decimal byte
	fiveDigits     bool
	percentSpace   bool
}

func (b Begin) numberFormat() NumberFormat {
	var f NumberFormat
	switch string(b.Numbers) {
	case `"point"`:
		f.group, f.decimal = ',', '.'
	case `"comma"`:
		f.group, f.decimal = '.', ','
	case `"space"`:
		f.group, f.decimal = ' ', ','
	default:
		return f
	}
	switch string(b.GroupMin) {
	case "", "1":
	case "2":
		f.fiveDigits = true
	default:
		return NumberFormat{}
	}
	f.percentSpace = string(b.PercentSpace) == "true"
	return f
}

// Label accepts one unformatted decimal and the suffix the caller would
// normally append. Keep the sign, display precision and trailing zeros.
// Never parse a label, option, timestamp or already localized string.
func (f NumberFormat) Label(value, suffix string) string {
	if f.decimal == 0 {
		return value + suffix
	}
	unsigned := strings.TrimPrefix(value, "-")
	whole, fraction, point := strings.Cut(unsigned, ".")
	if !decimalDigits(whole) || point && !decimalDigits(fraction) || len(whole) > 1 && whole[0] == '0' {
		return value + suffix
	}
	if suffix == "%" || suffix == " %" {
		suffix = f.PercentSign()
	}
	if len(whole) <= 3 || f.fiveDigits && len(whole) == 4 {
		if !point || f.decimal == '.' {
			return value + suffix
		}
		return strings.Replace(value, ".", ",", 1) + suffix
	}
	var out strings.Builder
	out.Grow(len(value) + len(value)/3 + len(suffix))
	if len(unsigned) < len(value) {
		out.WriteByte('-')
	}
	for i := range len(whole) {
		if i > 0 && (len(whole)-i)%3 == 0 {
			out.WriteByte(f.group)
		}
		out.WriteByte(whole[i])
	}
	if point {
		out.WriteByte(f.decimal)
		out.WriteString(fraction)
	}
	out.WriteString(suffix)
	return out.String()
}

func decimalDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// PercentSign includes a leading space if the screen requests it.
func (f NumberFormat) PercentSign() string {
	if f.percentSpace {
		return " %"
	}
	return "%"
}

func (f NumberFormat) Percent(n int) string {
	return strconv.Itoa(n) + f.PercentSign()
}
