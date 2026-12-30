package app

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func (r *cutRig) rowsOfKeen() []agentsview.Row {
	var out []agentsview.Row
	for _, row := range r.m.agents.AgentRows() {
		if !row.Header && !row.Head && strings.HasPrefix(row.Name, "keen") {
			out = append(out, row)
		}
	}
	return out
}

func (r *cutRig) standsAlone(when string) {
	r.t.Helper()
	rows := r.rowsOfKeen()
	if len(rows) == 1 && rows[0].NodeID != "" {
		return
	}
	var said []string
	for _, row := range rows {
		said = append(said, row.Key+" "+row.State)
	}
	r.t.Errorf("%s: the list shows %q, want the record's row alone", when, said)
}

func (r *cutRig) beforeTheAnswer(cmd tea.Cmd, look func()) {
	r.t.Helper()
	looked := false
	for queue, steps := []tea.Cmd{cmd}, 0; len(queue) > 0 && steps < 50; steps++ {
		next := queue[0]
		queue = queue[1:]
		for _, msg := range messages(next) {
			answer := strings.HasPrefix(fmt.Sprintf("%T", msg), "agentops.")
			if answer && len(r.agents()) > 0 {
				look()
				looked = true
			}
			_, then := r.m.Update(msg)
			if answer {
				queue = append(queue, then)
			}
		}
	}
	if !looked {
		r.t.Fatalf("nothing was started: %q", r.m.notice)
	}
}

func (r *cutRig) pausedRecord() {
	r.t.Helper()
	if err := os.RemoveAll(r.dir); err != nil {
		r.t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "first"},
		{"worktree", "add", "-q", "-b", "arbor/keen", r.dir},
	} {
		if out, err := exec.Command("git", append([]string{"-C", r.a.Path}, args...)...).CombinedOutput(); err != nil {
			r.t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if !r.k.IsOpenCode() {
		if err := os.RemoveAll(filepath.Join(r.userHome, ".codex", "sessions")); err != nil {
			r.t.Fatal(err)
		}
		r.conv = ownConversation()
		n := agentNamed(r.m.tree, "keen")
		n.ResumeID, n.GivenID = r.conv, r.conv
		r.keepConversation()
	}
	r.recordOf(skipRecord{})
}

func ownConversation() string {
	return fmt.Sprintf("0199aaaa-0000-4000-8000-%012d", rand.Int63n(1e12))
}

func (r *cutRig) running() {
	r.t.Helper()
	r.pausedRecord()
	r.pressesW()
	r.polls(3)
	r.oneOf("w")
	r.showsIdle()
}

func (r *cutRig) presses(key string) tea.Cmd {
	r.t.Helper()
	r.pointed()
	return pressCmd(r.m, key)
}

func TestAnAgentStartedAgainHasOneRowBeforeItsStartAnswers(t *testing.T) {
	realProcesses(t)
	ways := []struct {
		name  string
		start func(r *cutRig) tea.Cmd
	}{
		{"w", func(r *cutRig) tea.Cmd {
			r.pausedRecord()
			return r.presses("w")
		}},
		{"restart", func(r *cutRig) tea.Cmd {
			r.running()
			colon(r.m, "restart keen")
			if !r.m.tv.ConfirmOpen() {
				r.t.Fatalf(":restart asked nothing: %q", r.m.notice)
			}
			return pressCmd(r.m, "y")
		}},
		{"R", func(r *cutRig) tea.Cmd {
			r.running()
			r.tmux("kill-session", "-t", "=keen")
			time.Sleep(300 * time.Millisecond)
			r.reopen()
			r.polls(4)
			r.asksToRestore("R")
			r.m.View()
			return pressCmd(r.m, "y")
		}},
		{"w right after a pause", func(r *cutRig) tea.Cmd {
			r.running()
			r.pauses()
			r.standsAlone("right after the pause")
			return r.presses("w")
		}},
	}
	for _, way := range ways {
		t.Run(way.name, func(t *testing.T) {
			eachCutProgram(t, func(t *testing.T, r *cutRig) {
				r.beforeTheAnswer(way.start(r), func() {
					r.standsAlone("before the first poll")
					r.polls(1)
					r.standsAlone("after a poll")
					if rows := r.rowsOfKeen(); rows[0].State != "starting" {
						t.Errorf("the row says %q while the agent starts", rows[0].State)
					}
				})
				r.polls(3)
				r.oneOf("after the answer")
			})
		})
	}
}

func (r *cutRig) pauses() {
	r.t.Helper()
	r.presses("w")
	if !strings.Contains(r.m.notice, "Pause keen?") {
		r.t.Fatalf("w asked nothing: %q", r.m.notice)
	}
	for _, msg := range messages(pressCmd(r.m, "y")) {
		r.m.Update(msg)
	}
	if n := agentNamed(r.m.tree, "keen"); !n.Paused {
		r.t.Fatalf("not paused: %q", r.m.notice)
	}
}

func TestAResumeRightAfterAPauseHasOneRowUntilTheProgramListsIt(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.running()
		r.pauses()
		r.beforeTheAnswer(r.presses("w"), func() {
			r.listing(fakeSession{ID: "c0000009", Name: "other", Cwd: t.TempDir(), Status: "idle", SessionID: ownConversation()})
			for range 2 {
				r.m.agents.Inner().Polling = false
				r.poll(t)
				r.standsAlone("started and not listed yet")
			}
		})
	})
}

func TestAnotherAgentOfTheSameNameKeepsItsRowWhileOneStartsAgain(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.pausedRecord()
		theirs := []string{r.k.Process()}
		if r.k.IsClaudeCode() {
			theirs = append(theirs, "--session-id", ownConversation())
		}
		r.tmux(append([]string{"new-session", "-d", "-s", "keen", "-c", r.a.Path}, theirs...)...)
		var run, rows []string
		theirsShown := false
		r.beforeTheAnswer(r.presses("w"), func() {
			r.polls(2)
			run = r.agents()
			for _, row := range r.rowsOfKeen() {
				rows = append(rows, row.TmuxName+"/"+row.State)
				theirsShown = theirsShown || row.NodeID == "" && row.TmuxName == "keen"
			}
		})
		if len(run) != 2 || len(rows) != 2 || !theirsShown {
			t.Errorf("%d agents run, rows %q; want the record's row and the other agent's; notice %q", len(run), rows, r.m.notice)
		}
	})
}
