package tessera

import (
	"encoding/json"
	"testing"
)

func TestTesseraTemplateEmptyResult(t *testing.T) {
	for _, x := range []string{
		`{"md":{"v":1}}`, `{"md":{"v":1,"r":null}}`, `{"md":{"v":1,"e":"","r":[]}}`,
		`{"md":{"v":1,"r":[["future",[]]]}}`, `{"md":{"v":1,"r":[["p",[]]]}}`,
		`{"md":{"v":1,"r":[["p",[[2," "]]]]}}`, `{"md":{"v":1,"r":[["t",[{},null]]]}}`,
	} {
		if d := templateDocument([]byte(x)); !d.Failed || len(d.Rows) != 0 {
			t.Errorf("invalid result treated as an empty template: %s", x)
		}
	}
	const empty = `{"md":{"v":1,"r":[]}}`
	for _, state := range []string{"ok", "unknown", "unavailable", "denied"} {
		d := document(Tile{Entity: "screen.text", State: state, X: json.RawMessage(empty)})
		if d.EmptyTemplate != (state == "ok") || d.Failed != (state != "ok") || d.Waiting || len(d.Rows) != 0 {
			t.Errorf("empty result in state %s: %+v", state, d)
		}
	}
	d := templateDocument([]byte(`{"md":{"v":1,"r":[["t",[[[0,"West"]],{},[[0,"5 W"]]]]]}}`))
	if len(d.Rows) != 1 || len(d.Rows[0].Cells) != 3 || len(d.Rows[0].Cells[1]) != 0 || d.Rows[0].Cells[2][0].Text != "5 W" {
		t.Error("a missing table cell shifted later values")
	}
	if d := templateDocument([]byte(`{}`)); !d.Waiting || d.Failed {
		t.Errorf("missing document was not pending")
	}
}
