package agentsview

import "testing"

func answeredRun(names ...string) []allAnswered {
	var out []allAnswered
	for _, n := range names {
		out = append(out, allAnswered{Session: n, Name: n, Label: "1 Yes"})
	}
	return out
}

func TestAllDoneNoticeNamesWhoAndWhat(t *testing.T) {
	cases := []struct {
		name string
		msg  AnswerAllDoneMsg
		want string
	}{
		{"one answered", AnswerAllDoneMsg{total: 1, answered: answeredRun("s2")}, "Answered 1 of 1 (s2): 1 Yes"},
		{"several answered", AnswerAllDoneMsg{total: 3, answered: answeredRun("s2", "s4", "s5")}, "Answered 3 of 3 (s2, s4, s5): 1 Yes"},
		{"more than three", AnswerAllDoneMsg{total: 5, answered: answeredRun("s1", "s2", "s3", "s4", "s5")}, "Answered 5 of 5 (s1, s2, s3 and 2 more): 1 Yes"},
		{"some skipped", AnswerAllDoneMsg{total: 3, answered: answeredRun("s2", "s4"), skipped: []allSkip{{"s3", "its screen changed"}}}, "Answered 2 of 3 (s2, s4): 1 Yes; skipped: s3 (its screen changed)"},
		{"none answered", AnswerAllDoneMsg{total: 1, skipped: []allSkip{{"s3", "it is open beside Arbor"}}}, "Answered 0 of 1; skipped: s3 (it is open beside Arbor)"},
		{"empty label", AnswerAllDoneMsg{total: 1, answered: []allAnswered{{Session: "s2", Name: "s2"}}}, "Answered 1 of 1 (s2)"},
	}
	for _, c := range cases {
		if got := allDoneNotice(c.msg); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAnswerAllDoneShowsTheNamedNotice(t *testing.T) {
	r := newAnswerRig(t, choiceScreen)
	r.s.handleAnswerAllDone(AnswerAllDoneMsg{total: 2, answered: answeredRun("s2"), skipped: []allSkip{{"s3", "its screen changed"}}})
	if want := "Answered 1 of 2 (s2): 1 Yes; skipped: s3 (its screen changed)"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
}
