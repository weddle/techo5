package tessera

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	taskStill   = 2 * time.Second
	taskTimeout = 8 * time.Second
)

// Only numeric handles, never text, live beyond the current task frame.
// An unanswered tick is visual only. No timers retry a manager action.
type taskFeedback struct {
	rev, entity string
	grant       uint64
	order       map[int]int
	done        map[int]bool
	latest      time.Time
	checks      map[int]taskCheck
}

type taskCheck struct {
	at   time.Time
	done bool
}

// Caller holds s.mu. Rapid taps on different items form one stationary
// batch, but each unanswered change expires on its own.
func (s *Screen) startTask(t Tile, rev string, d *Document, row TextRow, now time.Time) bool {
	if s.tasks == nil {
		s.tasks = make(map[int]*taskFeedback)
	}
	b := s.tasks[t.I]
	if b == nil || b.rev != rev || b.entity != t.Entity || b.grant != t.grant {
		b = &taskFeedback{rev: rev, entity: t.Entity, grant: t.grant, checks: make(map[int]taskCheck)}
		s.tasks[t.I] = b
	}
	done := row.Kind != "done"
	if old, ok := b.checks[row.item]; ok && done == old.done && now.Sub(old.at) < taskTimeout {
		return false
	}
	if b.order == nil || now.Sub(b.latest) >= taskStill {
		b.order = make(map[int]int)
		b.done = make(map[int]bool)
		for j, r := range d.Rows {
			b.order[r.item] = j + 1
			b.done[r.item] = r.Kind == "done"
		}
	}
	b.latest = now
	b.checks[row.item] = taskCheck{at: now, done: done}
	for _, delay := range []time.Duration{taskStill, taskTimeout} {
		time.AfterFunc(delay, func() { Changed.Emit(struct{}{}) })
	}
	return true
}

// Match the exact sender and list. Never resurrect a hidden or deleted item,
// and return immediately to HA's data on loss of editing permission.
func (s *Screen) taskView(v *View, now time.Time) {
	for i, b := range s.tasks {
		if b.rev != v.Rev || now.Sub(b.latest) >= taskTimeout {
			delete(s.tasks, i)
			continue
		}
		var target *Placed
		for _, page := range v.Pages {
			for j := range page.Tiles {
				if t := &page.Tiles[j]; t.I == i && t.Entity == b.entity {
					target = t
					break
				}
			}
		}
		if target == nil {
			delete(s.tasks, i)
			continue
		}
		grant, _, tick := target.TaskAccess()
		if !tick || grant != b.grant {
			delete(s.tasks, i)
			continue
		}
		d := target.Face.Document
		still := now.Sub(b.latest) < taskStill
		seen := make(map[int]bool)
		for j := range d.Rows {
			r := &d.Rows[j]
			seen[r.item] = true
			if change, ok := b.checks[r.item]; ok {
				if (r.Kind == "done") == change.done || now.Sub(change.at) >= taskTimeout {
					delete(b.checks, r.item)
				} else {
					r.Checking = true
					r.Due = nil
					if change.done {
						r.Kind = "done"
						d.OpenTasks = max(0, d.OpenTasks-1)
					} else {
						r.Kind = "task"
						d.OpenTasks++
					}
				}
			}
			r.DoneSection = r.Kind == "done"
			if prior, ok := b.done[r.item]; still && ok {
				r.DoneSection = prior
			}
		}
		for id := range b.checks {
			if !seen[id] {
				delete(b.checks, id)
			}
		}
		if target.Value == target.State {
			target.Value = strconv.Itoa(d.OpenTasks)
		}
		if !still && len(b.checks) == 0 {
			delete(s.tasks, i)
			continue
		}
		slices.SortStableFunc(d.Rows, func(a, z TextRow) int {
			if a.DoneSection != z.DoneSection {
				if a.DoneSection {
					return 1
				}
				return -1
			}
			if still {
				rank := func(r TextRow) int {
					if j := b.order[r.item]; j > 0 {
						return j
					}
					return len(b.order) + 1
				}
				return cmp.Compare(rank(a), rank(z))
			}
			return 0
		})
	}
}

// Suggestions come only from the sender's add-enabled card. Never use
// truncated or templated values, and never put a title in a control ID.
func taskSuggestions(raw []string) []string {
	var out []string
	for _, name := range raw[:min(12, len(raw))] {
		if name == "" || len(name) > 120 || name != strings.TrimSpace(name) || !literalText(name) || strings.HasSuffix(name, "…") || strings.IndexFunc(name, unicode.IsControl) >= 0 || slices.Contains(out, name) {
			continue
		}
		out = append(out, name)
	}
	return out
}

// HasTaskSuggestions keeps the editor field the same size while the
// current prefix temporarily leaves no matching titles to show.
func (e Editor) HasTaskSuggestions() bool { return len(e.suggestions) > 0 }

func (e Editor) TaskSuggestions() []Choice {
	prefix := strings.ToLower(e.Value)
	var out []Choice
	for i, s := range e.suggestions {
		if s != e.Value && strings.HasPrefix(strings.ToLower(s), prefix) {
			out = append(out, Choice{Value: "edit:suggest:" + strconv.Itoa(i), Label: s})
		}
	}
	return out
}

// Never reuse a chip's index for a different title. When an earlier
// Add changes the offers, discard them for this entry only. An active
// choice from the old list is discarded along with its draft.
func (d *draft) acceptSuggestions(now []string) bool {
	if slices.Equal(d.suggestions, now) {
		return true
	}
	d.suggestions = nil
	return !d.selected
}

func (d *draft) selectSuggestion(key string) {
	for _, c := range d.TaskSuggestions() {
		if key == c.Value {
			d.selected = true
			d.Value, d.Cursor, d.Valid, d.Shifted, d.Sent = c.Label, len(c.Label), true, false, false
			return // still needs an explicit save
		}
	}
}
