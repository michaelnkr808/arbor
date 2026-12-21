package agentsview

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const terminalThread = `"originator":"codex-tui","source":"cli"`

func threadAt(id, cwd, at, extra string) string {
	return metaLine(id, cwd, extra+`,"timestamp":"`+at+`"`)
}

func TestACodexResumeContinuesOnlyTheConversationItsRecordNames(t *testing.T) {
	r, _ := resumeRig(t)
	t.Setenv("CODEX_HOME", "")
	wt, other := filepath.Join(t.TempDir(), "wt"), filepath.Join(t.TempDir(), "proj")
	day := filepath.Join(r.h.home, ".codex", "sessions", "2026", "12", "01")
	writeLines(t, filepath.Join(day, "rollout-2026-12-01T09-00-00-earlier.jsonl"), threadAt("earlier", wt, "2026-12-01T09:00:00.000Z", terminalThread))
	writeLines(t, filepath.Join(day, "rollout-2026-12-01T10-00-02-mine.jsonl"), threadAt("mine", wt, "2026-12-01T10:00:02.000Z", terminalThread))
	writeLines(t, filepath.Join(day, "rollout-2026-12-01T10-06-00-theirs.jsonl"), threadAt("theirs", other, "2026-12-01T10:06:00.000Z", terminalThread))
	if id, err := r.s.resumeSession(tree.RuntimeCodex, "mine", wt); err == nil || !strings.Contains(err.Error(), "Arbor can no longer tell") {
		t.Errorf("no record says since when: %q, %v; want every conversation of the worktree to count", id, err)
	}
	n, err := r.h.tree.AddAgentNode(tree.RootID, "cx", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Kept, n.AgentRuntime, n.Process.TmuxSession, n.WorktreePath = true, tree.RuntimeCodex, "cx", wt
	n.ResumeID, n.ResumeSince = "mine", "2026-12-01T10:00:00Z"
	r.s.syncRoles()
	if id, err := r.s.resumeSession(tree.RuntimeCodex, "mine", wt); err != nil || id != "mine" {
		t.Errorf("its own conversation: %q, %v", id, err)
	}
	if _, err := r.s.resumeSession(tree.RuntimeCodex, "theirs", wt); err == nil {
		t.Error("a conversation of another folder was resumed")
	}
	if id, err := r.s.resumeSession(tree.RuntimeCodex, "", wt); err == nil || !strings.Contains(err.Error(), "will not guess") {
		t.Errorf("no id on the record: %q, %v; want a refusal, never the newest in the folder", id, err)
	}
	writeLines(t, filepath.Join(day, "rollout-2026-12-01T10-01-00-hand.jsonl"), threadAt("hand", wt, "2026-12-01T10:01:00.000Z", terminalThread))
	for _, id := range []string{"mine", "hand"} {
		if got, err := r.s.resumeSession(tree.RuntimeCodex, id, wt); err == nil || !strings.Contains(err.Error(), "Arbor can no longer tell which Codex conversation is this agent's") {
			t.Errorf("%s beside another since the session began: %q, %v", id, got, err)
		}
	}
}

func codexThreadForRig(t *testing.T, r *branchRig, id string) {
	t.Helper()
	t.Setenv("CODEX_HOME", "")
	writeLines(t, filepath.Join(r.h.home, ".codex", "sessions", "2026", "12", "01", "rollout-2026-12-01T10-05-00-"+id+".jsonl"),
		threadAt(id, r.alpha.Path, "2026-12-01T10:05:00.000Z", terminalThread))
}

func TestACodexRestoreStartsItsOwnConversationWithWhatItWasStartedWith(t *testing.T) {
	for _, skip := range []bool{false, true} {
		r, calls := resumeRig(t)
		codexThreadForRig(t, r, "aaa")
		spec := RestoreSpec{Runtime: tree.RuntimeCodex, ID: "aaa", Dir: r.alpha.Path, Name: "cx", Model: "gpt-x", Effort: "high", Skip: skip}
		if _, err := r.s.RestoreAgent(context.Background(), spec); err != nil {
			t.Fatalf("skip %v: %v", skip, err)
		}
		o := (*calls)[0]
		sandbox := "workspace-write"
		if skip {
			sandbox = ""
		}
		if o.Program != tmuxdesk.ProgramCodex || o.Resume != "aaa" || o.Dir != r.alpha.Path || o.Model != "gpt-x" || o.Effort != "high" ||
			o.Sandbox != sandbox || o.SkipPermissions != skip || o.NameAsSession || slices.Contains(o.Args, "--name") {
			t.Errorf("skip %v: options %+v", skip, o)
		}
	}
}

func TestACodexRestoreWithNoConversationStartsNothing(t *testing.T) {
	r, calls := resumeRig(t)
	codexThreadForRig(t, r, "aaa")
	if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: tree.RuntimeCodex, Dir: r.alpha.Path, Name: "cx"}); err == nil || len(*calls) != 0 {
		t.Errorf("err %v, starts %d", err, len(*calls))
	}
}

