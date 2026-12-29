package tessera

import (
	"strings"
	"testing"
	"time"
)

func TestTesseraSelectExactChoices(t *testing.T) {
	got := calls(t)
	now := time.Now()
	s := screenOf(t, [5]string{"select.source", "x", `{"options":["x","X","a","a ","y","y","{{ var }}","abc:def"]}`, `{"controls":"stepper"}`, `{"ol":["Equal","Equal","a","a ","y1","y2","Bad","Next"]}`})
	p := s.View(now).Pages[0].Tiles[0]
	if len(p.Choices) != 5 || p.Selected != "x" || p.Value != p.Choices[0].Label || p.Choices[0].Label == p.Choices[1].Label || p.Choices[2].Label == p.Choices[3].Label || p.Choices[3].Value != "a " {
		t.Fatalf("ambiguous picker %+v", p.Choices)
	}
	for _, v := range []string{"x", "Equal", "y", "{{ var }}", "bad", "a "} {
		s.Control(0, p.Entity, "choice:"+v, now)
	}
	if c := got(); len(c) != 1 || c[0].Data["option"] != "a " || len(c[0].Templates) != 0 {
		t.Error("sent an ambiguous, active or nonliteral option")
	}
	nowPicked := s.View(now).Pages[0].Tiles[0]
	if nowPicked.Selected != "a " || nowPicked.Value != p.Choices[3].Label {
		t.Error("optimistic tick did not follow exact item")
	}
	if items := selectChoices([]any{strings.Repeat("x", 48), strings.Repeat("x", 45), strings.Repeat("x", 44)}, nil); len(items) != 1 || len(items[0].Value) != 44 {
		t.Error("a sender-truncated option was offered")
	}
}
