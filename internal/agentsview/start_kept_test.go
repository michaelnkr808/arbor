package agentsview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *cutStart) newInWorktree(t *testing.T) AgentStartedMsg {
	t.Helper()
	c := AgentChoice{Target: startTarget{Id: r.alpha.ID, Name: r.alpha.Name, Dir: r.alpha.Path}, from: &agentPicker{}}
	if !r.k.IsClaudeCode() {
		c.startProgram = r.k.Program
	}
	cmd := r.s.startAgentInWorktree(&wherePlan{Choice: c, Name: "fresh", Base: "main"})
	if cmd == nil {
		t.Fatalf("no start: %q", r.h.notice)
	}
	return cmd().(AgentStartedMsg)
}

func TestAStartArborIsUnsureOfNeverTellsYouToRemoveItsWorktree(t *testing.T) {
	shortLateWait(t)
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		real, wait := r.s.desk.StartRecorded, r.s.desk.Timeout
		r.s.SetBranchOps(realFolders{r.g, r.seen}, func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
			if _, err := real(ctx, o); err != nil {
				return tmuxdesk.Started{}, err
			}
			r.s.desk.Timeout = 1
			return tmuxdesk.Started{}, errors.New("tmux did not answer in time")
		})
		msg := r.newInWorktree(t)
		if !tmuxdesk.StartUnsure(msg.Err) {
			t.Fatalf("err %v", msg.Err)
		}
		r.s.HandleAgentStarted(msg)
		if strings.Contains(r.h.notice, "remove") || !strings.Contains(r.h.notice, "fresh") {
			t.Errorf("notice %q", r.h.notice)
		}
		r.s.desk.Timeout = wait
		r.h.notice = ""
		r.heal(t)
		if !strings.Contains(r.h.notice, "fresh runs, though tmux had not said so in time") {
			t.Errorf("notice %q once Arbor knows", r.h.notice)
		}
	})
}

func TestALateStartThatDidNotRunSaysItsWorktreeIsKept(t *testing.T) {
	shortLateWait(t)
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		wait := r.s.desk.Timeout
		r.s.SetBranchOps(realFolders{r.g, r.seen}, func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
			if err := tmuxdesk.MarkIn(ctx).Take(o.Name, tmuxdesk.Report{}); err != nil {
				return tmuxdesk.Started{}, err
			}
			r.s.desk.Timeout = 1
			return tmuxdesk.Started{}, errors.New("tmux did not answer in time")
		})
		msg := r.newInWorktree(t)
		r.s.HandleAgentStarted(msg)
		r.s.desk.Timeout = wait
		if !tmuxdesk.StartUnsure(msg.Err) {
			t.Fatalf("known at once: %v", msg.Err)
		}
		r.heal(t)
		if !strings.HasPrefix(r.h.notice, "Not started: fresh") || !strings.Contains(r.h.notice, "arbor/fresh are kept: git worktree remove and git branch -D remove them") {
			t.Errorf("notice %q", r.h.notice)
		}
	})
}

func TestANewAgentsLineSaysWhyItsStartCantBeNoted(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		if err := os.MkdirAll(filepath.Join(r.h.ws.Home(), workspace.StartJournalFile), 0o700); err != nil {
			t.Fatal(err)
		}
		msg := r.s.startAgentWith(tmuxdesk.StartOptions{Program: r.k.Program, Name: "fresh", Dir: r.alpha.Path}, r.alpha.ID, "", false, "")().(AgentStartedMsg)
		if msg.Err == nil || !tmuxdesk.StartedNothing(msg.Err) {
			t.Fatalf("err %v", msg.Err)
		}
		if said := common.ClaudeErrorText(msg.Err); !strings.HasPrefix(said, workspace.StartJournalFile+" can't be written (") || !strings.HasSuffix(said, "so nothing was started") {
			t.Errorf("c says %q", said)
		}
	})
}

func (r *cutStart) owe(t *testing.T, session, text string) {
	t.Helper()
	note := workspace.StartNote{Token: strings.Repeat("cd", 16), Project: r.alpha.ID, Program: r.k.Program, Name: session, Session: session, Dir: r.alpha.Path, At: time.Now(), Taken: true, First: &workspace.StartFirst{Text: text}}
	if err := r.h.ws.PutStartNote(note); err != nil {
		t.Fatal(err)
	}
}

func (r *cutStart) owedIn(t *testing.T) (texts []string) {
	t.Helper()
	notes, err := r.h.ws.StartNotes()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range notes {
		if n.Taken && n.First != nil {
			texts = append(texts, n.Session+": "+n.First.Text)
		}
	}
	return texts
}

func TestRStartingAWorkerFreshKeepsTheTaskItNeverGot(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		if r.k.FirstPrompt != programs.PromptTyped {
			return
		}
		r.stopped(t, "keen")
		r.owe(t, "keen", "Your task: fix the flaky test")
		message := NewFirstMessage("You are Impl.")
		message.keeps = true
		if err := r.fresh(WithFirstMessage(context.Background(), message), "keen"); err != nil {
			t.Fatal(err)
		}
		message.Settle()
		if got := r.owedIn(t); len(got) != 1 || got[0] != "keen: Your task: fix the flaky test" {
			t.Errorf("owed %q", got)
		}
	})
}

func TestAnOwedFirstMessageGoesWithTheAgentToItsNewName(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		r.stopped(t, "keen")
		r.run("new-session", "-d", "-s", "keen", "sleep", "600")
		r.owe(t, "keen", owedText)
		st, err := r.again("keen")
		if err != nil || st.Name == "keen" {
			t.Fatalf("started %+v, err %v", st, err)
		}
		if got := r.owedIn(t); len(got) != 1 || got[0] != st.Name+": "+owedText {
			t.Errorf("owed %q, it runs as %s", got, st.Name)
		}
		r.heal(t)
		if held, _ := r.s.HeldOf(Row{AgentRow: r.row().AgentRow, Key: r.k.RowKey(st.Name), TmuxName: st.Name, ProjectID: r.alpha.ID}); !held {
			t.Error("r does not offer it on its new row")
		}
	})
}
