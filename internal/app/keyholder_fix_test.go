package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func remoteReplyHalfTyped(t *testing.T) *Model {
	t.Helper()
	m, is := remoteState(remoteReply, "r")(t)
	if !is() {
		t.Fatalf("no reply box: notice %q", m.notice)
	}
	pressK(m, "h", "a", "l", "f")
	return m
}

func TestAJumpDoesNotMoveTheListUnderAReplyToAnotherComputer(t *testing.T) {
	m := remoteReplyHalfTyped(t)
	if len(m.agents.NextUpRows()) == 0 {
		t.Fatal("nobody waits, so a jump has nowhere to go")
	}
	before, _ := m.agents.CursorRow()
	m.waitJump()
	if after, _ := m.agents.CursorRow(); after.Key != before.Key {
		t.Errorf("the jump moved the cursor from %s to %s", before.Key, after.Key)
	}
	if !m.remote.open() || m.remote.area().Value() != "half" {
		t.Errorf("box open %v with %q", m.remote.open(), m.remote.area().Value())
	}
}

func TestAReplyToAnotherComputerTakesNoLettersWhileTheProjectIsHeld(t *testing.T) {
	m := remoteReplyHalfTyped(t)
	holdProject(t, &projectEnv{ws: m.ws}, m.project)
	pressK(m, "x", "n", "j")
	if got := m.remote.area().Value(); got != "half" {
		t.Errorf("some of the letters got in: %q", got)
	}
	pressK(m, "esc")
	if m.remote.open() {
		t.Error("Esc did not close the box")
	}
}

func TestEscClosesWhatIsOpenBeforeItCancelsAClose(t *testing.T) {
	for _, name := range []string{"the choices of A", "a review's findings", "a box picked up on the pipeline"} {
		t.Run(name, func(t *testing.T) {
			for _, s := range otherKeyStates {
				if s.name != name {
					continue
				}
				m, is := s.open(t)
				m.closing = closeState{phase: closeWaiting, key: "claude:other", name: "other", projectID: m.project.ID}
				m.View()
				m.Update(keyMsg("esc"))
				if m.closing.phase != closeWaiting || is() {
					t.Errorf("after Esc: close phase %v, still open %v, notice %q", m.closing.phase, is(), m.notice)
				}
				return
			}
			t.Fatal("no such state")
		})
	}
}

func TestRInAListLeavesTheListItsKeys(t *testing.T) {
	sc := oneScene(t, 120, 40)
	sc.pointAgents(t, "far agent", func(r agentsview.Row) bool { return r.Name == "far-one" })
	press(sc.m, "m")
	sc.m.letterHold = true
	sc.m.Update(keyMsg("r"))
	if !sc.m.agents.FilingOpen() || sc.m.replyHeld.on {
		t.Errorf("list open %v, keys dropped %v, notice %q", sc.m.agents.FilingOpen(), sc.m.replyHeld.on, sc.m.notice)
	}
}
