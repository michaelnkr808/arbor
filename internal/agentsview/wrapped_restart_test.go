package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Regression: busy-shell :close: z4's pane kept a busy wrapper shell, so the
// agent came back as z4-2. The start record under "z4" stayed, and with the
// session alive (the shell) it showed as a row "z4 asks" that Enter could not
// open and :restart listed as waiting on a startup question. The start says
// which session it left to the shell; the next poll forgets that record.
//
// The same restart started z4-2 without its project's tag on the session, so
// a later relaunch of the agent in z4-2 (claude --resume ... --name z4 under a
// wrapper) was never followed by its record (launchedForAgent wants the tag),
// and :restart and :close then refused it. The start carries the project id
// of the agent's start record.
func TestABusyShellRestartLeavesNoRowAndKeepsTheProjectTag(t *testing.T) {
	r := newPollRig(t)
	// Both sessions live: z4 holds the busy shell, z4-2 the agent.
	list := filepath.Join(t.TempDir(), "sessions.txt")
	if err := os.WriteFile(list, []byte("z4\t0\t1\t1700000000\nz4-2\t0\t1\t1700000000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_LIST", list)
	r.s.agents.Started = map[string]StartedAgent{"z4": {At: time.Now().Add(-time.Hour), ProjectID: r.web.ID, Pane: "%2", PID: 4100}}
	var got tmuxdesk.StartOptions
	r.s.agents.restore.fn = func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		got = o
		return tmuxdesk.Started{Name: "z4-2", Pane: "%9", PID: 4200, Note: "the shell left in z4's pane is busy", Left: "z4"}, false, nil
	}
	st, err := r.s.StartFresh(context.Background(), r.web.Path, "z4", false)
	if err != nil || st.Name != "z4-2" {
		t.Fatalf("StartFresh = %+v %v", st, err)
	}
	if got.ProjectID != r.web.ID {
		t.Errorf("the start's project id = %q, want %q (its session's tag)", got.ProjectID, r.web.ID)
	}
	r.s.NoteRestarted(RestoreSpec{Name: "z4", Dir: r.web.Path, ProjectID: r.web.ID}, Restored{Name: st.Name, Pane: st.Pane, PID: st.PID})
	r.poll(t)
	if _, ok := r.s.agents.Started["z4"]; ok {
		t.Fatal("the start record under z4 stayed")
	}
	for _, rows := range r.s.unlistedRows() {
		for _, row := range rows {
			if row.TmuxName == "z4" {
				t.Fatalf("a row for z4 stayed: %+v", row)
			}
		}
	}
	if _, ok := r.s.agents.Started["z4-2"]; !ok {
		t.Error("the new start record is missing")
	}
	// :restart's start (resumeAgent) carries the project id too.
	r.s.agents.Started["z4-2"] = StartedAgent{At: time.Now(), ProjectID: r.web.ID}
	got = tmuxdesk.StartOptions{}
	r.s.agents.restore.fn = func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		got = o
		return tmuxdesk.Started{Name: "z4-2", Pane: "%9", PID: 4300}, true, nil
	}
	// (No transcript: a resume of it starts fresh, which is enough here.)
	r.h.home = t.TempDir()
	if err := os.MkdirAll(claudeSessionDir(r.h.UserHome(), r.web.Path), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.s.resumeAgent(context.Background(), tree.RuntimeClaude, "conv-none", r.web.Path, "z4-2", true, false); err != nil {
		t.Fatal(err)
	}
	if got.ProjectID != r.web.ID {
		t.Errorf("resume's project id = %q", got.ProjectID)
	}
	// :restart's notice asks why a resume landed elsewhere, once (agentops).
	r.s.agents.restore.fn = func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		return tmuxdesk.Started{Name: "z4-3", Pane: "%10", PID: 4400, Note: "busy", Left: "z4-2", LeftWhy: "is busy"}, false, nil
	}
	if st, _, err := r.s.resumeAgent(context.Background(), tree.RuntimeClaude, "conv-none", r.web.Path, "z4-2", true, false); err != nil || st.Name != "z4-3" {
		t.Fatalf("resume = %+v %v", st, err)
	}
	if why := r.s.StartNote("z4-3"); why != "the shell left in its pane is busy" {
		t.Errorf("StartNote = %q", why)
	}
	if why := r.s.StartNote("z4-3"); why != "" {
		t.Errorf("StartNote twice = %q", why)
	}
	// :close's start (StartFresh) says it in :close's own notice: nothing kept.
	if _, err := r.s.StartFresh(context.Background(), r.web.Path, "z4", false); err != nil {
		t.Fatal(err)
	}
	if why := r.s.StartNote("z4-3"); why != "" {
		t.Errorf("StartFresh left a note for :restart: %q", why)
	}
}

