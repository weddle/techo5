package tessera

import (
	"encoding/json"
	"strconv"
	"strings"
)

// A template arrives as rows already rendered by HA. It never executes on
// the screen. Task numbers are opaque manager handles, never HA UIDs.
type Document struct {
	Rows                 []TextRow
	Waiting, Failed      bool
	EmptyTemplate        bool `json:"-"` // only an explicit, successful empty row array
	OpenTasks, MoreTasks int
	todoFlags            int
	completed            int // explicit list-wide total, only exposed through a clear offer
	taskFrame            uint64
	suggestions          []string
}

type TextRow struct {
	Kind        string
	Cells       [][]TextRun
	Due         *int // days relative to the date supplied by HA
	item        int
	Checking    bool // optimistic update, waiting for this handle's new state
	DoneSection bool // keep a newly checked item in place during a batch
}

type TextRun struct {
	Tone int
	Text string
}

func plainRow(kind, text string) TextRow {
	return TextRow{Kind: kind, Cells: [][]TextRun{{{Text: text}}}}
}

func readable(entity string) bool {
	switch domain(entity) {
	case "input_text", "text", "todo":
		return true
	}
	return entity == "screen.text"
}

func document(t Tile) *Document {
	switch domain(t.Entity) {
	case "input_text", "text":
		t.protect()
		d := &Document{}
		if t.State != "unknown" && t.State != "unavailable" {
			for _, line := range strings.Split(t.State, "\n") {
				d.Rows = append(d.Rows, plainRow("p", line))
			}
		}
		return d
	case "todo":
		return t.taskDocument()
	}
	if t.Entity == "screen.text" && t.State != "ok" && (t.State != "" || len(t.X) != 0) {
		return &Document{Failed: true}
	}
	return templateDocument(t.X)
}

// TaskKey binds the requested state to the actual item. A new task at the
// same position, or a changed state on the same item, cannot take this tap.
func (r TextRow) TaskKey() string {
	if r.item == 0 || r.Checking {
		return ""
	}
	switch r.Kind {
	case "done":
		return "edit:untick:" + strconv.Itoa(r.item)
	case "late", "task":
		return "edit:tick:" + strconv.Itoa(r.item)
	}
	return ""
}

func todoDocument(x json.RawMessage) *Document {
	var data struct {
		Todo *struct {
			V, W, F int
			N, D    *int
			I       [][]json.RawMessage
			S       []string
			E       json.RawMessage
		}
	}
	if len(x) == 0 {
		return &Document{Waiting: true}
	}
	if json.Unmarshal(x, &data) != nil || data.Todo == nil || data.Todo.V != 1 {
		return &Document{Failed: true}
	}
	if data.Todo.W < 0 || len(data.Todo.E) > 0 {
		return &Document{Failed: true}
	}
	if data.Todo.W != 0 {
		return &Document{Waiting: true}
	}
	d := &Document{}
	if data.Todo.F > 0 && data.Todo.F <= 31 {
		d.todoFlags = data.Todo.F
	}
	seen := make(map[int]bool)
	if len(data.Todo.I) > 40 {
		d.todoFlags = 0
	}
	done := 0
	coherent := true
	for _, item := range data.Todo.I[:min(len(data.Todo.I), 40)] {
		var n, flags int
		var name string
		if len(item) < 3 || json.Unmarshal(item[0], &n) != nil || n <= 0 || json.Unmarshal(item[1], &flags) != nil ||
			json.Unmarshal(item[2], &name) != nil || name == "" {
			d.todoFlags = 0
			continue
		}
		if n > 2_000_000_000 || seen[n] || flags < 0 || flags > 2 || string(item[1]) == "null" {
			d.todoFlags = 0
		}
		seen[n] = true
		if len(item) > 4 || flags&1 == 0 && done > 0 || flags&1 != 0 && len(item) != 3 {
			coherent = false
		}
		row := plainRow("task", name)
		row.item = n
		switch {
		case flags&1 != 0:
			row.Kind = "done"
			row.DoneSection = true
			done++
		case flags&2 != 0:
			row.Kind = "late"
		}
		if len(item) > 3 && flags&1 == 0 {
			var days *int
			if json.Unmarshal(item[3], &days) == nil && days != nil && *days >= -9999 && *days <= 9999 {
				row.Due = days
				if *days < 0 {
					row.Kind = "late"
				}
			}
		}
		d.Rows = append(d.Rows, row)
	}
	d.OpenTasks = len(d.Rows) - done
	n, total := data.Todo.N, data.Todo.D
	// Both totals must be explicit and consistent before offering a
	// deletion. Keep older read and edit behavior for partial cards.
	if !coherent || n == nil || *n < d.OpenTasks || *n > 1_000_000 || total == nil || *total < done || *total > 1_000_000 {
		d.todoFlags &^= taskRemove | taskClear
	} else if done > 0 && *n == d.OpenTasks {
		d.completed = *total
	}
	if n != nil && *n > d.OpenTasks && *n <= 1_000_000 {
		d.MoreTasks = *n - d.OpenTasks
		d.OpenTasks = *n
	}
	// When completed rows are disabled the wire can still include
	// their count. Do not reveal hidden completions in the overflow.
	if done > 0 && total != nil && *total > done && *total <= 1_000_000 {
		d.MoreTasks += *total - done
	}
	if d.todoFlags&1 != 0 {
		d.suggestions = taskSuggestions(data.Todo.S)
	}
	return d
}

func templateDocument(x json.RawMessage) *Document {
	var data struct {
		MD *struct {
			V int
			E json.RawMessage
			R [][]json.RawMessage
		}
	}
	if len(x) == 0 {
		return &Document{Waiting: true}
	}
	if json.Unmarshal(x, &data) != nil {
		return &Document{Failed: true}
	}
	doc := data.MD
	if doc == nil {
		return &Document{Waiting: true}
	}
	// Treat an error as a status. HA exception text may contain the
	// template, entity names or a value that wasn't meant for the screen.
	if doc.V != 1 || len(doc.E) != 0 || doc.R == nil {
		return &Document{Failed: true}
	}
	if len(doc.R) == 0 {
		return &Document{EmptyTemplate: true}
	}
	d := &Document{}
	for _, r := range doc.R[:min(len(doc.R), 24)] {
		var row TextRow
		if len(r) != 2 || json.Unmarshal(r[0], &row.Kind) != nil {
			continue
		}
		var cells []json.RawMessage
		switch row.Kind {
		case "p", "li", "h":
			cells = r[1:]
		case "t", "th":
			if json.Unmarshal(r[1], &cells) != nil || len(cells) > 4 {
				continue
			}
		default:
			continue
		}
		hasText := false
		for _, cell := range cells {
			var runs [][]json.RawMessage
			if json.Unmarshal(cell, &runs) != nil {
				// Keep a missing table value from shifting the next column.
				row.Cells = append(row.Cells, nil)
				continue
			}
			var out []TextRun
			for _, run := range runs[:min(len(runs), 4)] {
				var v TextRun
				if len(run) == 2 && json.Unmarshal(run[0], &v.Tone) == nil && json.Unmarshal(run[1], &v.Text) == nil && v.Text != "" {
					out = append(out, v)
					hasText = hasText || strings.TrimSpace(v.Text) != ""
				}
			}
			row.Cells = append(row.Cells, out)
		}
		if hasText {
			d.Rows = append(d.Rows, row)
		}
	}
	d.Failed = len(d.Rows) == 0
	return d
}
