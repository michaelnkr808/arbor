package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// These tests cover how a stopped agent is started again (agents_resume.go,
// agents_launch.go, agents_restore.go): the saved conversation is followed to
// where it went on, every start again reuses a leftover shell through
// tmuxdesk.Desk.RestoreRecorded, and an agent that lived as name-2 goes back
// to its plain name unless another agent of the project keeps that name.

// derivedLine is the line Claude Code writes near the top of a transcript that
// went on from another conversation.
func derivedLine(self, from, via string) string {
	return `{"type":"derived-from","v":1,"sessionId":"` + self + `","sessions":[{"type":"claude_code_session","id":"` + from + `","via":"` + via + `"}]}`
}

// A /clear while the agent's project was not open moves the agent to a new
// conversation Arbor never saw. The saved id is followed forward through
// Claude Code's own derived-from lines to the newest one (an agent was once restored into its older conversation
// instead of the one it had moved on to by two /clears).
func TestResumeSessionFollowsAClearToTheNewestConversation(t *testing.T) {
	s, h, _, _ := newState(t)
	h.home = t.TempDir()
	dir := t.TempDir()
	sdir := claudeSessionDir(h.home, dir)
	writeLines(t, filepath.Join(sdir, "old.jsonl"), `{"type":"mode"}`, derivedLine("old", "old", "resume"))
	writeLines(t, filepath.Join(sdir, "mid.jsonl"), `{"type":"mode"}`, derivedLine("mid", "old", "clear"))
	writeLines(t, filepath.Join(sdir, "new.jsonl"), `{"type":"mode"}`, derivedLine("new", "mid", "compact"))
	// A resume of the old conversation elsewhere is not where it went on.
	writeLines(t, filepath.Join(sdir, "fork.jsonl"), derivedLine("fork", "old", "resume"))
	if id, err := s.resumeSession(tree.RuntimeClaude, "old", dir); err != nil || id != "new" {
		t.Fatalf("resume of old = %q, %v; want new", id, err)
	}
	if id, err := s.resumeSession(tree.RuntimeClaude, "new", dir); err != nil || id != "new" {
		t.Errorf("resume of the newest = %q, %v", id, err)
	}
	// Two conversations went on from the same one: the one written to last wins.
	writeLines(t, filepath.Join(sdir, "later.jsonl"), derivedLine("later", "mid", "clear"))
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(sdir, "new.jsonl"), past, past); err != nil {
		t.Fatal(err)
	}
	if id, _ := s.resumeSession(tree.RuntimeClaude, "old", dir); id != "later" {
		t.Errorf("with two successors: %q, want later", id)
	}
	// A conversation in another folder is never followed into.
	other := t.TempDir()
	writeLines(t, filepath.Join(claudeSessionDir(h.home, other), "away.jsonl"), derivedLine("away", "old", "clear"))
	if id, _ := s.resumeSession(tree.RuntimeClaude, "old", dir); id != "later" {
		t.Errorf("followed into another folder: %q", id)
	}
}

// A conversation id with no transcript in any folder: the refusal says just
// that, instead of blaming the agent's folder (and guesses nothing more).
func TestResumeSessionSaysWhenAConversationWasNeverSaved(t *testing.T) {
	s, h, _, _ := newState(t)
	h.home = t.TempDir()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(h.home, ".claude", "projects", "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := s.resumeSession(tree.RuntimeClaude, "6c0562ff-4c67-4ff4-bad3-d15f46fbf198", dir)
	if err == nil || !strings.Contains(err.Error(), "no transcript of that conversation in any folder") {
		t.Errorf("err = %v", err)
	}
}

// The bug as it was hit: an agent paused before anyone spoke to it has a
// conversation id but no transcript, so w refused to resume it and it stayed
// paused for good. w (ResumePaused) now starts it fresh in its own folder
// under its own name; ResumeAgent (:restart, and agents Arbor did not start)
// still refuses, and so does any doubt about the transcript.
func TestResumePausedStartsASilentAgentFresh(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	r, calls := resumeRig(t)
	st, fresh, err := r.s.ResumePaused(context.Background(), tree.RuntimeClaude, "never-spoken", r.alpha.Path, "quiet", false)
	if err != nil || !fresh || st.Name != "quiet" || len(*calls) != 1 {
		t.Fatalf("resume: %+v fresh %v err %v, %d starts", st, fresh, err, len(*calls))
	}
	if o := (*calls)[0]; o.Resume != "" || o.Dir != r.alpha.Path || o.Name != "quiet" || !o.NameAsSession {
		t.Errorf("options = %+v", o)
	}
	// With a transcript it continues it, not fresh.
	if _, fresh, err := r.s.ResumePaused(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "quiet", false); err != nil || fresh || (*calls)[1].Resume != "sess-1" {
		t.Errorf("with a transcript: fresh %v err %v %+v", fresh, err, (*calls)[1])
	}
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "never-spoken", r.alpha.Path, "quiet", false); err == nil {
		t.Error("ResumeAgent started a conversation with no transcript fresh")
	}
	// A doubt (CLAUDE_CONFIG_DIR elsewhere) refuses.
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	if _, fresh, err := r.s.ResumePaused(context.Background(), tree.RuntimeClaude, "never-spoken", r.alpha.Path, "quiet", false); err == nil || fresh {
		t.Errorf("on a doubt: fresh %v err %v", fresh, err)
	}
	if len(*calls) != 2 {
		t.Errorf("%d starts", len(*calls))
	}
}