// Follow-up review must-fix: a forget-note that names the session the agent
// landed in is ignored, so its new start record is never deleted.
func TestAForgetNoteForTheSessionLandedInIsIgnored(t *testing.T) {
	r := newPollRig(t)
	list := filepath.Join(t.TempDir(), "sessions.txt")
	if err := os.WriteFile(list, []byte("z4\t0\t1\t1700000000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_LIST", list)
	r.s.agents.Started = map[string]StartedAgent{"z4": {At: time.Now(), ProjectID: r.web.ID}}
	r.s.notes.add("z4", startNoted{Name: "z4", Note: "n", Left: "z4", Why: "is busy"}, true)
	r.poll(t)
	if _, ok := r.s.agents.Started["z4"]; !ok {
		t.Fatal("the record of the session the agent runs in was forgotten")
	}
	if why := r.s.StartNote("z4"); why != "" {
		t.Errorf("StartNote = %q for a start that left nothing", why)
	}
}

// Follow-up review should-fix: a reason kept by a w start (nobody asks for
// it) must not show on a later, clean :restart into that session. A newer
// start in it clears it, and it expires.
func TestAnOldStartReasonDoesNotReachALaterRestart(t *testing.T) {
	s := &State{}
	s.notes.add("z4", startNoted{Name: "z4-2", Left: "z4", Why: "is busy"}, true) // w, much earlier
	s.notes.add("z4-2", startNoted{Name: "z4-2"}, true)                           // a clean start in z4-2
	if why := s.StartNote("z4-2"); why != "" {
		t.Errorf("after a clean start: %q", why)
	}
	s.notes.add("z4", startNoted{Name: "z4-2", Left: "z4", Why: "is busy"}, true)
	startNoteNow = func() time.Time { return time.Now().Add(startNoteTTL + time.Minute) }
	defer func() { startNoteNow = time.Now }()
	if why := s.StartNote("z4-2"); why != "" {
		t.Errorf("an expired reason: %q", why)
	}
}

// Regression: /exit inside a wrapper: claude quit and left the wrapper's
// shell, so the session stayed and its start record stood as a row "asks"
// under "needs you" that no key could clear (:restart: "waiting on a startup
// question", R: nothing stopped by a restart). Once the pane holds only its
// shell (the shell itself is the foreground job), the row goes, as a plain
// agent's does when its pane closes. The record stays: a w
// pause of a wrapped agent leaves the same shell, and its resume, :restart or
// R must start it with what it was started with (here skip-permissions).
func TestAnAgentThatQuitInsideAWrapperLeavesNoRow(t *testing.T) {
	r := newPollRig(t)
	list := filepath.Join(t.TempDir(), "sessions.txt")
	if err := os.WriteFile(list, []byte("z4\t0\t1\t1700000000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_LIST", list)
	t.Setenv("FAKE_TMUX_PANEINFO", "700\t0\tzsh") // the pane: its shell, pid 700, in front
	t.Setenv("FAKE_TMUX_OWN", "/dev/ttys009")     // the pane's terminal
	r.s.agents.OwnSession = "arbor"
	job := tmuxdesk.Job{PGID: 700, TPGID: 700, TTY: "ttys009"}
	r.s.desk.ReadJob = func(context.Context, int) (tmuxdesk.Job, error) { return job, nil }
	r.s.agents.Started = map[string]StartedAgent{"z4": {At: time.Now().Add(-time.Hour), ProjectID: r.web.ID, Pane: "%2", PID: 4100, Skip: true}}
	hasRow := func() bool {
		for _, rows := range r.s.unlistedRows() {
			for _, row := range rows {
				if row.TmuxName == "z4" {
					return true
				}
			}
		}
		return false
	}
	// A job in front of the shell (the wrapper script, or claude): a row.
	job = tmuxdesk.Job{PGID: 700, TPGID: 701, TTY: "ttys009"} // the shell's group is not the terminal's
	r.poll(t)
	if !hasRow() {
		t.Fatal("the row went while something ran in front of the shell")
	}
	// Only the shell: no row, the record stays.
	job = tmuxdesk.Job{PGID: 700, TPGID: 700, TTY: "ttys009"}
	r.poll(t)
	r.poll(t)
	if hasRow() {
		t.Fatal("a row stayed for an agent that quit inside its wrapper")
	}
	if st, ok := r.s.agents.Started["z4"]; !ok || !st.Skip || st.ProjectID != r.web.ID {
		t.Fatalf("the start record was lost: %+v %v", st, ok)
	}
	// Its start again (:close passes the node's skip) keeps the project from it.
	var got tmuxdesk.StartOptions
	r.s.agents.restore.fn = func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		got = o
		return tmuxdesk.Started{Name: "z4", Pane: "%2", PID: 4200}, true, nil
	}
	if _, err := r.s.StartFresh(context.Background(), r.web.Path, "z4", true); err != nil {
		t.Fatal(err)
	}
	if !got.SkipPermissions || got.ProjectID != r.web.ID {
		t.Fatalf("the start again lost what the agent was started with: %+v", got)
	}
	// Something runs in front again: the row is back (the flag follows the pane).
	job = tmuxdesk.Job{PGID: 700, TPGID: 701, TTY: "ttys009"}
	r.s.agents.Started["z4"] = StartedAgent{At: time.Now().Add(-time.Hour), Pane: "%2", ShellOnly: true}
	r.poll(t)
	if !hasRow() {
		t.Fatal("the row did not come back with a job in front of the shell")
	}
}

// Review should-fix 1: a wrapped restart reuses the pane, so the mark from a
// poll that read the old record must not land on the new one (same pane,
// another start time).
func TestShellOnlyMarksOnlyTheRecordThePollRead(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	a := &agentsState{Started: map[string]StartedAgent{"z4": {At: time.Now(), Pane: "%2"}}}
	a.markShellOnly([]startedPane{{Name: "z4", Pane: "%2", At: old, Read: tmuxdesk.PaneRead{Known: true, OnlyShell: true}}})
	if a.Started["z4"].ShellOnly {
		t.Fatal("the new record of the same pane was marked")
	}
	a.Started["z4"] = StartedAgent{At: old, Pane: "%2"}
	a.markShellOnly([]startedPane{{Name: "z4", Pane: "%2", At: old, Read: tmuxdesk.PaneRead{Known: true, OnlyShell: true}}})
	if !a.Started["z4"].ShellOnly {
		t.Fatal("the record the poll read was not marked")
	}
}

// Review should-fix 2: a resume with no start record (Arbor was started again
// since) still tags the session with the project, from the folder: a worktree
// under Arbor's home belongs to its project.
func TestAResumeWithNoRecordTagsTheSessionFromItsFolder(t *testing.T) {
	r := newPollRig(t)
	wt := filepath.Join(r.h.ws.Home(), "worktrees", r.web.ID, "z5")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	r.h.home = t.TempDir()
	if err := os.MkdirAll(claudeSessionDir(r.h.UserHome(), wt), 0o700); err != nil {
		t.Fatal(err)
	}
	var got tmuxdesk.StartOptions
	r.s.agents.restore.fn = func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		got = o
		return tmuxdesk.Started{Name: "z5", Pane: "%3", PID: 4300}, false, nil
	}
	r.s.agents.Started = nil
	if _, _, err := r.s.resumeAgent(context.Background(), tree.RuntimeClaude, "conv-none", wt, "z5", true, false); err != nil {
		t.Fatal(err)
	}
	if got.ProjectID != r.web.ID {
		t.Fatalf("resume's project id = %q, want %q", got.ProjectID, r.web.ID)
	}
}

