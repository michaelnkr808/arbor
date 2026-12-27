package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/machines"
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

func TestABoxForAnotherComputerWorksWholeWhileTheProjectIsHeld(t *testing.T) {
	for _, tc := range []struct {
		name, open string
		mode       remoteMode
		keys       []string
		act, text  string
		choice     int
	}{
		{"a reply", "r", remoteReply, []string{"x", "n", " ", "j", "r", "enter"}, machines.ActReply, "xn jr", 0},
		{"the choices", "A", remoteAnswer, []string{"2"}, machines.ActAnswer, "", 2},
		{"a start", "c", remoteStart, []string{"j", "k", "enter"}, machines.ActStart, "", 0},
		{"a close", "", remoteClose, []string{"y"}, machines.ActClose, "", 0},
	} {
		for _, last := range []string{"sent", "esc"} {
			t.Run(tc.name+" "+last, func(t *testing.T) {
				var m *Model
				if tc.open == "" {
					m, _ = remoteState(remoteNone, "j")(t)
					m.agents.SetCursorKey(alphaRow)
					row, _ := m.agents.CursorRow()
					m.remoteCloseAsk(row)
				} else {
					m, _ = remoteState(tc.mode, tc.open)(t)
				}
				if m.remote.mode != tc.mode || !m.waitBusy() {
					t.Fatalf("mode %v, waitBusy %v, notice %q", m.remote.mode, m.waitBusy(), m.notice)
				}
				var got machines.ActRequest
				stubAct(t, func(req machines.ActRequest) (machines.ActResult, error) {
					got = req
					return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "done"}, nil
				})
				holdProject(t, &projectEnv{ws: m.ws}, m.project)
				m.hold.elsewhere = true
				m.View()
				keys := tc.keys
				if last == "esc" {
					keys = []string{"esc"}
				}
				for _, k := range keys {
					feed(m, pressCmd(m, k))
					if strings.Contains(m.notice, "Another Arbor window") {
						t.Fatalf("%q was refused: %q", k, m.notice)
					}
				}
				if m.remote.open() {
					t.Errorf("still open, notice %q", m.notice)
				}
				if last == "esc" {
					if got.Act != "" {
						t.Errorf("Esc sent %+v", got)
					}
					return
				}
				if got.Act != tc.act || got.Text != tc.text || got.Choice != tc.choice {
					t.Errorf("sent %+v", got)
				}
			})
		}
	}
}

func TestTabOpensTheInboxWhileAnotherComputerIsAskedOverThePipeline(t *testing.T) {
	r := newRemoteNotifyScene(t)
	stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion}, nil
	})
	r.set(r.studio(machines.Connected, "needs you"))
	r.tick()
	feed(r.m, command(r.m, "pipeline"))
	r.m.View()
	diaChoose(t, r.m, alphaRow)
	pressCmd(r.m, "A")
	if !r.m.remote.busy || r.m.one.overlay != ovPipeline || !r.m.pipelineYields() {
		t.Fatalf("busy %v, overlay %q, notice %q", r.m.remote.busy, r.m.one.overlay.name(), r.m.notice)
	}
	pressCmd(r.m, "tab")
	if !r.m.holds(holdInbox) {
		t.Errorf("the inbox is not open: notice %q", r.m.notice)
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