// resumeRig is a branch rig whose starts again go to a recording stand-in for
// tmuxdesk.Desk.RestoreRecorded (no start hook), with conversation "sess-1"
// saved for the project folder.
func resumeRig(t *testing.T) (*branchRig, *[]tmuxdesk.StartOptions) {
	t.Helper()
	r := newBranchRig(t, tree.RuntimeClaude)
	r.h.home = t.TempDir()
	writeLines(t, filepath.Join(claudeSessionDir(r.h.home, r.alpha.Path), "sess-1.jsonl"), `{}`)
	r.s.agents.startFn = nil // the starts again must not go through a plain start
	var calls []tmuxdesk.StartOptions
	r.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		calls = append(calls, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, true, nil
	})
	return r, &calls
}

// askedRecord gives the open project a record of an agent under tmux session
// that was asked to start under asked (tree.Node.AskedName), as a start
// writes it, and reads the records again.
func askedRecord(t *testing.T, r *branchRig, session, asked string) *tree.Node {
	t.Helper()
	n, err := r.h.tree.AddAgentNode(tree.RootID, session, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Process.TmuxSession, n.AskedName, n.Kept = "term-"+session, session, asked, true
	r.s.syncRoles()
	r.s.RefreshNameClaims()
	return n
}

// w on a paused agent and :restart start it again through RestoreRecorded (a
// leftover shell under its name is reused), and an agent living as name-2
// goes back to its plain name, keeping its skip and its title.
func TestResumeAgentStartsAgainUnderThePlainName(t *testing.T) {
	r, calls := resumeRig(t)
	askedRecord(t, r, "web-reviewer-2", "web-reviewer") // it got -2 because web-reviewer was taken
	r.s.agents.Started["web-reviewer-2"] = StartedAgent{At: time.Now()}
	st, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "web-reviewer-2", true) // its own node's skip
	if err != nil || len(*calls) != 1 {
		t.Fatalf("resume: %+v %v, %d starts again", st, err, len(*calls))
	}
	o := (*calls)[0]
	if o.Name != "web-reviewer" || o.Again != "web-reviewer-2" || !o.SkipPermissions || !o.NameAsSession || o.Resume != "sess-1" {
		t.Errorf("options = %+v", o)
	}
}

// Another agent of the project keeps the plain name (paused, or stopped by a
// restart with its leftover shell waiting): the agent stays under its name.
func TestResumeAgentLeavesAPlainNameAnotherAgentKeeps(t *testing.T) {
	r, calls := resumeRig(t)
	other, err := r.h.tree.AddAgentNode(tree.RootID, "cse115a", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	other.ClaudeID, other.Process.TmuxSession, other.StoppedByRestart = "term-x", "cse115a", true
	askedRecord(t, r, "cse115a-2", "cse115a")
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "cse115a-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "cse115a-2" || o.Again != "" {
		t.Errorf("options = %+v", o)
	}
	// Once that agent has ended, the name is free to go back to.
	other.Status = tree.StatusKilled
	r.s.RefreshNameClaims()
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "cse115a-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[1]; o.Name != "cse115a" || o.Again != "cse115a-2" {
		t.Errorf("options = %+v", o)
	}
}

// A worktree named name-2 (its branch is arbor/name-2) has the number in its
// own name: it is not taken away.
func TestResumeAgentKeepsANumberThatIsPartOfTheWorktreeName(t *testing.T) {
	r, calls := resumeRig(t)
	wt := filepath.Join(t.TempDir(), "web-app-planning-2")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	writeLines(t, filepath.Join(claudeSessionDir(r.h.home, wt), "sess-1.jsonl"), `{}`)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", wt, "web-app-planning-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "web-app-planning-2" || o.Again != "" {
		t.Errorf("options = %+v", o)
	}
}

