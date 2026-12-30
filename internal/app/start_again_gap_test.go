package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func (r *cutRig) idleForARestart() {
	r.t.Helper()
	r.running()
	r.showsOpenCodesEmptyBox()
}

func (r *cutRig) looksWithoutTmux(desk *tmuxdesk.Desk) {
	r.t.Helper()
	fails := filepath.Join(r.t.TempDir(), "tmux")
	if err := os.WriteFile(fails, []byte("#!/bin/sh\necho 'tmux does not answer' >&2\nexit 1\n"), 0o755); err != nil {
		r.t.Fatal(err)
	}
	was := desk.TmuxBin
	desk.TmuxBin = fails
	defer func() { desk.TmuxBin = was }()
	r.polls(1)
	if !r.m.agents.Inner().PanesUnread {
		r.t.Fatal("the look read tmux")
	}
}

func (r *cutRig) inWindow(m *Model, do func()) {
	was := r.m
	r.m = m
	defer func() { r.m = was }()
	do()
}

func (r *cutRig) opensSecondWindow() (*Model, *tmuxdesk.Desk) {
	r.t.Helper()
	m := openModel(r.t, r.ws, r.a, r.userHome)
	m.EnableClaude(r.client())
	m.agents.Inner().PollEvery = time.Millisecond
	desk := tmuxdesk.New()
	desk.Socket, desk.Getenv = r.socket, r.desk.Getenv
	m.EnableDesk(desk)
	canStart(m)
	oneOnAt(m, 120, 40)
	m.showViewRaw(common.ViewAgents)
	return m, desk
}

func TestARestartedAgentKeepsOneRowWhileTmuxDoesNotAnswer(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.idleForARestart()
		r.startsAfter(r.restartAsked(), func() {})
		r.oneRowStands("right after the answer")
		r.looksWithoutTmux(r.desk)
		r.oneRowStands("after a look that could not read tmux")
		r.polls(3)
		r.oneOf("after tmux answers again")
	})
}

func TestARestartedAgentKeepsOneRowInASecondWindow(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.idleForARestart()
		second, desk := r.opensSecondWindow()
		r.inWindow(second, func() {
			r.polls(3)
			r.oneRowStands("before the start")
		})
		r.startsAfter(r.restartAsked(), func() {})
		r.inWindow(second, func() {
			press(second, "j")
			if got, want := agentNamed(second.tree, "keen").Process.TmuxPID, agentNamed(onDisk(t, r.ws, r.a), "keen").Process.TmuxPID; got != want {
				t.Fatalf("the second window has process %d in the record, want %d", got, want)
			}
			r.oneRowStands("once it has read the new record")
			r.looksWithoutTmux(desk)
			r.oneRowStands("after a look that could not read tmux")
			r.polls(3)
			r.oneOf("after its next looks")
		})
	})
}

func TestKeysRightAfterAStartAnswersSayItIsStillStarting(t *testing.T) {
	realProcesses(t)
	wAndRestart(t, func(t *testing.T, r *cutRig, sawNothing tea.Msg, start func() tea.Cmd) {
		r.startsAfter(start(), func() { r.m.Update(sawNothing) })
		if r.k.RecordShowsStart() != r.rowsOfKeen()[0].StartsAgain {
			t.Fatalf("the record's row stands: %v, and the programs table says %v", r.rowsOfKeen()[0].StartsAgain, r.k.RecordShowsStart())
		}
		for _, key := range []string{"w", "P", "b", "u", "D", "m"} {
			r.pointed()
			r.m.notice = ""
			press(r.m, key)
			if want := agentsview.StartingWords("keen", key, false); r.k.RecordShowsStart() && r.m.notice != want {
				t.Errorf("%s says %q, want %q", key, r.m.notice, want)
			}
			if strings.Contains(r.m.notice, "has no record of that agent") {
				t.Errorf("%s says %q", key, r.m.notice)
			}
			if !r.k.RecordShowsStart() {
				press(r.m, "esc")
				continue
			}
			if r.m.tv.ConfirmOpen() || strings.Contains(oneScreenText(r.m), "y/n") {
				t.Errorf("%s asks something about an agent no look has seen", key)
			}
		}
		r.polls(3)
		r.oneOf("after the keys")
	})
}
