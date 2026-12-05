package app

import (
	"context"
	"github.com/michaelnkr808/arbor/internal/common"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// No dead ends: the trust dialog, "starting", the hidden summary session,
// readable confirms and wider nested labels.

// stubStart makes Arbor's starts report the pane tmux made, as a real
// new-session -P does (the fake tmux prints nothing).
func stubStart(e *deskEnv, pane string, pid int) {
	e.m.agents.SetBranchOps(nil, func(_ context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		return tmuxdesk.Started{Name: o.Name, Pane: pane, PID: pid}, nil
	})
}

// neverTyped fails when any call put text or keys into a pane.
func neverTyped(t *testing.T, e *deskEnv) {
	t.Helper()
	for _, c := range e.tmuxCalls(t) {
		switch c[0] {
		case "send-keys", "paste-buffer", "set-buffer", "load-buffer":
			t.Errorf("Arbor typed into a pane: tmux %v", c)
		}
	}
}

// capDir gives the fake tmux the screen of a pane (a fixture file).
func capDir(t *testing.T, pane, fixture string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "_"+strings.TrimPrefix(pane, "%")), data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_CAPDIR", dir)
}

// startOne starts an agent the ordinary way, with tmux listing the session and
// Claude Code not listing it, then ages it so it is past the probe delay.
func startOne(t *testing.T, e *deskEnv, name, pane string) {
	t.Helper()
	e.agentRoles(t)
	stubStart(e, pane, 4242)
	pickAgent(t, e.m, "Lead (skip permissions)")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, name))
	_, next := e.m.Update(started)
	e.setSessions(name)
	feed(e.m, next)
	st := e.m.agents.Inner().Started[name]
	st.At = st.At.Add(-20 * time.Second)
	e.m.agents.Inner().Started[name] = st
}

func TestAnUnlistedAgentThatIsNotOnTheTrustDialogJustSaysStartingAndEnterShowsNothing(t *testing.T) {
	e := newDeskEnv(t)
	e.inTmux(t, "arbor-live-home")
	capDir(t, "%7", "claude-plain-pane.txt")
	startOne(t, e, "arbor-live-new", "%7")
	sb := e.useStubSidebar()
	feed(e.m, e.poll(t))
	if !contains(rowNames(e.m), "arbor-live-new | starting") {
		t.Fatalf("rows = %v", rowNames(e.m))
	}
	for _, r := range rowNames(e.m) {
		if strings.Contains(r, "not listed") || strings.Contains(r, "trust") {
			t.Errorf("row %q", r)
		}
	}
	selectAgent(t, e.m, "arbor-live-new")
	press(e.m, "enter")
	if len(sb.toggles) != 0 || e.m.notice == "" {
		t.Errorf("toggles %d, notice %q", len(sb.toggles), e.m.notice)
	}
	neverTyped(t, e)
}

// The throwaway copy of an agent's conversation that writes a summary is a
// child process of Arbor. It is not listed in the Agents view, and the Tree
// never makes a node for it; an agent in a pane (not Arbor's child) is.
func TestTheSummarySessionIsHiddenFromTheAgentsViewAndTheTree(t *testing.T) {
	e := newDeskEnv(t)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.procs[777] = os.Getpid() // started by Arbor itself, with no pane
	e.desk.ReadArgs = func(_ context.Context, pids []int) (map[int]string, error) {
		all := map[int]string{
			777: "claude -p --output-format stream-json --resume abc --fork-session",
		}
		out := map[int]string{}
		for _, p := range pids {
			out[p] = all[p]
		}
		return out, nil
	}
	e.listing(
		interactive("i0000001", "x", e.a.Path, 500, "working", "busy"),
		interactive("i0000002", "summary-copy", e.a.Path, 777, "working", "busy"),
	)
	e.poll(t)
	goView(e.m, common.ViewAgents)
	e.m.agents.Inner().OtherOpen = true
	rows := strings.Join(rowNames(e.m), "\n")
	if !strings.Contains(rows, "arbor-live-one") || strings.Contains(rows, "summary-copy") || strings.Contains(rows, "i0000002") {
		t.Errorf("rows:\n%s", rows)
	}
	var titles []string
	for _, n := range e.m.tree.State().Nodes {
		titles = append(titles, n.Title)
	}
	if got := strings.Join(titles, "|"); strings.Contains(got, "summary-copy") || strings.Contains(got, "i0000002") {
		t.Errorf("the tree has a node for it: %s", got)
	}
}
