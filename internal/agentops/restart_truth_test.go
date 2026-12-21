package agentops

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestRestartWhoseStartEndsAtOnceSaysSoAndKeepsTheAgentForW(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{ownRestartRow(r)}
	if r.h.running == nil {
		r.h.running = map[int]string{}
	}
	r.h.running[7777] = "S7777"
	r.h.endsAtOnce = true
	r.beginRestart(t)
	r.press(t, "y")
	n := r.h.tree.Get(r.child.ID)
	if strings.Contains(r.h.notice, "continuing its own conversation") || !strings.Contains(r.h.notice, "Restarted 0 of 1") ||
		!strings.Contains(r.h.notice, "ended right after it started") || !strings.Contains(r.h.notice, "w resumes it") {
		t.Errorf("notice %q", r.h.notice)
	}
	if !n.Paused || n.Status == tree.StatusKilled || len(r.h.noted) != 0 {
		t.Fatalf("paused %v status %v noted %d", n.Paused, n.Status, len(r.h.noted))
	}
	syncTimes(r.st, 4)
	if n = r.h.tree.Get(r.child.ID); !n.Paused || n.Status == tree.StatusKilled {
		t.Fatalf("after polls: paused %v status %v", n.Paused, n.Status)
	}
	r.h.endsAtOnce = false
	before := len(r.h.resumes)
	r.pause(t)
	if n = r.h.tree.Get(r.child.ID); n.Paused || len(r.h.resumes) != before+1 {
		t.Errorf("w did not bring it back: paused %v resumes %d notice %q", n.Paused, len(r.h.resumes)-before, r.h.notice)
	}
}

func TestRestartOfACodexAgentWhoseStartEndsAtOnceKeepsItForW(t *testing.T) {
	r, _, _, b, rows := twoInTheFolder(t)
	r.h.restartRows = rows[1:2]
	r.h.polled = true
	if r.h.running == nil {
		r.h.running = map[int]string{}
	}
	r.h.running[7777] = "S7777"
	r.h.endsAtOnce = true
	drain(t, r.st, r.st.beginRestartAll(false))
	if !r.st.AgentFoldOpen() {
		t.Fatalf("no :restart pane: %q", r.h.notice)
	}
	r.press(t, "y")
	if strings.Contains(r.h.notice, "continuing its own conversation") || !strings.Contains(r.h.notice, "ended right after it started") {
		t.Errorf("notice %q", r.h.notice)
	}
	if !b.Paused || b.Status == tree.StatusKilled {
		t.Errorf("paused %v status %v", b.Paused, b.Status)
	}
}

func TestAResumeThatMayHaveStartedDoesNotSayItStaysPaused(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.resumeErr = errors.New("tmux did not confirm the restored pane %4 in session add-b")
	r.pause(t)
	if strings.Contains(r.h.notice, "It stays paused") || !strings.HasSuffix(r.h.notice, ResumeMayHaveStarted) || !strings.HasPrefix(r.h.notice, "Not resumed: ") {
		t.Errorf("notice %q", r.h.notice)
	}
	r = newFoldRig(t, true)
	r.paused(t)
	r.h.resumeErr = nothingStarted()
	r.pause(t)
	if !strings.HasSuffix(r.h.notice, "It stays paused") {
		t.Errorf("a start that started nothing: %q", r.h.notice)
	}
}

func TestARestartThatMayHaveStartedSaysToLookAtItsRow(t *testing.T) {
	why := restartNotStartedWhy(errors.New("tmux did not answer"))
	if !strings.Contains(why, "may have started") || strings.HasSuffix(why, "; w resumes it") {
		t.Errorf("may have run: %q", why)
	}
	if why := restartNotStartedWhy(nothingStarted()); !strings.HasSuffix(why, "; w resumes it") {
		t.Errorf("started nothing: %q", why)
	}
}

func listedIn(r *foldRig, name, pane string, pid int, argv []string) AgentEntry {
	e := codexListed(name, r.repo)
	e.ListedPane, e.ListedPanePID, e.ListedPaneStart, e.ListedPaneArgv = pane, pid, "S"+pane, argv
	return e
}