// :restart of an adopted agent starts it again through RestoreRecorded too
// (the shell its old process ran from is reused), under the name it had.
func TestResumeKeepingStartsAgainUnderItsOwnName(t *testing.T) {
	r, calls := resumeRig(t)
	l := RestartLaunch{Model: "opus", Skip: true}
	if _, err := r.s.ResumeKeeping(context.Background(), "sess-1", r.alpha.Path, "notes-2", l); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Fatalf("%d starts again", len(*calls))
	}
	if o := (*calls)[0]; o.Name != "notes-2" || o.Again != "" || o.Model != "opus" || !o.SkipPermissions {
		t.Errorf("options = %+v", o)
	}
}

// A restore goes back to the plain name as well, and the record of the agents
// Arbor started moves with it.
func TestRestoreAgentGoesBackToThePlainName(t *testing.T) {
	s, dir, calls := restoreRig(t)
	spec := RestoreSpec{ID: "conv", Dir: dir, Name: "web-art-2", AskedName: "web-art", Skip: true}
	res, err := s.RestoreAgent(context.Background(), spec)
	if err != nil || res.Name != "web-art" {
		t.Fatalf("res %+v err %v", res, err)
	}
	if o := (*calls)[0]; o.Name != "web-art" || o.Again != "web-art-2" {
		t.Errorf("options = %+v", o)
	}
	s.agents.Started = map[string]StartedAgent{"web-art-2": {At: time.Now()}}
	s.NoteRestarted(spec, res)
	if _, old := s.agents.Started["web-art-2"]; old || !s.agents.Started["web-art"].Skip {
		t.Errorf("started records = %+v", s.agents.Started)
	}
}

// A record under the name Arbor could not get back belongs to the agent that
// has that name now: a restore that lands on name-2 because a new agent took
// the name never deletes or borrows that agent's record.
func TestNoteRestartedLeavesAnotherAgentsRecordAlone(t *testing.T) {
	s, _, _, _ := newState(t)
	s.agents.Started = map[string]StartedAgent{"web-art": {At: time.Now(), Skip: true, Role: "new-agent", PID: 7}}
	s.NoteRestarted(RestoreSpec{Name: "web-art"}, Restored{Name: "web-art-2", Pane: "%9", PID: 9})
	if got := s.agents.Started["web-art"]; !got.Skip || got.Role != "new-agent" || got.PID != 7 {
		t.Errorf("the other agent's record = %+v", got)
	}
	if got := s.agents.Started["web-art-2"]; got.Skip || got.PID != 9 {
		t.Errorf("the restored agent's record = %+v (it must not borrow the other's skip)", got)
	}
}

// The record moves with an agent that went back to its own plain name, and
// stays with one that kept its name. Skip is what the caller passes from the
// agent's own node (never the old record's): a second pause and resume still
// skips the permission prompts because the node still says so.
func TestNoteRestartedCarriesTheRecordToThePlainName(t *testing.T) {
	s, _, _, _ := newState(t)
	s.agents.Started = map[string]StartedAgent{"foo-2": {At: time.Now(), Skip: true}}
	s.NoteRestarted(RestoreSpec{Name: "foo-2", AskedName: "foo", Skip: true}, Restored{Name: "foo", Pane: "%9", PID: 9})
	if _, old := s.agents.Started["foo-2"]; old || !s.agents.Started["foo"].Skip {
		t.Fatalf("records = %+v", s.agents.Started)
	}
	s.NoteRestarted(RestoreSpec{Name: "foo", Skip: true}, Restored{Name: "foo", Pane: "%10", PID: 10})
	if got := s.agents.Started["foo"]; !got.Skip || got.PID != 10 {
		t.Errorf("after a second resume: %+v", got)
	}
}

// An agent of a project that is not open keeps the plain name too: its saved
// node holds it (stopped by a restart here), so the agent stays under its name.
func TestResumeAgentLeavesAPlainNameAnotherProjectKeeps(t *testing.T) {
	r, calls := resumeRig(t)
	other := filepath.Join(r.h.ws.Home(), "projects", "elsewhere-123", "session.json")
	writeLines(t, other, `{"root_id":"1","nodes":{"1":{"id":"1","type":"root"},"1.1":{"id":"1.1","parent_id":"1","type":"agent_link","status":"idle","tmux_session":"foo","stopped_by_restart":true}}}`)
	askedRecord(t, r, "foo-2", "foo")
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "foo-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "foo-2" || o.Again != "" {
		t.Errorf("options = %+v", o)
	}
	// Ended there: free to go back to.
	writeLines(t, other, `{"root_id":"1","nodes":{"1.1":{"id":"1.1","type":"agent_link","status":"killed","tmux_session":"foo"}}}`)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "foo-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[1]; o.Name != "foo" || o.Again != "foo-2" {
		t.Errorf("options = %+v", o)
	}
}