func TestRestoreChecksTheProgramItBringsBack(t *testing.T) {
	r, calls := resumeRig(t)
	codexThreadForRig(t, r, "aaa")
	r.s.desk.ClaudeBin = "/nonexistent/claude"
	if why := r.s.RestoreRefusal(); why != "" {
		t.Errorf("Codex installed, Claude Code not: %q", why)
	}
	r.s.desk.CodexBin = "/nonexistent/codex"
	if why := r.s.RestoreRefusal(); why != "Claude Code wasn't found on PATH, so an agent can't start" {
		t.Errorf("neither installed: %q", why)
	}
	claude := RestoreSpec{Runtime: tree.RuntimeClaude, ID: "c-1", Dir: r.alpha.Path, Name: "cc"}
	if _, err := r.s.RestoreAgent(context.Background(), claude); r.s.desk.Available() && (err == nil || err.Error() != "Claude Code wasn't found on PATH, so an agent can't start") || len(*calls) != 0 {
		t.Errorf("Claude Code missing: err %v, starts %d", err, len(*calls))
	}
	r.s.desk.ClaudeBin = "/usr/bin/true"
	if why := r.s.RestoreRefusal(); why != "" {
		t.Errorf("Claude Code installed: %q", why)
	}
	spec := RestoreSpec{Runtime: tree.RuntimeCodex, ID: "aaa", Dir: r.alpha.Path, Name: "cx"}
	if _, err := r.s.RestoreAgent(context.Background(), spec); err == nil || err.Error() != "Codex wasn't found on PATH, so a Codex agent can't start" || len(*calls) != 0 {
		t.Errorf("Codex missing: err %v, starts %d", err, len(*calls))
	}
}

func TestRestoreCountLeavesOutARecordWhoseProgramIsMissing(t *testing.T) {
	r, _ := resumeRig(t)
	if !r.s.desk.Available() {
		t.Skip("the rig has no tmux")
	}
	n, err := r.h.tree.AddAgentNode(tree.RootID, "cx", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Kept, n.AgentRuntime, n.ResumeID, n.StoppedByRestart, n.WorktreePath = true, tree.RuntimeCodex, "aaa", true, r.alpha.Path
	before := r.s.restoreCount()
	r.s.desk.CodexBin = "/nonexistent/codex"
	if after := r.s.restoreCount(); after != before-1 {
		t.Errorf("count %d with Codex, %d without", before, after)
	}
}

func TestACodexResumeGivesBackItsModelEffortAndSandbox(t *testing.T) {
	r, calls := resumeRig(t)
	codexThreadForRig(t, r, "aaa")
	n, err := r.h.tree.AddAgentNode(tree.RootID, "cx", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime, n.Process.TmuxSession = "cx", true, tree.RuntimeCodex, "cx"
	n.AgentModel, n.AgentEffort = "gpt-x", "low"
	r.s.syncRoles()
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeCodex, "aaa", r.alpha.Path, "cx", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Resume != "aaa" || o.Model != "gpt-x" || o.Effort != "low" || o.Sandbox != "workspace-write" {
		t.Errorf("options %+v", o)
	}
}

func TestAClaudeResumeGetsNoCodexLaunch(t *testing.T) {
	r, calls := resumeRig(t)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "web-reviewer", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Program != tmuxdesk.ProgramClaude || o.Sandbox != "" || o.Effort != "" || o.Resume != "sess-1" {
		t.Errorf("options %+v", o)
	}
}
