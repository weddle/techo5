package tessera

import (
	"encoding/json"
	"image/color"
	"math"
	"strconv"
	"strings"
	"time"
)

// Face is the part of a nonstandard tile needed for drawing. No HA connection
// or separate timer is needed. Time-dependent values use the frame's clock.
type Face struct {
	Kind, Style         string
	Seconds             bool
	Air                 *Air
	Window              *Window
	Meter               *Meter
	Agenda              *Agenda
	Power               *Power
	Energy              *EnergyDay
	NoReadings          bool `json:"-"`
	Document            *Document
	End                 int64
	Remaining, Duration int
	Rise, Set, Horizon  string
	Keys                [3]*Placed
}

// Air is the manager's optional sky data. Its units are independent of
// the displayed readings. In particular zero cloud is different from no report.
type Air struct {
	Cloud   *float64 `json:"c"`
	Rain    *float64 `json:"r"`
	Wind    *float64 `json:"w"`
	UV      *float64 `json:"u"`
	Celsius *float64 `json:"t"`
}

// Window holds visual state only. In particular an access cover may have
// a reported position but must never acquire a slider on that account.
type Window struct {
	Kind, Closes, Fabric string
	Position, Tilt       float64
	MiddleOpen           bool
}

// SlatOpening maps the motor's reported position to its visible opening.
// Commands still use the original motor percentage in either orientation.
func (w *Window) SlatOpening(v float64) float64 {
	if w.MiddleOpen {
		return 100 - math.Abs(2*v-100)
	}
	return v
}

func coverWindow(t Tile, o options) *Face {
	a := attrs(t.A)
	position, hasPosition := coverPercent(a, "current_position")
	tilt, hasTilt := coverPercent(a, "current_tilt_position")
	if !hasPosition && !hasTilt {
		return nil
	}
	kind, closes := coverDesign(a, o)
	if hasTilt && !hasPosition {
		kind, closes, position = "blind", "top", 0
	}
	window := &Window{Kind: kind, Closes: closes, Fabric: o.Fabric, Position: position, Tilt: -1, MiddleOpen: o.TiltOpen == "50"}
	if hasTilt {
		window.Tilt = window.SlatOpening(tilt)
	}
	var x struct{ Rise, Set string }
	_ = json.Unmarshal(t.X, &x)
	return &Face{Kind: "window", Style: o.CoverLook, Rise: x.Rise, Set: x.Set, Window: window}
}

type Meter struct {
	Value, Min, Max float64
	Limits          []float64
	Colors          []color.RGBA
}

type Power struct {
	Home      string      `json:"n"`
	Equipment []PowerLoad `json:"d"`
	Sources   int         `json:"h"`
	Watts     []float64   `json:"p"` // solar, grid in/out, battery out/in, household
	Flows     []*float64  `json:"f"` // solar to home/grid/battery, grid to home/battery, battery to home/grid
	Charge    *float64    `json:"c"`
}

// Decode the six instantaneous readings separately so a JSON null
// cannot silently become a measured zero on the grid or house.
func powerOf(raw json.RawMessage) *Power {
	var x struct {
		Power
		Samples []*float64 `json:"p"`
	}
	if json.Unmarshal(raw, &x) != nil || x.Sources <= 0 || len(x.Samples) != 6 {
		return nil
	}
	x.Watts = make([]float64, len(x.Samples))
	for i, v := range x.Samples {
		if v == nil || !energyNumber(v, 1e12) {
			return nil
		}
		x.Watts[i] = *v
	}
	return &x.Power
}

type EnergyDay struct {
	Total    *float64     `json:"u"`
	Sources  []string     `json:"k"`
	Series   [][]*float64 `json:"s"`
	Forecast []float64    `json:"f"`
	Current  int          `json:"now"`
}

func energyDayOf(raw json.RawMessage) *EnergyDay {
	var x struct{ Et *EnergyDay }
	if json.Unmarshal(raw, &x) != nil || x.Et == nil || x.Et.Total == nil || !energyNumber(x.Et.Total, 1e12) {
		return nil
	}
	day := x.Et
	if len(day.Series) == 0 || !day.validBars(len(day.Series[0])) {
		return nil
	}
	// The sender includes a zero total even when every bucket is null.
	for _, layer := range day.Series {
		for _, v := range layer {
			if v != nil {
				return day
			}
		}
	}
	return nil
}

