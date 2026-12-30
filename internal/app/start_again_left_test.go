package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAnotherAgentInTheShellLeftBehindKeepsItsRowWhenNoLookFallsInTheStart(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.pausedRecord()
		theirs := r.theirsInTheShellLeftBehind()
		shown := func() (keys []string, there bool) {
			for _, row := range r.rowsOfKeen() {
				keys = append(keys, row.Key+" "+row.State)
				there = there || row.Key == theirs
			}
			return keys, there
		}
		r.pollsPast("keen")
		if keys, there := shown(); !there {
			t.Fatalf("before the start: %q, want a row of %s", keys, theirs)
		}
		r.beforeTheAnswer(r.presses("w"), func() {})
		if run := r.agents(); len(run) != 2 {
			t.Fatalf("%d agents run, want theirs and the started one: %q", len(run), r.m.notice)
		}
		if keys, there := shown(); !there {
			t.Errorf("right after the answer: %q, want a row of %s", keys, theirs)
		}
		r.pollsPast("keen")
		if keys, there := shown(); !there || len(keys) != 2 {
			t.Errorf("after the next looks: %q, want the started agent and %s", keys, theirs)
		}
	})
}

func TestARestartedAgentHasOneRowInAWindowWhoseFirstLookBeganBefore(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.idleForARestart()
		second, _ := r.opensSecondWindow()
		var late tea.Msg
		r.inWindow(second, func() { late = r.looked() })
		r.startsAfter(r.restartAsked(), func() {})
		r.inWindow(second, func() {
			press(second, "j")
			if got, want := agentNamed(second.tree, "keen").Process.TmuxPID, agentNamed(onDisk(t, r.ws, r.a), "keen").Process.TmuxPID; got != want {
				t.Fatalf("the second window has process %d in the record, want %d", got, want)
			}
			second.Update(late)
			r.oneRowStands("once its first look lands")
			r.polls(3)
			r.oneOf("after its next looks")
		})
	})
}

func TestAResumeAfterALateLookHasOneRowOnceItAnswers(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.running()
		late := r.looked()
		r.pauses()
		r.m.Update(late)
		r.standsAlone("after the late look")
		r.startsAfter(r.presses("w"), func() {})
		r.oneRowStands("right after the answer")
		r.polls(3)
		r.oneOf("after the next looks")
	})
}

func TestAutopilotAndAProjectMessageSayAnAgentThatStartsAgainIsStillStarting(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.pausedRecord()
		says := func(when string) {
			t.Helper()
			want := common.Quoted("keen") + " is still starting; try again in a moment"
			if !r.k.Allows(programs.Drive) {
				want = common.Quoted("keen") + " can't be handed to autopilot: " + r.k.Rule(programs.Drive).Reason
			}
			asked := false
			for _, row := range r.m.agents.RestartRows() {
				if row.Name != "keen" {
					continue
				}
				asked = true
				if _, why := autopilotUsable(row, ""); why != want {
					t.Errorf("%s: autopilot says %q, want %q", when, why, want)
				}
			}
			if !asked {
				t.Errorf("%s: autopilot sees no row of keen", when)
			}
			r.m.notice = ""
			r.m.agents.BeginProjectReply(r.a.ID, r.a.Name, func(agentsview.Row) string { return "" })
			if !strings.HasSuffix(r.m.notice, "left out: keen (still starting)") {
				t.Errorf("%s: the message to the project says %q", when, r.m.notice)
			}
		}
		r.beforeTheAnswer(r.presses("w"), func() {
			r.polls(1)
			says("starting")
			r.asksIn(r.pane())
			says("asking")
		})
	})
}