func resumeArgs(id string) []string { return resumeArgsIn(id, "/w") }

func resumeArgsIn(id, dir string) []string {
	l := programs.ByProgram(tmuxdesk.ProgramCodex).Launch()
	report := l.ReportWords(tmuxdesk.ReportCommand("/home/user/my arbor's bin/arbor", "/home/user/Arbor home", tmuxdesk.Report{Name: "r1", Key: "k1"}))
	return slices.Concat([]string{"node", "/opt/homebrew/bin/codex"}, l.Fixed, report, programs.Filled(l.Resume, id, dir), []string{"-c", "model_reasoning_effort=high"})
}

func TestAFailedWThatRanLeavesTheRecordOnThePaneItRunsIn(t *testing.T) {
	r, _, b := pausedInTheFolder(t)
	old := b.Process.TmuxPane
	r.h.resumeErrByName = map[string]error{"que": errors.New("tmux did not answer in time")}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if !b.Paused || !r.st.book().startedUnder[b.ID] {
		t.Fatalf("setup: paused %v notice %q", b.Paused, r.h.notice)
	}
	polled(r.h, codexListed("par", r.repo), listedIn(r, "que", "%42", 4200, resumeArgs(b.ResumeID)))
	syncTimes(r.st, 2)
	if b.Paused || b.Process.TmuxPane != "%42" || b.Process.TmuxPID != 4200 || b.Process.ClaudeStart != "S%42" {
		t.Fatalf("record paused %v pane %q (was %q) pid %d start %q", b.Paused, b.Process.TmuxPane, old, b.Process.TmuxPID, b.Process.ClaudeStart)
	}
}

func TestARunningCodexRecordOnAGonePaneTakesThePaneItsRowRunsIn(t *testing.T) {
	r, _, _, b, rows := twoInTheFolder(t)
	if b.Paused || b.Process.TmuxPane == "" {
		t.Fatalf("setup: %+v", b.Process)
	}
	r.h.server, r.h.serverUnknown = firstNonEmpty(r.h.server, "srv-1"), false
	polled(r.h, codexListed("par", r.repo), listedIn(r, "que", "%42", 4200, resumeArgs(b.ResumeID)))
	syncTimes(r.st, 2)
	if b.Process.TmuxPane != "%42" || b.Process.TmuxPID != 4200 {
		t.Fatalf("record pane %q pid %d (log %q)", b.Process.TmuxPane, b.Process.TmuxPID, r.h.events)
	}
	row := rows[1]
	row.Pane = "%42"
	r.h.restartRows = []RestartRow{row}
	r.h.polled = true
	drain(t, r.st, r.st.beginRestartAll(false))
	if !r.st.AgentFoldOpen() || strings.Contains(r.h.notice, "can't confirm") {
		t.Fatalf(":restart after the record took the pane: %q", r.h.notice)
	}
	if it := r.st.fold.Restart.Items; len(it) != 1 || it[0].Pane != "%42" || it[0].PanePID != 4200 {
		t.Errorf("restart items %+v", it)
	}
}

func TestACodexRecordWhoseProcessStillRunsKeepsItsPane(t *testing.T) {
	r, _, _, b, _ := twoInTheFolder(t)
	pane, pid := b.Process.TmuxPane, b.Process.TmuxPID
	was := ProcessGone
	ProcessGone = func(p int) bool { return p != pid }
	t.Cleanup(func() { ProcessGone = was })
	r.h.server, r.h.serverUnknown = firstNonEmpty(r.h.server, "srv-1"), false
	polled(r.h, codexListed("par", r.repo), listedIn(r, "que", "%42", 4200, resumeArgs(b.ResumeID)))
	syncTimes(r.st, 2)
	if b.Process.TmuxPane != pane || b.Process.TmuxPID != pid {
		t.Errorf("a record whose own process runs moved to pane %q pid %d", b.Process.TmuxPane, b.Process.TmuxPID)
	}
}

