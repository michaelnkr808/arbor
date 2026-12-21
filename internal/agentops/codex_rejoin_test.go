package agentops

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func codexRecordsOfKey(r *foldRig, key string) []*tree.Node {
	var out []*tree.Node
	for _, n := range r.h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.LiveKey == key && n.Status != tree.StatusKilled {
			out = append(out, n)
		}
	}
	return out
}

func folderOf(n *tree.Node) string { return firstNonEmpty(n.WorktreePath, n.ClaudeCwd) }

func rejoinRig(t *testing.T) (*foldRig, *tree.Node, *tree.Node) {
	r, a, b := pausedInTheFolder(t)
	r.h.server, r.h.serverUnknown = firstNonEmpty(r.h.server, "srv-1"), false
	if folderOf(b) == "" {
		t.Fatal("setup: the paused record has no folder")
	}
	return r, a, b
}

func rejoinListing(r *foldRig, b *tree.Node) AgentEntry {
	return listedIn(r, "que", "%42", 4200, resumeArgsIn(b.ResumeID, folderOf(b)))
}

func TestAPausedCodexRecordRejoinsItsRunningCodexAtThePoll(t *testing.T) {
	r, _, b := rejoinRig(t)
	polled(r.h, codexListed("par", r.repo), rejoinListing(r, b))
	syncTimes(r.st, 3)
	if b.Paused || b.Process.TmuxPane != "%42" || b.Process.TmuxPID != 4200 || b.Process.ClaudeStart != "S%42" {
		t.Fatalf("paused %v pane %q pid %d (log %q)", b.Paused, b.Process.TmuxPane, b.Process.TmuxPID, r.h.events)
	}
	if rows := codexRecordsOfKey(r, "codex:que"); len(rows) != 1 {
		t.Errorf("%d records of the row", len(rows))
	}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if strings.Contains(r.h.notice, "can't yet tell") {
		t.Errorf("w on the running row: %q", r.h.notice)
	}
}

func TestABareRowMadeBeforeThePaneWasReadGivesWayToThePausedRecord(t *testing.T) {
	r, _, b := rejoinRig(t)
	polled(r.h, codexListed("par", r.repo), codexListed("que", r.repo))
	syncTimes(r.st, 2)
	if rows := codexRecordsOfKey(r, "codex:que"); len(rows) != 2 {
		t.Fatalf("setup: %d records of the row", len(rows))
	}
	polled(r.h, codexListed("par", r.repo), rejoinListing(r, b))
	syncTimes(r.st, 2)
	rows := codexRecordsOfKey(r, "codex:que")
	if b.Paused || len(rows) != 1 || rows[0] != b || b.Process.TmuxPane != "%42" {
		t.Errorf("paused %v, %d records of the row, pane %q (log %q)", b.Paused, len(rows), b.Process.TmuxPane, r.h.events)
	}
}

func checkNoRejoin(t *testing.T, r *foldRig, b *tree.Node, what string) {
	t.Helper()
	if !b.Paused || b.Process.TmuxPane == "%42" {
		t.Errorf("%s: paused %v pane %q (log %q)", what, b.Paused, b.Process.TmuxPane, r.h.events)
	}
}

func TestAPausedCodexRecordDoesNotTakeAPaneOfAnotherConversation(t *testing.T) {
	r, _, b := rejoinRig(t)
	polled(r.h, codexListed("par", r.repo), listedIn(r, "que", "%42", 4200, resumeArgsIn("0199ffff-0000-7000-8000-000000000000", folderOf(b))))
	syncTimes(r.st, 3)
	checkNoRejoin(t, r, b, "another conversation")
}

func TestAPausedCodexRecordDoesNotRejoinACodexWorkingInAnotherFolder(t *testing.T) {
	r, _, b := rejoinRig(t)
	polled(r.h, codexListed("par", r.repo), listedIn(r, "que", "%42", 4200, resumeArgsIn(b.ResumeID, t.TempDir())))
	syncTimes(r.st, 3)
	checkNoRejoin(t, r, b, "another folder")
}

