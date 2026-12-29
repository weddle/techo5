//go:build !dot

package dashboard

import (
	"slices"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// A context uses the ordinary temporary renderer. Remember exactly one
// prior view, including the difference between an absent and an empty path.
// No setting is written and no second streaming or drawn session stays open.
type temporary struct {
	active  bool
	mode    config.DashboardMode
	path    string
	pathSet bool
}

func (f *Feature) changeViewLocked() {
	f.beforeContext = nil
	f.viewEpoch++
}

// ViewEpoch changes on explicit navigation or a setting change. An
// automation waiting for a turn to end cannot undo that later decision.
func (f *Feature) ViewEpoch() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.viewEpoch
}

// ContextMode resolves "current" once, when a display request is made.
func (f *Feature) ContextMode(mode string) config.DashboardMode {
	m := config.DashboardMode(strings.ToLower(strings.TrimSpace(mode)))
	if m == "current" || m == "" {
		m = f.ActiveMode()
	}
	if !slices.Contains(Modes(), m) || m == config.DashboardStreamed && config.Get().Dashboard.Server == "" {
		return config.DashboardOff
	}
	return m
}

// UseContext selects the one temporary view chosen by the display. With
// mode off it uncovers the old view, accepts the current view as manual
// ("stay"), or goes back to the saved settings ("default" or "clock").
func (f *Feature) UseContext(epoch uint64, mode config.DashboardMode, path, restore string) bool {
	f.mu.Lock()
	if f.viewEpoch != epoch {
		f.mu.Unlock()
		return false
	}
	current := temporary{f.tempActive, f.tempMode, f.tempPath, f.tempPathSet}
	next := current
	if mode != config.DashboardOff {
		if f.beforeContext == nil {
			base := current
			f.beforeContext = &base
		}
		path = navPath(path)
		next = temporary{true, mode, path, path != ""}
	} else if f.beforeContext != nil {
		switch restore {
		case "default", "clock":
			next = temporary{}
		case "stay": // keep the current view until the next manual navigation
		default:
			next = *f.beforeContext
		}
		f.beforeContext = nil
	}
	f.tempActive, f.tempMode, f.tempPath, f.tempPathSet = next.active, next.mode, next.path, next.pathSet
	f.mu.Unlock()
	if current != next {
		f.Close()
		f.CloseDrawn()
	}
	return true
}