func TestNotRestoredSaysHowManyAndTheFirstReasonWithinItsLimit(t *testing.T) {
	long := "cx2: Arbor doesn't know which Codex conversation it is in: none was seen in its worktree since it started"
	got := notRestoredWords([]string{long, "cx3: the same", "cx5: the same"}, 3, 160)
	if !strings.HasPrefix(got, "Not restored: 3 agents. "+long) || !strings.HasSuffix(got, " (also cx3, cx5)") || len([]rune(got)) > 160 {
		t.Errorf("got %q (%d runes)", got, len([]rune(got)))
	}
	longer := strings.Repeat("a very long reason ", 30)
	if got := notRestoredWords([]string{"cx2: " + longer, "cx3: x"}, 2, 160); len([]rune(got)) > 160 || !strings.HasPrefix(got, "Not restored: 2 agents. cx2: a very long") {
		t.Errorf("cut: %q (%d runes)", got, len([]rune(got)))
	}
	if got := notRestoredWords([]string{"bob, bwt of pB: Another Arbor window is changing pB"}, 2, 160); got != "Not restored: bob, bwt of pB: Another Arbor window is changing pB" {
		t.Errorf("one line: %q", got)
	}
}

type goneHost struct {
	*fakeHost
	gone bool
}

func (h *goneHost) StartedGone() func(int) bool { return func(int) bool { return h.gone } }

func TestRestartWhoseProcessIsGoneBeforeItsStartIsReadDidNotStart(t *testing.T) {
	r := newFoldRig(t, true)
	r.st.host = &goneHost{fakeHost: r.h, gone: true}
	r.h.restartRows = []RestartRow{ownRestartRow(r)}
	r.beginRestart(t)
	r.press(t, "y")
	n := r.h.tree.Get(r.child.ID)
	if !strings.Contains(r.h.notice, "Restarted 0 of 1") || !strings.Contains(r.h.notice, "ended right after it started") || !strings.Contains(r.h.notice, "w resumes it") {
		t.Errorf("notice %q", r.h.notice)
	}
	if !n.Paused || len(r.h.noted) != 0 {
		t.Errorf("paused %v noted %d", n.Paused, len(r.h.noted))
	}
}

func TestWWhoseProcessIsGoneBeforeItsStartIsReadStaysPaused(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.st.host = &goneHost{fakeHost: r.h, gone: true}
	r.pause(t)
	if n := r.h.tree.Get(r.child.ID); !n.Paused || !strings.Contains(r.h.notice, "ended right after it started") || !strings.HasSuffix(r.h.notice, "It stays paused") {
		t.Errorf("paused %v notice %q", n.Paused, r.h.notice)
	}
	r.st.host = &goneHost{fakeHost: r.h, gone: false}
	r.pause(t)
	if n := r.h.tree.Get(r.child.ID); n.Paused {
		t.Errorf("a start whose start time was not read but whose process runs is not back: %q", r.h.notice)
	}
}

func TestCodexRestartAndWWhoseProcessIsGoneBeforeItsStartIsReadKeepItPaused(t *testing.T) {
	r, _, _, b, rows := twoInTheFolder(t)
	r.st.host = &goneHost{fakeHost: r.h, gone: true}
	r.h.restartRows = rows[1:2]
	r.h.polled = true
	drain(t, r.st, r.st.beginRestartAll(false))
	r.press(t, "y")
	if !b.Paused || !strings.Contains(r.h.notice, "ended right after it started") {
		t.Fatalf(":restart: paused %v notice %q", b.Paused, r.h.notice)
	}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if !b.Paused || !strings.Contains(r.h.notice, "ended right after it started") {
		t.Errorf("w: paused %v notice %q", b.Paused, r.h.notice)
	}
}

func withCodexRunning(t *testing.T, id string, pid int) { withCodexRunningIn(t, id, pid, "/w") }

func withCodexRunningIn(t *testing.T, id string, pid int, dir string) {
	was := CodexConversationRuns
	CodexConversationRuns = func(_ context.Context, asked string) []CodexRun {
		if asked == id {
			return []CodexRun{{PID: pid, Exact: true, Argv: resumeArgsIn(id, dir)}}
		}
		return nil
	}
	t.Cleanup(func() { CodexConversationRuns = was })
}

