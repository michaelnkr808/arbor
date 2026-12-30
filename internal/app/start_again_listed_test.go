package app

import (
	"cmp"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *cutRig) savedProject() agentsview.ProjectTree {
	r.t.Helper()
	return agentsview.ProjectTree{ID: r.a.ID, Name: r.a.Name, Tree: onDisk(r.t, r.ws, r.a)}
}

func (r *cutRig) commandReads(command string) *agentsview.Headless {
	r.t.Helper()
	return r.commandReadsAfter(command, func() {})
}

func (r *cutRig) commandReadsAfter(command string, before func()) *agentsview.Headless {
	r.t.Helper()
	desk := tmuxdesk.New()
	desk.Socket, desk.Getenv = r.socket, r.desk.Getenv
	saved := r.savedProject()
	c := agentsview.HeadlessConfig{Project: r.a, Tree: saved.Tree, UserHome: r.userHome, PollEvery: time.Second, Claude: r.client(), Desk: desk,
		ReadTrees: func() []agentsview.ProjectTree {
			before()
			return []agentsview.ProjectTree{r.savedProject()}
		}}
	if command == "list" {
		c.Trees = []agentsview.ProjectTree{saved}
	}
	h := agentsview.NewHeadless(workspace.Open(r.ws.Home()), c)
	r.t.Cleanup(h.Close)
	return h
}

func (r *cutRig) filesOfHome() map[string]string {
	r.t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(r.ws.Home(), func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		out[path] = string(data)
		return err
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *cutRig) commandSays(when string, h *agentsview.Headless, state string) (identity string) {
	r.t.Helper()
	was := r.filesOfHome()
	for range 2 {
		if !h.Poll() {
			r.t.Fatalf("%s: it did not look", when)
		}
	}
	var said []string
	for _, row := range h.Rows() {
		a, ok := row.ListAgent()
		if !ok {
			continue
		}
		said, identity = append(said, a.Name+" "+a.State), cmp.Or(row.Ident, row.Key)
		if want := a.State == agentsview.ListNeedsYou; a.NeedsYou != want || row.Warn != want {
			r.t.Errorf("%s: %s is %q, needs you %v, warns %v", when, a.Name, a.State, a.NeedsYou, row.Warn)
		}
	}
	if len(said) != 1 || said[0] != "keen "+state {
		r.t.Errorf("%s: it says %q, want keen once, %q", when, said, state)
	}
	if now := r.filesOfHome(); !maps.Equal(was, now) {
		r.t.Errorf("%s: it changed Arbor's home", when)
	}
	return identity
}

func TestListAndReportSayAnAgentThatStartsAgainOnce(t *testing.T) {
	realProcesses(t)
	wAndRestart(t, func(t *testing.T, r *cutRig, _ tea.Msg, start func() tea.Cmd) {
		r.startsAfter(start(), func() {
			r.polls(1)
			r.listClaude()
			for _, command := range []string{"list", "report"} {
				r.commandSays(command+" while it starts", r.commandReads(command), agentsview.ListStarting)
			}
			r.asksIn(r.pane())
			for _, command := range []string{"list", "report"} {
				r.commandSays(command+" while it asks", r.commandReads(command), agentsview.ListNeedsYou)
			}
		})
	})
}

func TestAReportThatRunsOnSaysAnAgentThatStartsAgainOnce(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.pausedRecord()
		r.polls(1)
		report, list := r.commandReads("report"), r.commandReads("list")
		r.commandSays("report before the start", report, agentsview.ListPaused)
		r.commandSays("list before the start", list, agentsview.ListPaused)
		asking := ""
		r.startsAfter(r.presses("w"), func() {
			r.polls(1)
			r.listClaude()
			r.commandSays("report while it starts", report, agentsview.ListStarting)
			r.commandSays("list while it starts", list, agentsview.ListStarting)
			r.asksIn(r.pane())
			asking = r.commandSays("report while it asks", report, agentsview.ListNeedsYou)
		})
		r.polls(2)
		r.oneOf("after the answer")
		r.asksIn(r.pane())
		if now := r.commandSays("report after the answer", report, agentsview.ListNeedsYou); now != asking {
			t.Errorf("another computer hears of %q while it asks and of %q after the answer, want one agent", asking, now)
		}
		r.commandSays("list after the answer", list, agentsview.ListNeedsYou)
	})
}
