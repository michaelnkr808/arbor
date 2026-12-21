package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestNotesHeldForAWorkingAgentSayTheKeysAreStillInTheDiff(t *testing.T) {
	s, h, _, _ := newState(t)
	n := &s.agents.Notes
	n.Focus, n.FocusOwner = true, "owner-1"
	n.sending = &notesSending{Owner: "owner-1", IDs: map[int]bool{}, Held: true, HeldKey: "k1", Text: "the notes"}
	if _, ok := s.notesHeldResult(heldMsg{kind: heldSaved, key: "k1", text: "the notes", name: "ag1", agent: "ag1"}); !ok {
		t.Fatal("the held result was not taken as the notes'")
	}
	if got := h.Notice(); !strings.Contains(got, "is at rest") || !strings.Contains(got, "keys still in the diff") {
		t.Errorf("notice = %q", got)
	}
}

func TestNotesHeldAfterTheKeysLeftTheDiffDoNotSayTheyAreThere(t *testing.T) {
	s, h, _, _ := newState(t)
	n := &s.agents.Notes
	n.sending = &notesSending{Owner: "owner-1", IDs: map[int]bool{}, Held: true, HeldKey: "k1", Text: "the notes"}
	if _, ok := s.notesHeldResult(heldMsg{kind: heldSaved, key: "k1", text: "the notes", name: "ag1", agent: "ag1"}); !ok {
		t.Fatal("the held result was not taken as the notes'")
	}
	if got := h.Notice(); strings.Contains(got, "keys still in the diff") {
		t.Errorf("notice = %q", got)
	}
}

func heldNotesLine(t *testing.T, set func(n *notesState)) string {
	t.Helper()
	s, h, _, _ := newState(t)
	n := &s.agents.Notes
	n.Focus, n.FocusOwner, n.Anchor = true, "owner-1", -1
	n.All = map[string]*agentNotes{"owner-1": {Notes: []*diffNote{{ID: 1}, {ID: 2}}}}
	set(n)
	n.sending = &notesSending{Owner: "owner-1", IDs: map[int]bool{1: true, 2: true}, Held: true, HeldKey: "k1", Text: "the notes", Who: answerTarget{Name: "build-helper-2"}}
	if _, ok := s.notesHeldResult(heldMsg{kind: heldSaved, key: "k1", text: "the notes", name: "build-helper-2", agent: "build-helper-2"}); !ok {
		t.Fatal("the held result was not taken as the notes'")
	}
	return h.Notice()
}

func TestHeldNotesLineSaysNothingOfTheKeysWhileTheNoteBoxOrTheDropQuestionIsOpen(t *testing.T) {
	for name, set := range map[string]func(n *notesState){
		"note box":      func(n *notesState) { n.Box.Open = true },
		"drop question": func(n *notesState) { n.askDrop = true },
	} {
		if got := heldNotesLine(t, set); strings.Contains(got, "keys still in the diff") {
			t.Errorf("%s: line = %q", name, got)
		}
	}
}

func TestHeldNotesLineWithARangeStartedStillSaysTabGivesTheKeysBack(t *testing.T) {
	got := heldNotesLine(t, func(n *notesState) { n.Anchor = 3 })
	if !strings.Contains(got, "keys still in the diff (Tab: back to the list)") {
		t.Errorf("line = %q", got)
	}
}

func TestHeldNotesLineFitsTwoRowsAt80Columns(t *testing.T) {
	got := heldNotesLine(t, func(n *notesState) {})
	rows := ui.WrapNote(got, 80, 3)
	if len(rows) > 2 || strings.Contains(strings.Join(rows, " "), "…") {
		t.Errorf("rows at 80 columns: %q", rows)
	}
	t.Log(strings.Join(rows, " / "))
}