// A worktree agent's node is written to the session file as soon as it is
// made, before the list shows the agent, and keeps its tmux key after a reload.
func TestAWorktreeAgentNodeIsSavedBeforeItIsListed(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.s.addWorktreeNode(AgentStartedMsg{Name: "calm", Requested: "calm", Runtime: tree.RuntimeClaude, Wt: &WorktreeMade{Path: "/w/calm", Branch: "arbor/calm", Title: "calm", Pane: "%3", PID: 33}})
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, r.h.tree.State()); err != nil {
		t.Fatal(err)
	}
	loaded, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	var got *tree.Node
	for _, n := range loaded.Nodes {
		if n.Process.TmuxSession == "calm" {
			got = n
		}
	}
	if got == nil || got.WorktreePath != "/w/calm" || nodeKey(got) != "tmux:calm" || got.AskedName != "calm" {
		t.Fatalf("saved node = %+v (key %q)", got, nodeKey(got))
	}
}

// The tester's bug: an agent named "arb-97" (its own digits, no clash) came
// back from w as "arb", and a lone "zed-97" as "zed". The record says which
// name it was asked to start under, and only a clash suffix on that name is
// ever dropped: arb-97 stays arb-97 through w, :close and R, and a record
// saved before the asked name was kept (zed-97) keeps its name too.
func TestAStartAgainKeepsDigitsTheNameWasAskedWith(t *testing.T) {
	r, calls := resumeRig(t)
	askedRecord(t, r, "arb-97", "arb-97")
	legacy := askedRecord(t, r, "zed-97", "")
	legacy.AgentModel = "opus" // a record with something to give back, but no asked name
	r.s.syncRoles()
	for _, name := range []string{"arb-97", "zed-97"} {
		if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, name, false); err != nil {
			t.Fatal(err)
		}
		if o := (*calls)[len(*calls)-1]; o.Name != name || o.Again != "" {
			t.Errorf("w on %s: options = %+v", name, o)
		}
	}
	res, err := r.s.RestoreAgent(context.Background(), RestoreSpec{ID: "sess-1", Dir: r.alpha.Path, Name: "arb-97", AskedName: "arb-97"})
	if err != nil || res.Name != "arb-97" {
		t.Errorf("R: %+v %v", res, err)
	}
	// A restore whose spec has no asked name (a record saved before it was
	// kept) keeps its name: nothing is looked up by session name.
	res, err = r.s.RestoreAgent(context.Background(), RestoreSpec{ID: "sess-1", Dir: r.alpha.Path, Name: "arb-97"})
	if err != nil || res.Name != "arb-97" {
		t.Errorf("R without the spec's asked name: %+v %v", res, err)
	}
	r.s.agents.startFn = nil
	if _, err := r.s.StartFresh(context.Background(), r.alpha.Path, "arb-97", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[len(*calls)-1]; o.Name != "arb-97" || o.Again != "" {
		t.Errorf(":close: options = %+v", o)
	}
	// The start record stays under the name it runs as.
	r.s.agents.Started = map[string]StartedAgent{"arb-97": {At: time.Now(), PID: 5}}
	r.s.NoteRestarted(RestoreSpec{Name: "arb-97", AskedName: "arb-97"}, Restored{Name: "arb-97", Pane: "%9", PID: 9})
	if got := r.s.agents.Started["arb-97"]; got.PID != 9 {
		t.Errorf("start records = %+v", r.s.agents.Started)
	}
}

// A clash on a name with digits: asked as "arb-97", started as "arb-97-2"
// because that name was taken, it goes back to "arb-97", never to "arb".
func TestAClashOnANameWithDigitsGoesBackToThatName(t *testing.T) {
	r, calls := resumeRig(t)
	askedRecord(t, r, "arb-97-2", "arb-97")
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "arb-97-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "arb-97" || o.Again != "arb-97-2" {
		t.Errorf("options = %+v", o)
	}
}

// The start record carries the name the start was asked to take, so the
// poll can write it on the agent's record (tree.Node.AskedName).
func TestAStartRecordKeepsTheAskedName(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.s.HandleAgentStarted(AgentStartedMsg{Name: "arb-2", Requested: "arb", Pane: "%4", PID: 44, ProjectID: r.alpha.ID})
	if got := r.s.agents.Started["arb-2"].Asked; got != "arb" {
		t.Errorf("start record's asked name = %q, want arb", got)
	}
}
