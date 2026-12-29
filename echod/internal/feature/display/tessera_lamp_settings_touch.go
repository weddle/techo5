//go:build !dot && !spot

package display

import (
	"image"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func lampMenuKey(menu *tessera.LampSettings, view uint32) string {
	if menu == nil {
		return ""
	}
	return strconv.FormatUint(menu.Scope, 10) + "/" + strconv.FormatUint(uint64(view), 10)
}

// Each destination changes the sheet owner. A queued press from the
// color sheet, an old option page or another lamp cannot cross over.
func (d *Display) lampSettingTap(s lampSession, z colorZone, x int) {
	if s.parent != s.ref || s.listing || z.lamp != s.owner {
		return
	}
	if z.kind == colorPartDone {
		if s.picker != nil {
			s.picker.Close()
			s.picker, s.page, s.chosen = nil, s.listPage, 0
		} else {
			s.settings, s.page = false, 0
		}
		d.swapLampPage(s)
		return
	}
	menu := s.ref.Settings()
	options := s.picker.Choices()
	if menu == nil || z.key != lampMenuKey(menu, options.ID) {
		return
	}
	row := int(z.value)
	switch z.kind {
	case lampPartSettings:
		if s.settings {
			return
		}
		s.settings, s.page = true, 0
	case lampPartSettingPage:
		count := len(menu.Rows)
		if s.picker != nil {
			count = len(options.Names)
		}
		if row < 0 || row >= count {
			return
		}
		s.page, s.chosen = row, 0
	case lampPartSetting:
		if !s.settings || s.picker != nil || row < 0 || row >= len(menu.Rows) {
			return
		}
		s.picker = s.ref.Options(menu.Scope, row)
		if s.picker == nil {
			return
		}
		s.row, s.listPage, s.page, s.chosen = row, s.page, 0, 0
	case lampPartNumber:
		if s.settings && s.picker == nil {
			if n, ok := settingAt(menu, z, x); ok {
				s.ref.Number(menu.Scope, row, n)
			}
			d.wake()
		}
		return
	case lampPartOption:
		if s.picker == nil || row < 0 || row >= len(options.Names) {
			return
		}
		s.chosen = row + 1
	case lampPartConfirm:
		if s.picker == nil || s.chosen == 0 || row != s.chosen-1 {
			return
		}
		s.picker.Confirm(options.ID, row)
		s.picker.Close()
		s.picker, s.page, s.chosen = nil, s.listPage, 0
	default:
		return
	}
	d.swapLampPage(s)
}

func settingAt(menu *tessera.LampSettings, z colorZone, x int) (float64, bool) {
	i := int(z.value)
	if menu == nil || z.key != lampMenuKey(menu, 0) || i < 0 || i >= len(menu.Rows) || z.r.Dx() < 2 || x < z.r.Min.X || x >= z.r.Max.X {
		return 0, false
	}
	row := menu.Rows[i]
	if row.Kind != "number" {
		return 0, false
	}
	f := float64(x-z.r.Min.X) / float64(z.r.Dx()-1)
	return row.Snap(row.Min + f*(row.Max-row.Min)), true
}

// Only a drag starting and finishing on the same number rail can
// change it. The label and current value are not slider hit targets.
func (d *Display) lampNumberDrag(x, y int, final bool) bool {
	d.mu.Lock()
	dr := &d.dashDrag
	z := dr.lampDown
	if z.kind != lampPartNumber {
		d.mu.Unlock()
		return false
	}
	s := d.tessLamp
	dr.down = dr.down && z.lamp == d.dashColor && z.lamp == s.owner && image.Pt(x, y).In(z.r)
	dr.value = float64(x)
	commit := dr.down && final
	if final {
		d.dashDrag = drawnDrag{}
	}
	d.mu.Unlock()
	if commit && d.r != nil {
		if now, _ := d.r.colorAt(x, y); now.lamp == z.lamp && now.kind == z.kind && now.key == z.key && now.r == z.r && now.value == z.value {
			d.lampSettingTap(s, z, x)
		}
	}
	d.wake()
	return true
}