func TestWDoesNotStartASecondCodexOfAConversationThatRuns(t *testing.T) {
	r, _, b := pausedInTheFolder(t)
	withCodexRunning(t, b.ResumeID, 84719)
	before := len(r.h.resumes)
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != before || !b.Paused || !strings.Contains(r.h.notice, ConversationAlreadyRuns) || !strings.Contains(r.h.notice, "84719") {
		t.Errorf("resumes %d paused %v notice %q", len(r.h.resumes)-before, b.Paused, r.h.notice)
	}
}

func TestRestartDoesNotStartASecondCodexOfAConversationThatRuns(t *testing.T) {
	r, _, _, b, rows := twoInTheFolder(t)
	was := restartRetryFor
	restartRetryFor = 0
	t.Cleanup(func() { restartRetryFor = was })
	withCodexRunning(t, b.ResumeID, 84719)
	r.h.restartRows = rows[1:2]
	r.h.polled = true
	drain(t, r.st, r.st.beginRestartAll(false))
	before := len(r.h.resumes)
	r.press(t, "y")
	if len(r.h.resumes) != before || !b.Paused || !strings.Contains(r.h.notice, ConversationAlreadyRuns) {
		t.Errorf("resumes %d paused %v notice %q", len(r.h.resumes)-before, b.Paused, r.h.notice)
	}
}

func TestARunningCodexRecordNeverTakesAPaneWhoseCodexDoesNotResumeItsConversation(t *testing.T) {
	for _, args := range [][]string{{"codex"}, {"-zsh"}, resumeArgs("0199ffff-0000-7000-8000-000000000000"), {"codex", "resume"}} {
		r, _, _, b, _ := twoInTheFolder(t)
		pane, pid := b.Process.TmuxPane, b.Process.TmuxPID
		r.h.server, r.h.serverUnknown = firstNonEmpty(r.h.server, "srv-1"), false
		polled(r.h, codexListed("par", r.repo), listedIn(r, "que", "%42", 4200, args))
		syncTimes(r.st, 2)
		if b.Process.TmuxPane != pane || b.Process.TmuxPID != pid {
			t.Errorf("args %q: the record took pane %q pid %d", args, b.Process.TmuxPane, b.Process.TmuxPID)
		}
	}
}

func TestARecordWithNoProcessNeverTakesAPane(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	r.h.server, r.h.serverUnknown = firstNonEmpty(r.h.server, "srv-1"), false
	id := "0199aaaa-0000-7000-8000-000000000009"
	bare, err := r.h.tree.AddAgentNode(tree.RootID, "hand", tree.NodeAgent, "codex:hand")
	if err != nil {
		t.Fatal(err)
	}
	bare.ClaudeID, bare.AgentRuntime, bare.ResumeID, bare.Kept = "hand", tree.RuntimeCodex, id, true
	hand := listedIn(r, "hand", "%9", 900, resumeArgs(id))
	polled(r.h, hand)
	syncTimes(r.st, 4)
	for _, n := range r.h.tree.State().Nodes {
		if n.Process.TmuxPane == "%9" || n.Process.TmuxPID == 900 {
			t.Errorf("record %q took the hand-run pane: %+v", n.Title, n.Process)
		}
	}
	for _, e := range r.h.events {
		if strings.Contains(e, "now holds that pane") {
			t.Errorf("log %q", e)
		}
	}
}

func TestAPaneAnotherRecordHoldsIsNeverTaken(t *testing.T) {
	r, _, a, b, _ := twoInTheFolder(t)
	pane, pid := b.Process.TmuxPane, b.Process.TmuxPID
	r.h.server, r.h.serverUnknown = firstNonEmpty(r.h.server, "srv-1"), false
	polled(r.h, codexListed("par", r.repo), listedIn(r, "que", a.Process.TmuxPane, a.Process.TmuxPID, resumeArgs(b.ResumeID)))
	syncTimes(r.st, 2)
	if b.Process.TmuxPane != pane || b.Process.TmuxPID != pid {
		t.Errorf("the record took the other record's pane %q pid %d", b.Process.TmuxPane, b.Process.TmuxPID)
	}
}

