package tessera

import (
	"strconv"
	"strings"
	"time"
	"unicode"
)

// TaskOption is a transient offer scoped to a single visible row. It is
// never serialized and never identifies an item by its title or position.
type TaskOption struct {
	Name   string `json:"-"`
	Rename string `json:"-"`
	key    string
	item   int
}

// TaskRow offers a hold-only hit on lists where Rename is allowed without
// Tick. Ordinary taps on such a target cannot dispatch a status change.
func (d *Document) TaskRow(row TextRow) string {
	if d == nil || d.Waiting || d.Failed || d.todoFlags&16 == 0 || row.TaskKey() == "" || len(row.Cells) != 1 || len(row.Cells[0]) != 1 {
		return ""
	}
	name := row.Cells[0][0].Text
	// The manager clips summaries to 64 UTF-8 bytes with an ellipsis.
	// Never offer a partial title as the original, even on a wide screen.
	if name == "" || len(name) > 64 || !literalText(name) || strings.HasSuffix(name, "…") ||
		strings.ContainsRune(name, '�') || strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.Join(strings.Fields(name), " ") != name {
		return ""
	}
	return "edit:row:" + strconv.Itoa(row.item)
}

func (d *Document) option(key string) *TaskOption {
	if d == nil || key == "" {
		return nil
	}
	for _, row := range d.Rows {
		only := d.TaskRow(row)
		if only == "" || key != only && key != row.TaskKey() {
			continue
		}
		return &TaskOption{Name: row.Cells[0][0].Text, Rename: "edit:rename:" + strconv.Itoa(row.item), key: row.TaskKey(), item: row.item}
	}
	return nil
}

// OpenTaskMenu is strictly local. Require the same focused list and live
// manager grant as the rendered row. A check awaiting a reply cannot also
// be renamed.
func OpenTaskMenu(i int, entity, rev, key string, grant uint64) {
	if grant != 0 && domain(entity) == "todo" {
		edit(i, entity, rev, key, editSource{grant: grant, menu: true})
	}
}

func (s *Screen) offerTask(p *panelRef, doc *Document, key string) {
	offer := doc.option(key)
	if offer == nil {
		return
	}
	if b := s.tasks[p.index]; b != nil && b.grant == p.grant {
		if check, ok := b.checks[offer.item]; ok && time.Since(check.at) < taskTimeout {
			return
		}
	}
	p.task = offer
}

// Check again when painting, on every key and at Save. A changed title,
// completion state or permission retires the offer and its private draft.
func (p *panelRef) sameTask(doc *Document) bool {
	if p.task == nil {
		return true
	}
	if target := doc.option(p.task.key); target != nil && *target == *p.task {
		return true
	}
	p.task, p.draft = nil, nil
	return false
}

func (p *panelRef) startRename(key, session string) {
	if key != p.task.Rename {
		p.task = nil
		return
	}
	name := p.task.Name
	p.draft = &draft{Editor: Editor{Value: name, Cursor: len(name), Renaming: true}, original: name, session: session, rules: taskTitleRules()}
}

const taskTitleBytes = 120

func taskTitleRules() textRules { return textRules{todo: true, min: 1, max: taskTitleBytes} }
