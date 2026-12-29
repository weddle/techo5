package tessera

import (
	"encoding/json"
	"strings"
)

// EnergyReport is one read-only recorder answer. Statistics identifiers used
// to open a row stay private. Never use the name, index or icon as a target.
type EnergyReport struct {
	periodKnown   bool
	missingTotals uint8
	EnergyDay
	Name       string           `json:"name"`
	Start      int64            `json:"t0"`
	Offset     int64            `json:"o"`
	Count      int              `json:"n"`
	Tabs       int              `json:"tb"`
	Totals     []float64        `json:"tot"`
	Tracked    float64          `json:"t"`
	Untracked  float64          `json:"x"`
	Max        float64          `json:"max"`
	Page       int              `json:"pg"`
	Pages      int              `json:"pages"`
	Rows       []EnergyRow      `json:"-"`
	Charge     []*float64       `json:"sc"`
	Percent    *float64         `json:"sn"`
	Power      *float64         `json:"pw"`
	Full       int64            `json:"tf"`
	Empty      int64            `json:"te"`
	Flow       []float64        `json:"sp"`
	Coverage   *float64         `json:"cv"`
	Capacity   *float64         `json:"cap"`
	Cycles     *float64         `json:"cy"`
	Efficiency *float64         `json:"ef"`
	Batteries  []BatteryReading `json:"-"`
}

type EnergyRow struct {
	Name, Icon    string
	Value         float64
	Color, Inside int
	id            string
}

type BatteryReading struct {
	Name              string
	Percent, Capacity *float64
}

// SourceTotal distinguishes a measured zero from a missing total or
// a source with no recorder readings anywhere in this period.
func (e *EnergyReport) SourceTotal(i int) *float64 {
	if i < 0 || i >= len(e.Totals) || i >= len(e.Series) || e.missingTotals&(1<<i) != 0 {
		return nil
	}
	for _, v := range e.Series[i] {
		if v != nil {
			return &e.Totals[i]
		}
	}
	return nil
}