func meterOf(t Tile) *Meter {
	v, err := strconv.ParseFloat(t.State, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	var o struct {
		Min, Max   *float64
		Segments   int
		Thresholds []float64
		Colors     []uint32
	}
	if json.Unmarshal(t.O, &o) != nil {
		return nil
	}
	m := &Meter{Value: v, Max: 100}
	if o.Min != nil && o.Max != nil && *o.Max > *o.Min && !math.IsInf(*o.Max-*o.Min, 0) {
		m.Min, m.Max = *o.Min, *o.Max
	}
	n := min(3, max(1, o.Segments))
	for i := 0; i < n-1; i++ {
		threshold := m.Min + (m.Max-m.Min)*([]float64{.8, .9}[i])
		if len(o.Thresholds) == n-1 {
			threshold = o.Thresholds[i]
		}
		m.Limits = append(m.Limits, threshold)
	}
	for _, c := range o.Colors[:min(n, len(o.Colors))] {
		m.Colors = append(m.Colors, color.RGBA{byte(c >> 16), byte(c >> 8), byte(c), 255})
	}
	return m
}

// Timer values are H:MM:SS. A reported zero remaining is meaningful.
func durationSeconds(v string) (int, bool) {
	if len(v) < 7 || len(v) > 10 {
		return 0, false
	}
	p := strings.Split(v, ":")
	if len(p) != 3 {
		return 0, false
	}
	total := 0
	for i, s := range p {
		n, err := strconv.ParseUint(s, 10, 16)
		if err != nil || i > 0 && (len(s) != 2 || n >= 60) {
			return 0, false
		}
		total = total*60 + int(n)
	}
	return total, true
}

func faceOf(t Tile, o options) *Face {
	if readable(t.Entity) {
		return &Face{Kind: "document", Document: document(t)}
	}
	switch t.Entity {
	case "screen.clock", "screen.nightstand":
		var x struct{ Rise, Set string }
		_ = json.Unmarshal(t.X, &x)
		return &Face{Kind: t.Entity, Style: o.Display, Seconds: o.Seconds, Rise: x.Rise, Set: x.Set}
	case "screen.energy":
		return &Face{Kind: t.Entity, Style: o.Flow, Power: powerOf(t.X)}
	case "screen.energy_today", "screen.solar_today":
		day := energyDayOf(t.X)
		return &Face{Kind: t.Entity, Energy: day, NoReadings: day == nil && t.State == "ok" && (o.Sub == "" || o.Sub == "auto")}
	}
	switch domain(t.Entity) {
	case "weather":
		if o.Display == "sky" {
			var x struct {
				Rise, Set string
				Air       *Air
			}
			if json.Unmarshal(t.X, &x) != nil {
				x.Air = nil
			}
			return &Face{Kind: "sky", Rise: x.Rise, Set: x.Set, Air: x.Air}
		}
	case "light":
		if o.Display == "glow" {
			return &Face{Kind: "glow"}
		}
	case "cover":
		if o.Display != "watch" {
			return coverWindow(t, o)
		}
	case "sensor":
		if o.Display == "meter" {
			var opts struct{ Meter string }
			_ = json.Unmarshal(t.O, &opts)
			if m := meterOf(t); m != nil {
				return &Face{Kind: "meter", Style: opts.Meter, Meter: m}
			}
		}
	case "timer":
		// A chosen subtitle replaces the automatic time on both styles.
		if o.Sub != "" && o.Sub != "auto" {
			break
		}
		var x struct {
			End      int64
			Dur, Rem string
		}
		if json.Unmarshal(t.X, &x) != nil {
			break
		}
		duration, _ := durationSeconds(x.Dur)
		switch t.State {
		case "idle":
			if duration > 0 {
				return &Face{Kind: "timer", Duration: duration, Remaining: duration}
			}
		case "active", "paused":
			if t.State == "paused" || x.End < 1 || x.End >= 253402300800 {
				x.End = 0
			}
			if left, ok := durationSeconds(x.Rem); ok || x.End > 0 {
				return &Face{Kind: "timer", End: x.End, Duration: duration, Remaining: left}
			}
		}
	case "calendar":
		if a := agendaOf(t.X); a != nil {
			_ = json.Unmarshal(t.O, &a.Settings)
			if a.Settings.Soon < 0 || a.Settings.Soon > 120 {
				a.Settings.Soon = 0
			}
			return &Face{Kind: "agenda", Agenda: a}
		}
	case "sun":
		var x struct{ Rise, Set string }
		if json.Unmarshal(t.X, &x) == nil {
			kind := "sun"
			if o.Display == "watch" {
				kind = "watch"
			}
			return &Face{Kind: kind, Style: o.Display, Rise: x.Rise, Set: x.Set}
		}
	}
	if o.Display == "watch" {
		return &Face{Kind: "watch"}
	}
	return nil
}

// The stock sender filters light attributes and often includes hs_color but
// neither rgb_color nor a white temperature. Keep brightness on its own bar.
func hueOf(a map[string]any) *[2]float64 {
	if hs, ok := a["hs_color"].([]any); ok && len(hs) == 2 {
		h, oh := hs[0].(float64)
		s, os := hs[1].(float64)
		if oh && os && h >= 0 && h <= 360 && s >= 0 && s <= 100 {
			return &[2]float64{h, s}
		}
	}
	return nil
}

// The reference firmware puts a bedside key's parent index in "in", its
// position (0, 1, 2) in "k". Keep its own tile index for taps and guard state.
func bedsideKeys(l *Layout, parent int, face *Face, lang string, held map[int]pending, now time.Time, numbers NumberFormat) {
	for i, t := range l.Tiles {
		var key int
		if t.In == nil || *t.In != parent || t.Slot != nil || t.Bar != 0 || domain(t.Entity) == "screen" ||
			json.Unmarshal(t.K, &key) != nil || key < 0 || key >= len(face.Keys) || face.Keys[key] != nil {
			continue
		}
		p, holding := held[i]
		holding = holding && p.holds(t, l.Rev, now)
		if holding {
			t = p.over(t)
		}
		o := tileOptions(t)
		t.numbers = numbers
		k := describe(t, o, lang)
		k.I, k.Bare, k.Level, k.Controls = i, o.Overlay == "none", nil, nil
		if holding && p.confirm && k.Taps {
			k.Confirm = true
		}
		face.Keys[key] = &k
	}
}

// SunTimes uses the manager's local HH:MM values. Converting them as UTC
// would shift them twice. A polar day can legitimately lack one event.
func (f *Face) SunTimes(clock24h bool) (string, string) {
	if f == nil {
		return "", ""
	}
	format := func(raw string) string {
		at, err := time.Parse("15:04", raw)
		if err != nil || len(raw) != 5 {
			return ""
		}
		if clock24h {
			return raw
		}
		return at.Format("3:04 PM")
	}
	return format(f.Rise), format(f.Set)
}
