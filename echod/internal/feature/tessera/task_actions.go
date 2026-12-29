package tessera

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
)

const (
	taskRemove = 4
	taskClear  = 8
	taskRename = 16
)

var taskScopes atomic.Uint64

// Capture a new scope for each complete report, including a return to
// the same content. A partial update cannot inherit deletion authority.
func (t Tile) taskReport() uint64 {
	if domain(t.Entity) != "todo" || t.A == nil || t.X == nil {
		return 0
	}
	// The stock list reports its backend delete support alongside the
	// independent, tile-specific flags. Require both for a removal.
	var a struct {
		Features int `json:"supported_features"`
	}
	if json.Unmarshal(t.A, &a) != nil || a.Features < 0 || a.Features&2 == 0 {
		return 0
	}
	return taskScopes.Add(1)
}

func (t Tile) taskDocument() *Document {
	d := todoDocument(t.X)
	if t.grant != 0 && t.taskFrame != 0 && canInput(t, tileOptions(t)) && t.State == strconv.Itoa(d.OpenTasks) {
		d.taskFrame = t.taskFrame
	}
	return d
}

// ClearTaskKey is for the completed section only. All completed items in
// the list are affected, including those beyond the sender's row limit.
func (d *Document) ClearTaskKey() string {
	if d == nil || d.taskFrame == 0 || d.todoFlags&taskClear == 0 || d.completed == 0 || d.Failed || d.Waiting {
		return ""
	}
	for _, row := range d.Rows {
		if row.Checking || row.DoneSection != (row.Kind == "done") {
			return ""
		}
	}
	return "edit:clear:" + strconv.FormatUint(d.taskFrame, 10) + ":" + strconv.Itoa(d.completed)
}

// TaskOption is a transient offer for one row or all completed items. It is
// never serialized and never identifies an item by its title or position.
type TaskOption struct {
	Name      string `json:"-"`
	Rename    string `json:"-"`
	Remove    string `json:"-"`
	Confirm   string `json:"-"`
	Completed int    `json:"-"`
	key       string
	item      int
}

// Identical visible titles cannot distinguish two deletion prompts.
func (d *Document) removable(row TextRow) bool {
	if d.taskFrame == 0 || d.todoFlags&taskRemove == 0 {
		return false
	}
	for _, other := range d.Rows {
		if len(other.Cells) != 1 || len(other.Cells[0]) != 1 || other.item != row.item && other.Cells[0][0].Text == row.Cells[0][0].Text {
			return false
		}
	}
	return true
}

// TaskRow offers a hold-only hit on lists where row actions work without
// Tick. Ordinary taps on such a target cannot dispatch a status change.
func (d *Document) TaskRow(row TextRow) string {
	if d == nil || d.Waiting || d.Failed || row.TaskKey() == "" || len(row.Cells) != 1 || len(row.Cells[0]) != 1 {
		return ""
	}
	name := row.Cells[0][0].Text
	// The manager clips summaries to 64 UTF-8 bytes with an ellipsis.
	// Never offer a partial title as the original, even on a wide screen.
	if d.todoFlags&taskRename == 0 && !d.removable(row) || name == "" || len(name) > 64 || !literalText(name) || strings.HasSuffix(name, "…") ||
		strings.ContainsRune(name, '�') || strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 || strings.Join(strings.Fields(name), " ") != name {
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
		offer := &TaskOption{Name: row.Cells[0][0].Text, key: row.TaskKey(), item: row.item}
		if d.todoFlags&taskRename != 0 {
			offer.Rename = "edit:rename:" + strconv.Itoa(row.item)
		}
		if d.removable(row) {
			offer.Remove = "edit:remove:" + strconv.Itoa(row.item) + ":" + strconv.FormatUint(d.taskFrame, 10)
		}
		return offer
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
	if p.task.Completed > 0 {
		if p.task.key == doc.ClearTaskKey() {
			return true
		}
	} else if target := doc.option(p.task.key); target != nil {
		// An in-progress rename follows the same unchanged item after
		// reordering. A deletion never follows a replacement report.
		target.Confirm = p.task.Confirm
		if p.draft != nil {
			target.Remove = p.task.Remove
		}
		if *target == *p.task {
			return true
		}
	}
	p.task, p.draft = nil, nil
	return false
}

func (p *panelRef) startRename(key, session string) {
	if p.task.Confirm != "" || key == "" || key != p.task.Rename {
		p.task = nil
		return
	}
	name := p.task.Name
	p.draft = &draft{Editor: Editor{Value: name, Cursor: len(name), Renaming: true}, original: name, session: session, rules: taskTitleRules()}
}

const taskTitleBytes = 120

func taskTitleRules() textRules { return textRules{todo: true, min: 1, max: taskTitleBytes} }

// Every prompt has its own control ID. A late tap from an earlier
// confirmation cannot approve a reopened prompt on the same item.
func (a *TaskOption) arm() {
	a.Confirm = "edit:confirm:" + strconv.FormatUint(taskScopes.Add(1), 10)
}

// taskRemoval handles the local prompts for a focused, granted list.
// Return an action only when consuming the exact current confirmation.
func (s *Screen) taskRemoval(p *panelRef, t Tile, o options, doc *Document, key string) (approved *TaskOption, handled bool) {
	offer := p.task
	switch {
	case offer == nil:
		if key != doc.ClearTaskKey() {
			return nil, false
		}
		// An outstanding check could change which tasks would be cleared.
		if b := s.tasks[p.index]; b == nil || b.grant != p.grant || len(b.checks) == 0 {
			p.task = &TaskOption{Name: describe(t, o, screenLang()).Name, Completed: doc.completed, key: key}
			p.task.arm()
		}
	case offer.Confirm != "":
		p.task = nil
		if key == offer.Confirm {
			return offer, true
		}
	case key == offer.Remove:
		offer.arm()
	default:
		return nil, false
	}
	return nil, true
}