func TestCodexResumesReadsTheCommandLine(t *testing.T) {
	id := "0199aaaa-1111-7000-8000-000000000001"
	notify := "notify=[\"/home/user/my arbor's bin/arbor\", \"report\"]"
	for _, c := range []struct {
		argv []string
		want bool
	}{
		{resumeArgs(id), true},
		{[]string{"/opt/homebrew/bin/codex", "-c", notify, "resume", id, "-C", "/w", "--no-daemon"}, true},
		{[]string{"codex", "--config=" + notify, "-m", "gpt-5.2", "resume", "-C", "/w", id}, true},
		{[]string{"node", "/usr/lib/node_modules/@openai/codex/bin/codex.js", "--no-alt-screen", "resume", id}, true},
		{[]string{"codex", "resume", id + "x"}, false},
		{[]string{"codex", "resume", id[:8]}, false},
		{[]string{"codex", "resume", "--last"}, false},
		{[]string{"codex", "--", "resume", id}, false},
		{[]string{"codex", "--whatever", "resume", id}, false},
		{[]string{"codex", "exec", "resume", id}, false},
		{[]string{"vim", "resume", id}, false},
		{[]string{"zsh", "-c", "codex resume " + id}, false},
		{[]string{"bash", "/opt/homebrew/bin/codex", "resume", id}, false},
		{strings.Fields(strings.Join(resumeArgs(id), " ")), false},
	} {
		if got := programs.ByProgram(tmuxdesk.ProgramCodex).Resumes(c.argv, id); got != c.want {
			t.Errorf("%q: %v, want %v", c.argv, got, c.want)
		}
	}
}

func TestACodexRecordWhosePaneNowRunsAnotherCodexIsPausedForW(t *testing.T) {
	r, _, _, b, rows := twoInTheFolder(t)
	pane := b.Process.TmuxPane
	r.h.server, r.h.serverUnknown = firstNonEmpty(r.h.server, "srv-1"), false
	polled(r.h, codexListed("par", r.repo), listedIn(r, "que", pane, 4200, []string{"node", "/opt/homebrew/bin/codex"}))
	syncTimes(r.st, 2)
	if !b.Paused || b.Process.TmuxPID == 4200 {
		t.Fatalf("paused %v pid %d (log %q)", b.Paused, b.Process.TmuxPID, r.h.events)
	}
	if !slices.ContainsFunc(r.h.events, func(e string) bool { return strings.Contains(e, "is paused; w resumes it") }) {
		t.Errorf("log %q", r.h.events)
	}
	r.h.restartRows = rows[1:2]
	r.h.polled = true
	drain(t, r.st, r.st.beginRestartAll(false))
	if strings.Contains(r.h.notice, "background commands") {
		t.Errorf(":restart of the paused record: %q", r.h.notice)
	}
	r.st.closeFold()
	before := len(r.h.resumes)
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != before+1 {
		t.Errorf("w started %d (notice %q)", len(r.h.resumes)-before, r.h.notice)
	}
}

func TestACodexRecordIsNotPausedOnAPaneArborCouldNotRead(t *testing.T) {
	r, _, _, b, _ := twoInTheFolder(t)
	r.h.server, r.h.serverUnknown = firstNonEmpty(r.h.server, "srv-1"), false
	polled(r.h, codexListed("par", r.repo), listedIn(r, "que", b.Process.TmuxPane, 4200, nil))
	syncTimes(r.st, 2)
	if b.Paused {
		t.Errorf("paused on an unread pane (log %q)", r.h.events)
	}
}

func TestACodexRecordWhoseProcessRunsIsNotPausedByAnotherCodexInItsRow(t *testing.T) {
	r, _, _, b, _ := twoInTheFolder(t)
	pid := b.Process.TmuxPID
	was := ProcessGone
	ProcessGone = func(p int) bool { return p != pid }
	t.Cleanup(func() { ProcessGone = was })
	polled(r.h, codexListed("par", r.repo), listedIn(r, "que", "%42", 4200, []string{"node", "/opt/homebrew/bin/codex"}))
	syncTimes(r.st, 2)
	if b.Paused {
		t.Errorf("paused while its process runs (log %q)", r.h.events)
	}
}