// Review of e95bd67d: skip-permissions is never looked up by name. A start
// record (or anything else) under the same name, a name-2, or another
// project's agent of that name never turns skip on: only the caller's own
// record of this very agent does (the Tree passes its node's flag).
func TestSkipIsNeverTakenFromAnotherAgentsName(t *testing.T) {
	r := newPollRig(t)
	r.h.home = t.TempDir()
	if err := os.MkdirAll(claudeSessionDir(r.h.UserHome(), r.web.Path), 0o700); err != nil {
		t.Fatal(err)
	}
	// Records of other agents that had these names, with skip.
	r.s.agents.Started = map[string]StartedAgent{"z4": {At: time.Now(), Skip: true}, "z4-2": {At: time.Now(), Skip: true}}
	n, err := r.h.tree.AddAgentNode(tree.RootID, "z4", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Process.TmuxSession, n.SkipPermissions, n.Status = "z4", true, tree.StatusKilled // an ended agent with skip
	var got []tmuxdesk.StartOptions
	r.s.agents.restore.fn = func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		got = append(got, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 4500}, false, nil
	}
	r.poll(t)
	// (the records of other agents under those names, as they would stand)
	r.s.agents.Started = map[string]StartedAgent{"z4": {At: time.Now(), Skip: true}, "z4-2": {At: time.Now(), Skip: true}}
	for _, name := range []string{"z4", "z4-2", "z4-3"} {
		if _, _, err := r.s.resumeAgent(context.Background(), tree.RuntimeClaude, "conv-none", r.web.Path, name, true, false); err != nil {
			t.Fatal(err)
		}
		if got[len(got)-1].SkipPermissions {
			t.Fatalf("resume of a new %s turned skip on from another agent's name", name)
		}
	}
	if _, err := r.s.StartFresh(context.Background(), r.web.Path, "z4", false); err != nil {
		t.Fatal(err)
	}
	if got[len(got)-1].SkipPermissions {
		t.Fatal(":close's start turned skip on from another agent's name")
	}
	// The caller's own record says skip: on.
	if _, _, err := r.s.resumeAgent(context.Background(), tree.RuntimeClaude, "conv-none", r.web.Path, "z4", true, true); err != nil {
		t.Fatal(err)
	}
	if !got[len(got)-1].SkipPermissions {
		t.Fatal("the agent's own skip was dropped")
	}
}

