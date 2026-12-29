package tessera

import (
	"encoding/json"
	"strings"
)

// Document is display-only. A template arrives as rows already rendered by HA.
// It never executes on the screen. A task number isn't a Home Assistant UID,
// so no task actions are inferred from it.
type Document struct {
	Rows            []TextRow
	Waiting, Failed bool
}

type TextRow struct {
	Kind  string
	Cells [][]TextRun
	Due   *int // days relative to the date supplied by HA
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
		return todoDocument(t.X)
	}
	return templateDocument(t.X)
}

func todoDocument(x json.RawMessage) *Document {
	var data struct {
		Todo *struct {
			V, W int
			I    [][]json.RawMessage
		}
	}
	if len(x) == 0 {
		return &Document{Waiting: true}
	}
	if json.Unmarshal(x, &data) != nil || data.Todo == nil || data.Todo.V != 1 {
		return &Document{Failed: true}
	}
	if data.Todo.W != 0 {
		return &Document{Waiting: true}
	}
	d := &Document{}
	for _, item := range data.Todo.I {
		var n, flags int
		var name string
		if len(item) < 3 || json.Unmarshal(item[0], &n) != nil || n <= 0 || json.Unmarshal(item[1], &flags) != nil ||
			json.Unmarshal(item[2], &name) != nil || name == "" {
			continue
		}
		row := plainRow("task", name)
		switch {
		case flags&1 != 0:
			row.Kind = "done"
		case flags&2 != 0:
			row.Kind = "late"
		}
		if len(item) > 3 && flags&1 == 0 {
			var days *int
			if json.Unmarshal(item[3], &days) == nil && days != nil && *days >= -9999 && *days <= 9999 {
				row.Due = days
			}
		}
		d.Rows = append(d.Rows, row)
	}
	return d
}

func templateDocument(x json.RawMessage) *Document {
	var data struct {
		MD *struct {
			V int
			E string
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
	if doc.V != 1 || doc.E != "" {
		return &Document{Failed: true}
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
		for _, cell := range cells {
			var runs [][]json.RawMessage
			if json.Unmarshal(cell, &runs) != nil {
				continue
			}
			var out []TextRun
			for _, run := range runs[:min(len(runs), 4)] {
				var v TextRun
				if len(run) == 2 && json.Unmarshal(run[0], &v.Tone) == nil && json.Unmarshal(run[1], &v.Text) == nil && v.Text != "" {
					out = append(out, v)
				}
			}
			row.Cells = append(row.Cells, out)
		}
		if len(row.Cells) > 0 {
			d.Rows = append(d.Rows, row)
		}
	}
	return d
}