func energyStat(id string) bool {
	// Both entity IDs and external recorder statistics occur in Energy.
	if len(id) > 255 {
		return false
	}
	if validTileEntity(id) {
		return true
	}
	source, key, ok := strings.Cut(id, ":")
	if !ok || !validTileEntity(source+".id") || key == "" {
		return false
	}
	for _, c := range key {
		if c != '_' && c != '.' && c != '-' && (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func energyNumber(v *float64, limit float64) bool {
	return v == nil || *v >= 0 && *v <= limit
}

func (a *EnergyDay) validBars(n int) bool {
	if n <= 0 || n > 31 || len(a.Sources) == 0 || len(a.Sources) > 4 || len(a.Sources) != len(a.Series) || len(a.Forecast) > 0 && len(a.Forecast) != n {
		return false
	}
	for i, layer := range a.Series {
		if len(layer) != n {
			return false
		}
		switch k := a.Sources[i]; k {
		case "solar", "battery", "grid", "home", "charge", "return":
		default:
			if len(k) != 2 || k[0] != 'c' || k[1] < '0' || k[1] > '8' {
				return false
			}
		}
		for _, v := range layer {
			if !energyNumber(v, 1e12) {
				return false
			}
		}
	}
	for _, v := range a.Forecast {
		if !energyNumber(&v, 1e12) {
			return false
		}
	}
	return true
}

// Check the exact question and the shape of the reply before accepting
// values for drawing. A day may contain 23 or 25 hours at a clock change.
func decodeEnergy(raw []byte, q energyQuery, view uint32) *EnergyReport {
	var m struct {
		EnergyReport
		View                  uint32
		What, Span, ID, Error string
		Back                  *int
		Totals                []*float64 `json:"tot"`
		Offset                *int64     `json:"o"`
		Current               *int       `json:"now"`
		Page                  *int       `json:"pg"`
		Tracked               *float64   `json:"t"`
		Untracked             *float64   `json:"x"`
		Max                   *float64   `json:"max"`
		Per                   int
		Devices               []struct {
			ID     string          `json:"e"`
			Name   string          `json:"n"`
			Icon   json.RawMessage `json:"i"`
			Value  *float64        `json:"v"`
			Color  int             `json:"c"`
			Inside int             `json:"in"`
		} `json:"d"`
		Cells [][]json.RawMessage `json:"bt"`
	}
	if len(raw) > MaxMessage || json.Unmarshal(raw, &m) != nil || m.Error != "" || m.View != view || m.What != q.what || m.Span != q.span || (m.Back == nil && q.back != 0 || m.Back != nil && *m.Back != q.back) || m.ID != q.id {
		return nil
	}
	e := &m.EnergyReport
	e.periodKnown = m.Back != nil && m.Offset != nil && m.Current != nil
	if m.Offset != nil {
		e.Offset = *m.Offset
	}
	if m.Current != nil {
		e.Current = *m.Current
	}
	if e.Start <= 0 || e.Start > 253402300799 || e.Offset < -86400 || e.Offset > 86400 || e.Tabs < 0 || e.Tabs > 7 || e.Total == nil || !energyNumber(e.Total, 1e12) || e.Current < -1 || e.Current >= e.Count {
		return nil
	}
	n := e.Count
	if !(q.span == "day" && n >= 23 && n <= 25 || q.span == "week" && n == 7 || q.span == "month" && n >= 28 && n <= 31 || q.span == "year" && n == 12) {
		return nil
	}
	if q.what == "devices" {
		if m.Page == nil || m.Tracked == nil || m.Untracked == nil || m.Max == nil {
			return nil
		}
		e.Page, e.Tracked, e.Untracked, e.Max = *m.Page, *m.Tracked, *m.Untracked, *m.Max
		if m.Per != q.per || e.Pages < 1 || e.Pages > 65535 || e.Page != min(q.page, e.Pages-1) || m.Devices == nil || len(m.Devices) > q.per || !energyNumber(&e.Tracked, 1e12) || !energyNumber(&e.Untracked, 1e12) || !energyNumber(&e.Max, 1e12) {
			return nil
		}
		seen := map[string]bool{q.id: true}
		for _, row := range m.Devices {
			if seen[row.ID] || !energyStat(row.ID) || row.Color < 0 || row.Color > 8 || row.Inside < 0 || row.Inside > 65535 || row.Value == nil || !energyNumber(row.Value, 1e12) || strings.TrimSpace(row.Name) == "" {
				return nil
			}
			seen[row.ID] = true
			icon, _ := iconName(row.Icon)
			e.Rows = append(e.Rows, EnergyRow{Name: row.Name, Icon: icon, id: row.ID, Value: *row.Value, Color: row.Color, Inside: row.Inside})
		}
		return e
	}
	if !e.validBars(n) || len(m.Totals) != len(e.Series) {
		return nil
	}
	e.Totals = make([]float64, len(m.Totals))
	for i, v := range m.Totals {
		if !energyNumber(v, 1e12) {
			return nil
		}
		if v == nil {
			e.missingTotals |= 1 << i
			continue
		}
		e.Totals[i] = *v
	}
	if q.what != "storage" {
		return e
	}
	if len(e.Flow) != 4 || len(e.Charge) != 0 && len(e.Charge) != n || !energyNumber(e.Percent, 100) || !energyNumber(e.Coverage, 100) || !energyNumber(e.Capacity, 1e12) || !energyNumber(e.Efficiency, 1e12) || !energyNumber(e.Cycles, 1e12) || e.Power != nil && (*e.Power < -1e12 || *e.Power > 1e12) || e.Full < 0 || e.Empty < 0 || e.Full > 253402300799 || e.Empty > 253402300799 {
		return nil
	}
	for _, v := range e.Flow {
		if !energyNumber(&v, 1e12) {
			return nil
		}
	}
	for _, v := range e.Charge {
		if !energyNumber(v, 100) {
			return nil
		}
	}
	for _, cell := range m.Cells {
		var b BatteryReading
		if len(cell) != 3 || json.Unmarshal(cell[0], &b.Name) != nil || json.Unmarshal(cell[1], &b.Percent) != nil || json.Unmarshal(cell[2], &b.Capacity) != nil || !energyNumber(b.Percent, 100) || !energyNumber(b.Capacity, 1e12) {
			return nil
		}
		e.Batteries = append(e.Batteries, b)
	}
	return e
}
