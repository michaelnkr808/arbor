package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func unsentBatch(m *Model, project string, specs ...[3]string) {
	p := m.project.ID
	var items []*closeItem
	for _, s := range specs {
		it := fakeItem(p, s[0], false, closeNone)
		switch s[1] {
		case "closed":
			it.closed, it.done = true, true
		case "flag":
			it.run, it.done, it.boxText, it.result = &closeState{}, true, true, s[2]
		default:
			it.run, it.done, it.result = &closeState{}, true, s[2]
		}
		items = append(items, it)
	}
	m.closeAll = &closeBatch{projectID: p, project: project, items: items}
}

func TestProjectCloseNamesUnsentTextInTheLastNotice(t *testing.T) {
	why := "Not closed: Arbor typed nothing into lead (" + tmuxdesk.ErrBoxNotEmpty.Error() + "); try again when it is idle with an empty box"
	for name, spec := range map[string][3]string{
		"reason text":  {"lead", "text", why},
		"recorded err": {"lead", "flag", "Not closed: lead's close stopped, " + strings.Repeat("long reason ", 6)},
	} {
		m := newCloseEnv(t).m
		unsentBatch(m, "arbor", [3]string{"dev", "closed"}, [3]string{"qa", "closed"}, spec)
		m.closeAllFinish()
		want := "Closed 2 of 3 agents of arbor; not closed: lead (unsent text in its box)"
		if m.notice != want {
			t.Errorf("%s: notice %q, want %q", name, m.notice, want)
		}
		if log := closeLogText(m); !strings.Contains(log, "not closed: lead (") {
			t.Errorf("%s: log %q", name, log)
		}
	}
}

func TestProjectCloseKeepsTheLogHintForAnotherHiddenReason(t *testing.T) {
	m := newCloseEnv(t).m
	unsentBatch(m, "a",
		[3]string{"lead", "flag", "Not closed: x"},
		[3]string{"b", "text", "Not closed: b is being closed in another window (it clears by 14:05 if that window is gone)"},
		[3]string{"c", "text", "Not closed: c is being closed in another window (it clears by 14:05 if that window is gone)"})
	m.closeAllFinish()
	if want := closeAllShort("Closed 0 of 3 agents of a", []string{"lead", "b", "c"}, nil, nil); m.notice != want {
		t.Errorf("too long for the tags: notice %q, want today's %q", m.notice, want)
	}
	head := "Closed 0 of 2 of a"
	got := closeAllShortWhy(head, []string{"b", "c"}, []bool{false, true}, nil, nil)
	if want := head + "; not closed: c (unsent text in its box); b (why: the log)"; got != want {
		t.Errorf("mixed %q, want %q", got, want)
	}
	if strings.Contains(got, "b, c (unsent") {
		t.Errorf("mixed pair reads as both unsent: %q", got)
	}
	got = closeAllShortWhy("Closed 0 of 3 of a", []string{"b", "c", "d"}, []bool{false, true, false}, nil, nil)
	if want := "Closed 0 of 3 of a; not closed: c (unsent text in its box); b, d (why: the log)"; got != want {
		t.Errorf("mixed three %q, want %q", got, want)
	}
	if got := closeAllShortWhy("Closed 0 of 2 agents of arbor", []string{"b", "c"}, []bool{false, true}, nil, nil); got != closeAllShort("Closed 0 of 2 agents of arbor", []string{"b", "c"}, nil, nil) {
		t.Errorf("mixed too long %q", got)
	}
	if got := closeAllShortWhy("Closed 0 of 1 agents of a", []string{"b"}, []bool{false}, nil, nil); got != "Closed 0 of 1 agents of a; not closed: b (why: the log)" {
		t.Errorf("no unsent %q", got)
	}
}

func TestProjectCloseKeepsTheLogHintWhenUnsentNamesAreCut(t *testing.T) {
	got := closeAllShortWhy("Closed 0 of 3", []string{"x", "y", "z"}, []bool{true, true, true}, nil, nil)
	if want := "Closed 0 of 3; not closed: x (unsent text in its box) and 2 more (why: the log)"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestProjectCloseUnsentTagFallsBackWhenTooLong(t *testing.T) {
	name := strings.Repeat("n", 40)
	got := closeAllShortWhy("Closed 0 of 1 agents of arbor", []string{name}, []bool{true}, nil, nil)
	want := closeAllShort("Closed 0 of 1 agents of arbor", []string{name}, nil, nil)
	if got != want || strings.Contains(got, "unsent") {
		t.Errorf("got %q, want %q", got, want)
	}
	if s := closeAllShort("Closed 1 of 2 agents of pa", []string{"a"}, nil, nil); s != "Closed 1 of 2 agents of pa; not closed: a (why: the log)" {
		t.Errorf("plain %q", s)
	}
}