func TestThePollRejoinsOnlyUnderItsGuards(t *testing.T) {
	for _, c := range []struct {
		what string
		set  func(r *foldRig, a, b *tree.Node)
	}{
		{"not kept", func(r *foldRig, a, b *tree.Node) { b.Kept = false }},
		{"server unknown", func(r *foldRig, a, b *tree.Node) { r.h.serverUnknown = true }},
		{"being stopped", func(r *foldRig, a, b *tree.Node) { r.st.book().stopping = map[string]bool{b.ID: true} }},
		{"paused after the poll began", func(r *foldRig, a, b *tree.Node) {
			r.st.book().pausedAt = map[string]time.Time{b.ID: time.Now().Add(time.Hour)}
		}},
		{"being started", func(r *foldRig, a, b *tree.Node) {
			r.st.book().startClaims = map[string]func(){startClaimKey(b, r.h.Project().ID): func() {}}
		}},
		{"another record holds the session", func(r *foldRig, a, b *tree.Node) { a.Process.TmuxSession = "que" }},
	} {
		for _, bare := range []bool{false, true} {
			r, a, b := rejoinRig(t)
			if bare {
				polled(r.h, codexListed("par", r.repo), codexListed("que", r.repo))
				syncTimes(r.st, 2)
			}
			c.set(r, a, b)
			polled(r.h, codexListed("par", r.repo), rejoinListing(r, b))
			syncTimes(r.st, 3)
			checkNoRejoin(t, r, b, c.what)
		}
	}
}

func TestThePollDoesNotRejoinAPaneAnotherRecordHolds(t *testing.T) {
	r, a, b := rejoinRig(t)
	polled(r.h, codexListed("par", r.repo), listedIn(r, "que", a.Process.TmuxPane, a.Process.TmuxPID, resumeArgsIn(b.ResumeID, folderOf(b))))
	syncTimes(r.st, 3)
	if !b.Paused || b.Process.TmuxPane == a.Process.TmuxPane {
		t.Errorf("paused %v pane %q (log %q)", b.Paused, b.Process.TmuxPane, r.h.events)
	}
}

func withRunningPane(r *foldRig, session, pane string, pid int) {
	r.h.panesNow = []TmuxPane{{Session: session, Pane: pane, PID: pid}}
	if r.h.running == nil {
		r.h.running = map[int]string{}
	}
	r.h.running[pid] = "S" + pane
}

func withProcessFolder(t *testing.T, dir string) {
	was := processFolder
	processFolder = func(context.Context, int) string { return dir }
	t.Cleanup(func() { processFolder = was })
}

func TestWRejoinsTheRunningCodexOfItsConversationAndStartsNothing(t *testing.T) {
	r, _, b := rejoinRig(t)
	withCodexRunningIn(t, b.ResumeID, 4200, folderOf(b))
	withRunningPane(r, "que", "%42", 4200)
	before := len(r.h.resumes)
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != before || b.Paused || b.Process.TmuxPane != "%42" || b.Process.TmuxPID != 4200 || b.Process.ClaudeStart != "S%42" {
		t.Fatalf("resumes %d paused %v pane %q pid %d notice %q", len(r.h.resumes)-before, b.Paused, b.Process.TmuxPane, b.Process.TmuxPID, r.h.notice)
	}
	if !strings.Contains(r.h.notice, "already running") || !strings.Contains(r.h.notice, "nothing new was started") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestWRejoinsACodexStartedWithoutAFolderWordFromTheFolderItRunsIn(t *testing.T) {
	r, _, b := rejoinRig(t)
	was := CodexConversationRuns
	CodexConversationRuns = func(context.Context, string) []CodexRun {
		return []CodexRun{{PID: 4200, Exact: true, Argv: []string{"codex", "resume", b.ResumeID}}}
	}
	t.Cleanup(func() { CodexConversationRuns = was })
	withProcessFolder(t, folderOf(b))
	withRunningPane(r, "que", "%42", 4200)
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if b.Paused || b.Process.TmuxPane != "%42" {
		t.Errorf("paused %v pane %q notice %q", b.Paused, b.Process.TmuxPane, r.h.notice)
	}
}

func checkWRefuses(t *testing.T, r *foldRig, b *tree.Node, words ...string) {
	t.Helper()
	before := len(r.h.resumes)
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if !b.Paused || len(r.h.resumes) != before || !strings.Contains(r.h.notice, "It stays paused") {
		t.Fatalf("paused %v resumes %d notice %q", b.Paused, len(r.h.resumes)-before, r.h.notice)
	}
	for _, w := range words {
		if !strings.Contains(r.h.notice, w) {
			t.Errorf("notice %q, want %q", r.h.notice, w)
		}
	}
}

func TestWRefusesWhenItsRunningCodexIsInAnotherRecordsPane(t *testing.T) {
	r, a, b := rejoinRig(t)
	a.Process.TmuxSession = "que-2"
	withCodexRunningIn(t, b.ResumeID, a.Process.TmuxPID, folderOf(b))
	withRunningPane(r, "que-2", a.Process.TmuxPane, a.Process.TmuxPID)
	checkWRefuses(t, r, b, "which is agent", "par")
}

func TestWRefusesACodexInASplitPaneOfAnotherAgentsSession(t *testing.T) {
	r, a, b := rejoinRig(t)
	withCodexRunningIn(t, b.ResumeID, 4209, folderOf(b))
	withRunningPane(r, "par", "%9", 4209)
	checkWRefuses(t, r, b, "not under the agent's own name")
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 5)
	if a.Status == tree.StatusKilled || a.Paused {
		t.Errorf("the other agent ended: %+v (log %q)", a.Status, r.h.events)
	}
}

