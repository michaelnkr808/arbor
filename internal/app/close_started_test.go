package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// :close on an agent Arbor started for another project while a different
// project was open, in a later run of Arbor: no memory of the start and no
// record in its project's tree, only the marks its start left (its tmux
// session's @arbor-project and a prompt file in that project's prompts
// folder). The first :close opens its project, the record is written there
// and then, and the question comes up. No real Claude or tmux runs.
func TestCloseAnAgentStartedForAnotherProjectAfterARestart(t *testing.T) {
	e := newDeskEnv(t) // a fresh Model: web open, nothing started this run
	web, api := e.a, e.b
	m := e.m
	e.inTmux(t, "arbor")
	t.Setenv("HOME", e.userHome) // where :restart's check looks for the saved conversation
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	m.leadSendFn = (&fakeSend{}).send

	const pid, start, sid = 7300, "Sat Nov 28 09:00:00 2026", "sess-rev"
	cards := t.TempDir()
	card := `{"pid":7300,"sessionId":"` + sid + `","cwd":"` + api.Path + `","procStart":"` + start +
		`","kind":"interactive","tmux":"api-reviewer:@1.%73","status":"idle"}`
	if err := os.WriteFile(filepath.Join(cards, "7300.json"), []byte(card), 0o600); err != nil {
		t.Fatal(err)
	}
	m.agents.SetOutsideOps(cards, func(p int) (string, error) {
		if p == pid {
			return start, nil
		}
		return "", os.ErrNotExist
	}, nil)
	prompt := m.ws.BriefPromptPath(api.ID, "api-reviewer")
	if err := os.MkdirAll(filepath.Dir(prompt), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prompt, []byte("You are a reviewer."), 0o600); err != nil {
		t.Fatal(err)
	}
	m.agents.SetLaunchReader(func(p int) ([]string, error) {
		if p != pid {
			return nil, os.ErrNotExist
		}
		return []string{"/usr/local/bin/claude", "--append-system-prompt-file", prompt, "--model", "opus"}, nil
	})
	real, err := filepath.EvalSymlinks(api.Path)
	if err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(e.userHome, ".claude", "projects", crew.Slug(real), sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.procs[pid] = 1
	e.setPanes("7300\tapi-reviewer\t%73\t" + api.Path + "\t" + api.ID)
	e.listing(fakeSession{ID: "ag000077", Name: "api-reviewer", Cwd: api.Path, State: "idle", Status: "idle", PID: pid, SessionID: sid})
	e.poll(t)

	selectAgent(t, m, "api-reviewer")
	if row, _ := m.agents.CursorRow(); row.Outside != nil || row.ProjectID != api.ID {
		t.Fatalf("the row: outside %+v, project %q (web %q, api %q)", row.Outside, row.ProjectID, web.ID, api.ID)
	}
	colon(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf("no question: %q", m.notice)
	}
	if b := bottomLine(m); !strings.Contains(b, "Close api-reviewer? It runs /close, then starts again as a new conversation. y/n") {
		t.Errorf("bottom line %q", b)
	}
	if m.project.ID != web.ID || m.closing.projectID != api.ID {
		t.Errorf("the open project is %q, want web %q (the close is in %q, want api %q)", m.project.ID, web.ID, m.closing.projectID, api.ID)
	}
	n := m.stores[api.ID].tree.Get(m.closing.node)
	if n == nil || n.Outside || n.Process.TmuxSession != "api-reviewer" || n.Process.TmuxPane != "%73" || n.Process.TmuxPID != pid || !n.Kept || n.AgentModel != "opus" {
		t.Fatalf("the record in api's tree = %+v", n)
	}
	if n.Type != tree.NodeAgent || n.ClaudeCwd != api.Path {
		t.Errorf("node type %v folder %q", n.Type, n.ClaudeCwd)
	}
	press(m, "n")
	if m.closing.phase != closeNone {
		t.Errorf("after n: %v", m.closing.phase)
	}
}