// Regression: right after /exit inside a wrapper the row showed one
// poll as "asks" before it went. It goes on the first poll that no longer
// lists the agent.
func TestTheRowOfAnAgentThatJustQuitGoesOnTheFirstPoll(t *testing.T) {
	r := newPollRig(t)
	list := filepath.Join(t.TempDir(), "sessions.txt")
	if err := os.WriteFile(list, []byte("z4\t0\t1\t1700000000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_LIST", list)
	t.Setenv("FAKE_TMUX_PANEINFO", "700\t0\tzsh")
	t.Setenv("FAKE_TMUX_OWN", "/dev/ttys009")
	r.s.agents.OwnSession = "arbor"
	r.s.desk.ReadJob = func(context.Context, int) (tmuxdesk.Job, error) {
		return tmuxdesk.Job{PGID: 700, TPGID: 700, TTY: "ttys009"}, nil
	}
	r.s.agents.Started = map[string]StartedAgent{"z4": {At: time.Now().Add(-time.Hour), Pane: "%2", PID: 4100}}
	r.s.agents.TmuxNames = map[string]string{"s-old": "z4"} // the last poll still listed it
	r.poll(t)
	for _, rows := range r.s.unlistedRows() {
		for _, row := range rows {
			if row.TmuxName == "z4" {
				t.Fatalf("the row shows on the first poll after the agent quit: %+v", row)
			}
		}
	}
}

// Review of 3628a724: an agent that lands under a name whose start record
// (another agent's) still says skip gets no skip in its new record; the poll
// would have saved that into its node.
func TestNoteRestartedTakesSkipOnlyFromItsCaller(t *testing.T) {
	s, _, _, _ := newState(t)
	s.agents.Started = map[string]StartedAgent{"z4": {At: time.Now(), Skip: true, Pane: "%9"}, "z5-2": {At: time.Now(), Skip: true}}
	s.NoteRestarted(RestoreSpec{Name: "z4"}, Restored{Name: "z4", Pane: "%2", PID: 42})
	if s.agents.Started["z4"].Skip {
		t.Fatal("the new record under z4 took skip from another agent's record")
	}
	s.NoteRestarted(RestoreSpec{Name: "z5-2", AskedName: "z5"}, Restored{Name: "z5", Pane: "%3", PID: 43})
	if s.agents.Started["z5"].Skip {
		t.Fatal("going back to the plain name took skip from the name-2 record")
	}
	if _, ok := s.agents.Started["z5-2"]; ok {
		t.Error("the name-2 record stayed")
	}
	s.NoteRestarted(RestoreSpec{Name: "z6", Skip: true}, Restored{Name: "z6", Pane: "%4", PID: 44})
	if !s.agents.Started["z6"].Skip {
		t.Fatal("the caller's own skip was dropped")
	}
}