func TestWLeavesTheRowOfAHandRunCodexAloneAndSaysToTryAgain(t *testing.T) {
	r, _, b := rejoinRig(t)
	polled(r.h, codexListed("par", r.repo), codexListed("que", r.repo))
	syncTimes(r.st, 2)
	if rows := codexRecordsOfKey(r, "codex:que"); len(rows) != 2 {
		t.Fatalf("setup: %d records of the row", len(rows))
	}
	withCodexRunningIn(t, b.ResumeID, 4200, folderOf(b))
	withRunningPane(r, "que", "%42", 4200)
	checkWRefuses(t, r, b, "try w again in a moment")
	if strings.Contains(r.h.notice, "quit it there") {
		t.Errorf("notice %q tells the person to quit the agent itself", r.h.notice)
	}
	if rows := codexRecordsOfKey(r, "codex:que"); len(rows) != 2 {
		t.Errorf("%d records of the row after w", len(rows))
	}
}

func TestWRefusesACodexWorkingInAnotherFolder(t *testing.T) {
	r, _, b := rejoinRig(t)
	other := t.TempDir()
	withCodexRunningIn(t, b.ResumeID, 4200, other)
	withRunningPane(r, "que", "%42", 4200)
	checkWRefuses(t, r, b, "not in the agent's folder")
}

func TestWRefusesWhenItCannotReadWhenTheRunningCodexStarted(t *testing.T) {
	r, _, b := rejoinRig(t)
	withCodexRunningIn(t, b.ResumeID, 4200, folderOf(b))
	r.h.panesNow = []TmuxPane{{Session: "que", Pane: "%42", PID: 4200}}
	checkWRefuses(t, r, b, "pane %42", "could not read when that process started")
}

func TestWRefusesWhenItsRunningCodexIsOutsideArborsTmux(t *testing.T) {
	r, _, b := rejoinRig(t)
	withCodexRunningIn(t, b.ResumeID, 4200, folderOf(b))
	checkWRefuses(t, r, b, "in no pane of Arbor's tmux server")
}

func TestALauncherAndItsChildAreOneCopy(t *testing.T) {
	runs := []CodexRun{{PID: 500, Exact: true}, {PID: 501, Exact: true}, {PID: 700, Exact: true}}
	got := oneRunPerCopy(runs, map[int]int{500: 40, 501: 500, 700: 1})
	if len(got) != 2 || got[0].PID != 500 || got[1].PID != 700 {
		t.Errorf("%+v", got)
	}
}

func TestWRefusesASessionUnderItsOwnNameThatAnotherAgentHolds(t *testing.T) {
	r, a, b := rejoinRig(t)
	a.Process.TmuxSession = "que-2"
	withCodexRunningIn(t, b.ResumeID, 4209, folderOf(b))
	withRunningPane(r, "que-2", "%9", 4209)
	checkWRefuses(t, r, b, "which is agent", "par")
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 5)
	if a.Status == tree.StatusKilled {
		t.Errorf("the other agent ended (log %q)", r.h.events)
	}
}

func TestWKeepsTheAgentsOwnNameAndLeavesAPersonsSessionAlone(t *testing.T) {
	r, _, b := rejoinRig(t)
	withCodexRunningIn(t, b.ResumeID, 4200, folderOf(b))
	withRunningPane(r, "mine", "%42", 4200)
	checkWRefuses(t, r, b, "pane %42", "not under the agent's own name")
}

func TestThePollLeavesACopyInAPersonsSessionItsOwnRow(t *testing.T) {
	r, _, b := rejoinRig(t)
	polled(r.h, codexListed("par", r.repo), listedIn(r, "mine", "%42", 4200, resumeArgsIn(b.ResumeID, folderOf(b))))
	syncTimes(r.st, 3)
	checkNoRejoin(t, r, b, "a person's session")
}

func TestWDoesNotTakeACopyRunningInAnotherProject(t *testing.T) {
	r, _, b := rejoinRig(t)
	other := t.TempDir()
	withCodexRunningIn(t, b.ResumeID, 4200, other)
	withRunningPane(r, "other", "%13", 4200)
	checkWRefuses(t, r, b, "pane %13")
	syncTimes(r.st, 3)
	if b.Status == tree.StatusKilled || !b.Paused {
		t.Errorf("status %v paused %v (log %q)", b.Status, b.Paused, r.h.events)
	}
}

