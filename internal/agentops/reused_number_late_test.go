package agentops

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func eachPausedProgram(t *testing.T, test func(t *testing.T, k programs.Kind, r *foldRig)) {
	wasCodex, wasAgy, wasMuse := codexStanding, agyStanding, museRefusal
	t.Cleanup(func() { codexStanding, agyStanding, museRefusal = wasCodex, wasAgy, wasMuse })
	codexStanding = func(string, string, time.Time, []string) codexcli.Standing { return codexcli.Alone }
	agyStanding = func(string, string) codexcli.Standing { return codexcli.Alone }
	museRefusal = func(string, string, int) string { return "" }
	for _, k := range programs.All() {
		if !k.Allows(programs.Pause) {
			continue
		}
		t.Run(k.ID, func(t *testing.T) {
			r := newFoldRig(t, true)
			r.paused(t)
			r.child.AgentRuntime, r.child.ResumeID = k.Runtime, "conv-a"
			if k.Learns(programs.ConversationNamed) {
				r.child.ResumeID, _ = tmuxdesk.NewNamedSessionID(k)
			}
			r.h.cursor = r.child.ID
			test(t, k, r)
		})
	}
}

func lateResume(t *testing.T, r *foldRig, during func()) (resumeDoneMsg, *Answer) {
	t.Helper()
	r.h.duringStart = during
	var msg resumeDoneMsg
	a := r.st.Answering(func() {
		cmd := r.st.PauseOrResume()
		if cmd == nil {
			t.Fatalf("no start: %q", r.h.notice)
		}
		msg = cmd().(resumeDoneMsg)
	})
	return msg, a
}

func moveNumber(t *testing.T, h *fakeHost, id, runtime string) (moved, other, was *tree.Node) {
	t.Helper()
	record := *h.tree.Get(id)
	other, was = giveNumberAway(t, h, id, runtime)
	moved, err := h.tree.AddAgentNode(record.ParentID, record.Title, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	number := moved.ID
	*moved = record
	moved.ID = number
	return moved, other, was
}

func said(h *fakeHost) string { return h.notice + "\n" + strings.Join(h.events, "\n") }

func TestALateResumeLeavesAPausedNewcomerWithNoConversation(t *testing.T) {
	eachPausedProgram(t, func(t *testing.T, k programs.Kind, r *foldRig) {
		id, name := r.child.ID, agentName(r.child)
		var other, was *tree.Node
		msg, _ := lateResume(t, r, func() {
			other, was = giveNumberAway(t, r.h, id, k.Runtime)
			other.Paused, was.Paused = true, true
		})
		r.st.handleResumeDone(msg)
		untouched(t, r.h, other, was, name)
	})
}

func TestALateResumeFollowsItsRecordToAnotherNumber(t *testing.T) {
	eachPausedProgram(t, func(t *testing.T, k programs.Kind, r *foldRig) {
		id := r.child.ID
		var moved, other, was *tree.Node
		msg, a := lateResume(t, r, func() { moved, other, was = moveNumber(t, r.h, id, k.Runtime) })
		r.st.handleResumeDone(msg)
		if moved.Paused || moved.Process.TmuxPane != "%77" || a.Outcome().Kind != CameBack || strings.Contains(r.h.notice, "removed") {
			t.Errorf("the moved record: paused %v pane %q, outcome %+v, notice %q", moved.Paused, moved.Process.TmuxPane, a.Outcome(), r.h.notice)
		}
		if !reflect.DeepEqual(other, was) {
			t.Errorf("the newcomer changed: %+v", *other)
		}
	})
}

func TestALateStoppedAdoptedResumeFollowsItsRecordToAnotherNumber(t *testing.T) {
	st, h, n := adopted(t)
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	h.ws = newWorkspace(t)
	var moved, other, was *tree.Node
	h.duringStart = func() { moved, other, was = moveNumber(t, h, n.ID, tree.RuntimeClaude) }
	drain(t, st, st.PauseOrResume())
	if moved.Paused || moved.Process.TmuxPane != "%77" || strings.Contains(h.notice, "removed") {
		t.Errorf("the moved record: paused %v pane %q, notice %q", moved.Paused, moved.Process.TmuxPane, h.notice)
	}
	if !reflect.DeepEqual(other, was) {
		t.Errorf("the newcomer changed: %+v", *other)
	}
}

func TestALateResumeWhosePaneAReloadClosedStillTellsTheOutcome(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "back", true: "failed"}[fail], func(t *testing.T) {
			eachPausedProgram(t, func(t *testing.T, k programs.Kind, r *foldRig) {
				id, name := r.child.ID, agentName(r.child)
				if fail {
					r.h.resumeErr = tmuxdesk.NothingStarted(errors.New("tmux wasn't found"))
				}
				var other, was *tree.Node
				msg, a := lateResume(t, r, func() {
					other, was = giveNumberAway(t, r.h, id, k.Runtime)
					r.st.ForgetNodes(map[string]bool{id: true})
				})
				r.st.handleResumeDone(msg)
				untouched(t, r.h, other, was, name)
				want := CameBack
				if fail {
					want = NotBack
				}
				if a.Outcome().Kind != want || !strings.Contains(said(r.h), name) || !strings.Contains(strings.Join(r.h.events, "\n"), "record was removed") {
					t.Errorf("outcome %+v, log %q", a.Outcome(), r.h.events)
				}
			})
		})
	}
}

