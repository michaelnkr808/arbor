package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// savedAgent is the node of an agent a worktree holds, as an older build saved
// it: with the title Claude Code made up for it.
func savedAgent(t *testing.T, r *branchRig, title string) *tree.Node {
	t.Helper()
	n, err := r.h.tree.AddAgentNode(tree.RootID, "web-reviewer", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRuntime, n.WorktreePath, n.WorktreeBranch, n.Process.TmuxSession = tree.RuntimeClaude, r.alpha.Path, "arbor/web-reviewer", "web-reviewer"
	n.ClaudeTitle = title
	return n
}

// the three ways to start an agent again: :close, w / :restart, the restore
// after a tmux restart.
var startAgainWays = map[string]func(r *branchRig, _ string) error{
	"close": func(r *branchRig, _ string) error {
		_, err := r.s.StartFresh(context.Background(), r.alpha.Path, "web-reviewer", false)
		return err
	},
	"resume": func(r *branchRig, _ string) error {
		_, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "web-reviewer", false)
		return err
	},
	"restore": func(r *branchRig, saved string) error {
		_, err := r.s.RestoreAgent(context.Background(), RestoreSpec{ID: "sess-1", Dir: r.alpha.Path, Name: "web-reviewer"})
		return err
	},
}

// An agent comes back under its own name after :close, a resume and a restore,
// whatever its conversation was called: Claude Code's automatic title ("web-25"),
// a name saved by an older build, or one the owner gave with /rename (the card
// says so). A --name reads as a name the owner gave and would rename the row.
// Once for an agent in a worktree (its node holds an old saved title) and once
// for one in the project folder (no node).
func TestStartedAgainUnderItsOwnNameWhateverTheConversationWasCalled(t *testing.T) {
	for _, where := range []string{"worktree", "project folder"} {
		for way, start := range startAgainWays {
			r, calls := resumeRig(t)
			saved := ""
			if where == "worktree" {
				saved = "web-25"
				savedAgent(t, r, saved)
			}
			r.s.agents.Sessions = []claudecode.Session{{ID: "s1", Name: "my own name", NameByUser: true}}
			r.s.agents.TmuxNames = map[string]string{"s1": "web-reviewer"}
			if err := start(r, saved); err != nil {
				t.Fatal(way, where, err)
			}
			if o := (*calls)[0]; !o.NameAsSession || slices.Contains(o.Args, "--name") {
				t.Errorf("%s, %s: options = %+v", way, where, o)
			}
		}
	}
}

// A /rename still shows on the row until the next start (agentName is not
// changed by this).
func TestRenameShowsUntilTheNextStart(t *testing.T) {
	m := &State{}
	m.agents.TmuxNames = map[string]string{"s1": "web-reviewer"}
	s := claudecode.Session{ID: "s1", Name: "my own name", NameByUser: true}
	if got := m.agentName(s); got != "my own name" {
		t.Errorf("row = %q", got)
	}
}

// After a :close the team file lists the agent under its own name and says to
// message it by that name: the new conversation is named with it (--name), and
// Claude Code's own name for the session is what the file gives.
func TestTeamFileAfterACloseMessagesTheAgentByItsOwnName(t *testing.T) {
	c, calls := resumeRig(t)
	if _, err := c.s.StartFresh(context.Background(), c.alpha.Path, "web-reviewer", false); err != nil || len(*calls) != 1 {
		t.Fatalf("start: %v, %d", err, len(*calls))
	}
	if !(*calls)[0].NameAsSession {
		t.Fatalf("the conversation is not named after its session: %+v", (*calls)[0])
	}
	named := (*calls)[0].Name // the start names the conversation after the session
	r := newTeamRig(t)
	r.tmux = map[string]string{"s1": "web-reviewer"}
	r.s.agents.Started = map[string]StartedAgent{"web-reviewer": {Program: tmuxdesk.ProgramClaude}}
	r.poll(t, nil, claudecode.Session{ID: "s1", Name: named, NameByUser: true, Kind: fixtureKind, State: claudecode.StateIdle, Started: time.Now()})
	if got := memberLines(r.file(t, r.alpha)); len(got) != 1 || !strings.HasPrefix(got[0], "- web-reviewer (message it as web-reviewer)") {
		t.Errorf("lines = %q", got)
	}
}

// An old session file carries claude_title (an older build) and maybe
// claude_title_owner (a dev build): it loads, and the agent still starts again
// under its own name, never under the saved title.
func TestSessionFileWithOldTitleKeysLoadsAndStartsUnderItsOwnName(t *testing.T) {
	r, _ := resumeRig(t)
	n, err := r.h.tree.AddAgentNode(tree.RootID, "parent", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRuntime, n.Kept, n.ClaudeID = tree.RuntimeClaude, true, "P1"
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, r.h.tree.State()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(data), `"claude_id": "P1",`, `"claude_id": "P1", "claude_title": "web-25", "claude_title_owner": true,`, 1)
	if old == string(data) {
		t.Fatalf("no saved agent in the file:\n%s", data)
	}
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	state, err := tree.Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := state.Nodes[n.ID]; got == nil {
		t.Fatalf("loaded node = %+v", got)
	}
	m2, err := tree.NewManagerFromState(state)
	if err != nil {
		t.Fatal(err)
	}
	r2, calls := resumeRig(t)
	r2.h.tree = m2
	for way, start := range startAgainWays {
		if err := start(r2, ""); err != nil {
			t.Fatal(way, err)
		}
		if o := (*calls)[len(*calls)-1]; !o.NameAsSession || slices.Contains(o.Args, "--name") {
			t.Errorf("%s: options = %+v", way, o)
		}
	}
}

// A Codex agent's resume is not named: --name is a Claude Code flag.
func TestCodexResumeGetsNoName(t *testing.T) {
	r, calls := resumeRig(t)
	home := filepath.Join(r.h.home, ".codex", "sessions", "2026", "11", "11")
	writeLines(t, filepath.Join(home, "rollout-2026-11-11T09-00-00-aaa.jsonl"),
		metaLine("aaa", r.alpha.Path, `"originator":"codex-tui","source":"cli"`))
	t.Setenv("CODEX_HOME", "")
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeCodex, "aaa", r.alpha.Path, "web-reviewer", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.NameAsSession || slices.Contains(o.Args, "--name") || o.Program != tmuxdesk.ProgramCodex {
		t.Errorf("options = %+v", o)
	}
}