func TestWNamesThePaneOfACopyRunningUnderAShell(t *testing.T) {
	r, _, b := rejoinRig(t)
	was := CodexConversationRuns
	CodexConversationRuns = func(context.Context, string) []CodexRun {
		return []CodexRun{{PID: 4200, Exact: true, Argv: resumeArgsIn(b.ResumeID, folderOf(b)), Ancestors: []int{4100, 1}}}
	}
	t.Cleanup(func() { CodexConversationRuns = was })
	withRunningPane(r, "que", "%42", 4100)
	checkWRefuses(t, r, b, "pane %42", "under another program there")
}

type nameTakenHost struct {
	*fakeHost
	taken string
}

func (h *nameTakenHost) NameFree(name, project, node string) bool {
	return name != h.taken && h.fakeHost.NameFree(name, project, node)
}

func TestNeitherThePollNorWTakesASessionAnotherProjectsRecordHolds(t *testing.T) {
	r, _, b := rejoinRig(t)
	r.st.host = &nameTakenHost{fakeHost: r.h, taken: "que-2"}
	polled(r.h, codexListed("par", r.repo), listedIn(r, "que-2", "%42", 4200, resumeArgsIn(b.ResumeID, folderOf(b))))
	syncTimes(r.st, 3)
	checkNoRejoin(t, r, b, "the poll")
	r, _, b = rejoinRig(t)
	r.st.host = &nameTakenHost{fakeHost: r.h, taken: "que-2"}
	withCodexRunningIn(t, b.ResumeID, 4200, folderOf(b))
	withRunningPane(r, "que-2", "%42", 4200)
	checkWRefuses(t, r, b, "a name Arbor can't confirm is free")
}

func TestTheAgentsOwnSessionIsItsNameOrArborsClashNameOfIt(t *testing.T) {
	asked := func(session, name string) *tree.Node {
		n := &tree.Node{AskedName: name, ClaudeName: session}
		n.Process.TmuxSession = session
		return n
	}
	for _, c := range []struct {
		what    string
		n       *tree.Node
		session string
		want    bool
	}{
		{"arb-97 started as arb-97-2", asked("arb-97", "arb-97"), "arb-97-2", true},
		{"arb-97 started as arb-97-2-2", asked("arb-97-2", "arb-97"), "arb-97-2-2", true},
		{"a person's arb", asked("arb-97", "arb-97"), "arb", false},
		{"a person's arb-98", asked("arb-97", "arb-97"), "arb-98", false},
		{"que-2 back to que-3", asked("que-2", "que"), "que-3", true},
		{"its own name", asked("que", "que"), "que", true},
		{"renamed: the new name", asked("old", "new"), "new-2", true},
		{"renamed: the old session", asked("old", "new"), "old", true},
		{"renamed: someone else", asked("old", "new"), "newer", false},
		{"a record with no asked name, clash name", asked("que-2", ""), "que-3", true},
		{"a record with no asked name, plain name", asked("que-2", ""), "que", false},
	} {
		if got := ownSession(ownNames(c.n), c.session); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}

func TestWTakesBackAnAgentArborStartedUnderItsClashName(t *testing.T) {
	r, _, b := rejoinRig(t)
	b.AskedName, b.ClaudeName, b.Process.TmuxSession = "arb-97", "arb-97", "arb-97"
	withCodexRunningIn(t, b.ResumeID, 4200, folderOf(b))
	withRunningPane(r, "arb-97-2", "%42", 4200)
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if b.Paused || b.Process.TmuxPane != "%42" {
		t.Errorf("paused %v pane %q notice %q", b.Paused, b.Process.TmuxPane, r.h.notice)
	}
}

func TestWDoesNotTakeAPersonsSessionNamedLikeTheAgentsPrefix(t *testing.T) {
	r, _, b := rejoinRig(t)
	b.AskedName, b.ClaudeName, b.Process.TmuxSession = "arb-97", "arb-97", "arb-97"
	withCodexRunningIn(t, b.ResumeID, 4200, folderOf(b))
	withRunningPane(r, "arb", "%42", 4200)
	checkWRefuses(t, r, b, "not under the agent's own name")
}

func TestWDoesNotReadTheProcessFolderWhenItsFolderWordIsKnown(t *testing.T) {
	r, _, b := rejoinRig(t)
	was := processFolder
	asked := 0
	processFolder = func(context.Context, int) string { asked++; return "" }
	t.Cleanup(func() { processFolder = was })
	withCodexRunningIn(t, b.ResumeID, 4200, folderOf(b))
	withRunningPane(r, "que", "%42", 4200)
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if b.Paused || asked != 0 {
		t.Errorf("paused %v, the process folder was read %d times (notice %q)", b.Paused, asked, r.h.notice)
	}
}