func TestAFailedLateResumeWithNoRecordDoesNotContradictItself(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"nothing started":  {tmuxdesk.NothingStarted(errors.New("tmux wasn't found")), "tmux wasn't found"},
		"may have started": {errors.New("tmux failed"), "may have started"},
		"confirmed late":   {tmuxdesk.LateStart(errors.New("timed out"), "add-b"), "it runs, in tmux session add-b"},
		"not known":        {tmuxdesk.LateStart(errors.New("timed out"), ""), "can't tell whether it started"},
	} {
		t.Run(name, func(t *testing.T) {
			eachPausedProgram(t, func(t *testing.T, k programs.Kind, r *foldRig) {
				id := r.child.ID
				r.h.resumeErr = c.err
				msg, _ := lateResume(t, r, func() { giveNumberAway(t, r.h, id, k.Runtime) })
				r.st.handleResumeDone(msg)
				all := said(r.h)
				for _, bad := range []string{"stays paused", "row follows it", "was not resumed"} {
					if strings.Contains(all, bad) {
						t.Errorf("says %q: %q", bad, all)
					}
				}
				for _, line := range []string{r.h.notice, r.h.events[len(r.h.events)-1]} {
					if !strings.Contains(line, c.want) || !strings.Contains(line, "record was removed") {
						t.Errorf("line %q, want %q and the removed record", line, c.want)
					}
				}
			})
		})
	}
}

func TestAResumeWithNoRecordIsNotCalledUnsure(t *testing.T) {
	eachPausedProgram(t, func(t *testing.T, k programs.Kind, r *foldRig) {
		id := r.child.ID
		msg, a := lateResume(t, r, func() { giveNumberAway(t, r.h, id, k.Runtime) })
		r.st.handleResumeDone(msg)
		if a.Outcome().Kind != CameBack {
			t.Errorf("outcome %+v", a.Outcome())
		}
	})
}

func TestALateResumeLeavesTheNewcomersOwnPaneAndName(t *testing.T) {
	eachPausedProgram(t, func(t *testing.T, k programs.Kind, r *foldRig) {
		id, name := r.child.ID, agentName(r.child)
		var theirs *agentFold
		msg, _ := lateResume(t, r, func() {
			giveNumberAway(t, r.h, id, k.Runtime)
			theirs = &agentFold{Mode: modeResume, Phase: foldWorking, Plan: foldPlan{Project: r.h.Project().ID, ChildID: id, ChildName: "newcomer"}}
			r.st.fold = theirs
		})
		token, err := tmuxdesk.NewAttemptToken()
		if err != nil {
			t.Fatal(err)
		}
		msg.Attempt = tmuxdesk.NewAttempt(token, func(string) error { return errors.New("disk full") })
		msg.Attempt.Take("add-b")
		r.st.handleResumeDone(msg)
		if r.st.fold != theirs {
			t.Error("the newcomer's pane was closed")
		}
		if all := said(r.h); strings.Contains(all, "newcomer") || !strings.Contains(r.h.notice, name) || !strings.Contains(strings.Join(r.h.events, "\n"), "not noted on disk") {
			t.Errorf("said %q", all)
		}
	})
}
