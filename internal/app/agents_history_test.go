package app

import (
	"fmt"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/review"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests cover the agent history: the record, the listener that writes
// it, the Recent group and its right pane. They use the fake claude and the
// fake tmux, and git only inside temporary folders.

// settle delivers the history answers a command produced to the model, the
// way Bubbletea would after the command ran on its goroutine.
func settle(m *Model, cmd tea.Cmd) {
	for _, msg := range messages(cmd) {
		if h, ok := msg.(agentsview.HistoryDoneMsg); ok {
			m.Update(h)
		}
	}
}

func today(m *Model) string { return m.agents.HistoryNow().Format("2006-01-02") }

func todaysRecords(t *testing.T, e *deskEnv) []workspace.HistoryRecord {
	t.Helper()
	recs, err := e.ws.ReadHistory(today(e.m))
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// worktreeEnv makes the open project a real repository with one worktree
// under .claude/worktrees (as a Claude Code worker has) holding two changes.
func worktreeEnv(t *testing.T, e *deskEnv) string {
	t.Helper()
	repo := e.a.Path
	if err := os.RemoveAll(filepath.Join(repo, ".git")); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-q", "-m", "first")
	wt := filepath.Join(repo, ".claude", "worktrees", "w1")
	runGit(t, repo, "worktree", "add", "-q", "-b", "worktree-w1", wt)
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(wt, name), []byte("changed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return wt
}

func TestHistoryRecordHasEveryField(t *testing.T) {
	e := newDeskEnv(t)
	wt := worktreeEnv(t, e)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.listing(interactive("i0000001", "x", wt, 500, "working", "busy"))
	e.poll(t)
	e.m.review = &review.State{
		Phase: review.Shown, Role: workspace.Role{Name: "Reviewer"}, Target: review.Target{Dir: wt, Branch: "worktree-w1", Base: "main"},
		Findings: "## Two problems found\nSECRET-FINDINGS-BODY at a.txt:1\n",
	}
	e.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("4")}) // any message: the facts are remembered
	e.listing(interactive("i0000001", "x", wt, 500, "done", "idle"), working("bg000001", "other", e.a.Path))
	settle(e.m, e.poll(t))

	recs := todaysRecords(t, e)
	if len(recs) != 1 {
		t.Fatalf("records = %+v, want one", recs)
	}
	r := recs[0]
	if r.Name != "arbor-live-one" || r.Project != e.a.Name || r.ProjectID != e.a.ID || r.Runtime != "claude" {
		t.Errorf("who: %+v", r)
	}
	if r.Started.IsZero() || r.Ended.IsZero() || r.HowItEnded != workspace.EndedFinished {
		t.Errorf("when/how: %+v", r)
	}
	if r.Branch != "worktree-w1" || r.Files != 2 {
		t.Errorf("branch/files = %q/%d, want worktree-w1/2", r.Branch, r.Files)
	}
	if r.Verdict != "Reviewer ran" {
		t.Errorf("verdict = %q, want the role and no line of the findings", r.Verdict)
	}
	data, _ := os.ReadFile(filepath.Join(e.ws.Home(), "history", today(e.m)+".jsonl"))
	if strings.Contains(string(data), "SECRET-FINDINGS-BODY") || strings.Contains(string(data), "Two problems") {
		t.Errorf("the findings body reached the history: %s", data)
	}
	if len(e.m.agents.History().Today) != 1 {
		t.Errorf("today list = %d, want the record added at once", len(e.m.agents.History().Today))
	}
}

// An agent whose session fails gets one record that says it failed (not
// "vanished"), and its leaving the list afterwards adds nothing.
func TestHistoryRecordsAFailureAsFailed(t *testing.T) {
	e := newDeskEnv(t)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "working", "busy"))
	e.poll(t)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "failed", "idle"))
	settle(e.m, e.poll(t))
	e.listing()
	for range agentsview.MissesToRemove + 1 {
		settle(e.m, e.poll(t))
	}
	recs := todaysRecords(t, e)
	if len(recs) != 1 || recs[0].HowItEnded != workspace.EndedFailed {
		t.Errorf("records = %+v, want one that failed", recs)
	}
}

func TestHistoryNoScreenTextOrReason(t *testing.T) {
	e := newDeskEnv(t)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "working", "busy"))
	e.poll(t)
	e.m.agents.Inner().Preview = agentsview.ScreenPreview{Text: "SCREEN-SECRET"}
	s := blockedInteractive("i0000001", e.a.Path, 500)
	e.listing(s)
	e.poll(t)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "done", "idle"))
	settle(e.m, e.poll(t))
	data, _ := os.ReadFile(filepath.Join(e.ws.Home(), "history", today(e.m)+".jsonl"))
	if len(data) == 0 || strings.Contains(string(data), "SCREEN-SECRET") || strings.Contains(string(data), "SECRET-REASON") {
		t.Errorf("history file = %q", data)
	}
}

func TestHistoryVanishedAndStoppedAndNeedsYouWritesNothing(t *testing.T) {
	e := newDeskEnv(t)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.hostInTmux("arbor-live-two", 600, 700)
	e.listing(
		interactive("i0000001", "x", e.a.Path, 500, "working", "busy"),
		interactive("i0000002", "y", e.a.Path, 700, "working", "busy"),
	)
	e.poll(t)
	// One needs you (no record), the other leaves the list (vanished).
	e.listing(blockedInteractive("i0000001", e.a.Path, 500), working("bg000001", "other", e.a.Path))
	settle(e.m, e.poll(t))
	if recs := todaysRecords(t, e); len(recs) != 0 {
		t.Fatalf("a single missed poll wrote %+v", recs)
	}
	for i := 1; i < agentsview.MissesToRemove; i++ {
		settle(e.m, e.poll(t))
	}
	recs := todaysRecords(t, e)
	if len(recs) != 1 || recs[0].Name != "arbor-live-two" || recs[0].HowItEnded != workspace.EndedVanished {
		t.Fatalf("records = %+v, want arbor-live-two vanished only", recs)
	}
	if recs[0].Project != e.a.Name {
		t.Errorf("a vanished agent lost its project: %q", recs[0].Project)
	}
}

func TestHistoryQuietEventsWriteNothing(t *testing.T) {
	e := newDeskEnv(t)
	e.m.agents.HistoryListener([]common.AgentEvent{
		{Kind: common.EventNeedsYou, Name: "a", Tmux: "a"},
		{Kind: common.EventQuiet, Name: "b", Tmux: "b"},
		{Kind: common.EventOther, Text: "worker"},
	})
	if len(e.m.agents.History().Pending) != 0 {
		t.Fatalf("%d commands queued for events that are not a finish", len(e.m.agents.History().Pending))
	}
}

// ---- the Recent group ----

// historySeedClock is the moment the seeded records are measured from: today
// at noon, whatever the wall clock says. The records end up to half an hour
// before it, so measuring from the wall clock would, in the first minutes after
// midnight, put them on yesterday's file and leave the Recent group (today
// only) empty.
func historySeedClock() time.Time {
	n := time.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), 12, 0, 0, 0, n.Location())
}

// seedHistory writes n records for today, record i ending i minutes before the
// seed clock, and makes the model use that same clock for "now".
func seedHistory(t *testing.T, e *deskEnv, n int) {
	t.Helper()
	now := historySeedClock()
	e.m.agents.Inner().Now = func() time.Time { return now }
	for i := n; i >= 1; i-- {
		rec := workspace.HistoryRecord{
			Name: fmt.Sprintf("agent-%02d", i), Project: "Arbor", Runtime: "claude",
			Started: now.Add(-time.Duration(i+30) * time.Minute), Ended: now.Add(-time.Duration(i) * time.Minute),
			Branch: "worktree-x", Files: i, Verdict: "Looks fine", HowItEnded: workspace.EndedFinished,
		}
		if err := e.ws.AppendHistory(rec); err != nil {
			t.Fatal(err)
		}
	}
	e.m.agents.History().Day = "" // read the file again
	e.m.agents.FlushHistory()
}

func rowKeys(m *Model) []string {
	var keys []string
	for _, r := range m.agents.AgentRows() {
		keys = append(keys, r.Key)
	}
	return keys
}

func recentRows(m *Model) []agentsview.Row {
	var out []agentsview.Row
	for _, r := range m.agents.AgentRows() {
		if r.ProjectID == agentsview.RecentKey && !r.Head {
			out = append(out, r)
		}
	}
	return out
}

func TestRecentHiddenWhenEmpty(t *testing.T) {
	e := newDeskEnv(t)
	e.m.agents.FlushHistory()
	for _, k := range rowKeys(e.m) {
		if strings.Contains(k, "recent") || k == "head:"+agentsview.RecentKey {
			t.Errorf("row %q shown with no records today", k)
		}
	}
}

func TestRecentStartsFoldedAndOpensWithZ(t *testing.T) {
	e := newDeskEnv(t)
	seedHistory(t, e, 3)
	goView(e.m, common.ViewAgents)
	rows := e.m.agents.AgentRows()
	last := rows[len(rows)-1]
	if !last.Head || last.ProjectID != agentsview.RecentKey || last.Name != "Recent" || last.Fold != agentsview.MarkFolded {
		t.Fatalf("last row = %+v, want the folded Recent heading", last.AgentRow)
	}
	e.m.agents.PointAgentsAt("head:" + agentsview.RecentKey)
	press(e.m, "z")
	command(e.m, "project")
	if got := recentRows(e.m); len(got) != 3 {
		t.Fatalf("after zo %d records are shown, want 3", len(got))
	}
	press(e.m, "z")
	pressC(e.m)
	if got := recentRows(e.m); len(got) != 0 {
		t.Errorf("after zc %d records are still shown", len(got))
	}
	press(e.m, "z")
	press(e.m, "a")
	if got := recentRows(e.m); len(got) != 3 {
		t.Errorf("after za %d records are shown, want 3", len(got))
	}
}

func TestRecentFoldsFromARecordAndLandsOnHeading(t *testing.T) {
	e := newDeskEnv(t)
	seedHistory(t, e, 2)
	e.m.agents.History().Open = true
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt(recentRows(e.m)[0].Key)
	press(e.m, "z")
	pressC(e.m)
	row, ok := e.m.agents.CursorRow()
	if !ok || !row.Head || row.ProjectID != agentsview.RecentKey {
		t.Errorf("cursor = %+v, want the Recent heading", row.AgentRow)
	}
}

func TestRecentNewestFirstAndCappedAtTwenty(t *testing.T) {
	e := newDeskEnv(t)
	seedHistory(t, e, 25)
	e.m.agents.History().Open = true
	rows := recentRows(e.m)
	if len(rows) != 20 {
		t.Fatalf("%d rows, want 20", len(rows))
	}
	if rows[0].Name != "agent-01" || rows[19].Name != "agent-20" {
		t.Errorf("order: first %q last %q, want newest (agent-01) first", rows[0].Name, rows[19].Name)
	}
	if rows[0].State != workspace.EndedFinished || rows[0].Age == "" {
		t.Errorf("row = %+v, want how it ended and an age", rows[0].AgentRow)
	}
}

func TestRecentEnterShowsTheRecord(t *testing.T) {
	e := newDeskEnv(t)
	seedHistory(t, e, 2)
	e.m.agents.History().Open = true
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt(recentRows(e.m)[0].Key)
	press(e.m, "enter")
	if strings.Contains(e.m.notice, "Select a Claude Code session") {
		t.Errorf("enter on a record fell into the session actions: %q", e.m.notice)
	}
	pane := ansi.Strip(e.m.agents.Detail(60, 20))
	for _, want := range []string{"agent-01", "Project", "Arbor", "claude", "worktree-x", "Files changed", "Looks fine", "Ran for", "30 minutes"} {
		if !strings.Contains(pane, want) {
			t.Errorf("detail lacks %q:\n%s", want, pane)
		}
	}
}

func TestRecentEnterOnHeadingTogglesIt(t *testing.T) {
	e := newDeskEnv(t)
	seedHistory(t, e, 2)
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt("head:" + agentsview.RecentKey)
	press(e.m, "enter")
	if len(recentRows(e.m)) != 2 {
		t.Fatal("enter on the heading did not open Recent")
	}
	press(e.m, "enter")
	if len(recentRows(e.m)) != 0 {
		t.Error("enter on the open heading did not close Recent")
	}
	if pane := ansi.Strip(e.m.agents.Detail(60, 10)); !strings.Contains(pane, "Recent") {
		t.Errorf("heading detail = %q", pane)
	}
}

func TestRecentDayRollover(t *testing.T) {
	e := newDeskEnv(t)
	seedHistory(t, e, 2)
	if len(e.m.agents.History().Today) != 2 {
		t.Fatal("seed not loaded")
	}
	tomorrow := time.Now().Add(48 * time.Hour)
	e.m.agents.Inner().Now = func() time.Time { return tomorrow }
	e.m.agents.FlushHistory()
	if len(e.m.agents.History().Today) != 0 {
		t.Errorf("yesterday's records are still listed: %+v", e.m.agents.History().Today)
	}
	for _, k := range rowKeys(e.m) {
		if k == "head:"+agentsview.RecentKey {
			t.Error("Recent is shown on a day with no records")
		}
	}
}

func TestRecentFitsAt80x24(t *testing.T) {
	e := newDeskEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 24})
	seedHistory(t, e, 25)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "working", "busy"))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	checkScreen(t, e.m.View(), 80, 24)
	e.m.agents.History().Open = true
	e.m.agents.PointAgentsAt(recentRows(e.m)[19].Key)
	checkScreen(t, e.m.View(), 80, 24)
}

func TestVerdictText(t *testing.T) {
	for _, c := range []struct{ role, findings, want string }{
		{"Reviewer", "## Two problems\nbody", "Reviewer ran"},
		{"Reviewer", `[{"title":"a"},{"title":"b"},{"title":"c"}]`, "Reviewer: 3 findings"},
		{"Strict", `{"findings":[{"x":1}]}`, "Strict: 1 finding"},
		{"", "", "Reviewer ran"},
		{"Strict", `{"findings":[]}`, "Strict: 0 findings"},
	} {
		if got := agentsview.VerdictText(c.role, c.findings); got != c.want {
			t.Errorf("agentsview.VerdictText(%q, %q) = %q, want %q", c.role, c.findings, got, c.want)
		}
	}
}

func TestVerdictOnlyForWorktreesAndOnlyOnce(t *testing.T) {
	e := newDeskEnv(t)
	e.m.review = &review.State{Phase: review.Shown, Role: workspace.Role{Name: "R"}, Target: review.Target{Dir: e.a.Path, Branch: "main"}, Findings: "x"}
	e.m.agents.CaptureVerdict()
	if len(e.m.agents.History().Verdicts) != 0 {
		t.Errorf("a review of the main folder was kept: %v", e.m.agents.History().Verdicts)
	}
	wt := filepath.Join(e.a.Path, ".claude", "worktrees", "w1")
	e.m.review = &review.State{Phase: review.Shown, Role: workspace.Role{Name: "R"}, Target: review.Target{Dir: wt, Branch: "b1"}, Findings: "x"}
	e.m.agents.CaptureVerdict()
	if got := e.m.agents.History().Verdicts[agentsview.VerdictKey{Dir: wt, Branch: "b1"}]; got != "R ran" {
		t.Errorf("verdict = %q", got)
	}
	e.m.agents.HandleHistoryDone(agentsview.HistoryDoneMsg{Rec: workspace.HistoryRecord{Name: "a", Ended: time.Now()}, Dir: wt})
	e.m.agents.CaptureVerdict() // the same review again must not bring it back
	if len(e.m.agents.History().Verdicts) != 0 {
		t.Errorf("the line outlived the record: %v", e.m.agents.History().Verdicts)
	}
}

// ---- background sessions, hiccups, one record per life ----

func TestHistoryHiccupWritesNothingAndRealVanishWritesOnce(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(working("ag000001", "bgjob", e.a.Path), working("bg000002", "other", e.a.Path))
	e.poll(t)
	other := working("bg000002", "other", e.a.Path)
	e.listing(other)
	settle(e.m, e.poll(t)) // missing for one poll
	e.listing(working("ag000001", "bgjob", e.a.Path), other)
	for i := 0; i < agentsview.MissesToRemove+1; i++ {
		settle(e.m, e.poll(t))
	}
	if recs := todaysRecords(t, e); len(recs) != 0 {
		t.Fatalf("a one-poll hiccup wrote %+v", recs)
	}
	e.listing(other)
	for i := 0; i < agentsview.MissesToRemove+2; i++ {
		settle(e.m, e.poll(t))
	}
	recs := todaysRecords(t, e)
	if len(recs) != 1 || recs[0].HowItEnded != workspace.EndedVanished {
		t.Fatalf("records = %+v, want one vanished", recs)
	}
}

func TestHistoryOneRecordPerLife(t *testing.T) {
	e := newDeskEnv(t)
	keep := working("bg000002", "other", e.a.Path)
	e.listing(working("ag000001", "bgjob", e.a.Path), keep)
	e.poll(t)
	// finished, then vanishes: one record
	e.listing(finished("ag000001", "bgjob", e.a.Path), keep)
	settle(e.m, e.poll(t))
	e.listing(keep)
	for i := 0; i < agentsview.MissesToRemove+1; i++ {
		settle(e.m, e.poll(t))
	}
	if recs := todaysRecords(t, e); len(recs) != 1 {
		t.Fatalf("finish then vanish wrote %d records, want 1", len(recs))
	}
	// the same agent works again, finishes again: a second life, a second record
	e.listing(working("ag000001", "bgjob", e.a.Path), keep)
	e.poll(t)
	e.poll(t)
	e.listing(finished("ag000001", "bgjob", e.a.Path), keep)
	settle(e.m, e.poll(t))
	if recs := todaysRecords(t, e); len(recs) != 2 {
		t.Fatalf("a new life wrote %d records in all, want 2", len(recs))
	}
}

func TestHistoryTerminalSessionsGetNoRecord(t *testing.T) {
	e := newDeskEnv(t)
	term := interactive("i0000009", "mine", e.a.Path, 999, "working", "busy") // not in tmux
	e.listing(term, working("bg000002", "other", e.a.Path))
	e.poll(t)
	e.listing(interactive("i0000009", "mine", e.a.Path, 999, "done", "idle"), working("bg000002", "other", e.a.Path))
	settle(e.m, e.poll(t))
	if recs := todaysRecords(t, e); len(recs) != 0 {
		t.Errorf("an own-terminal session got %+v", recs)
	}
}

func TestRecentCOnARecordSaysItIsFinished(t *testing.T) {
	e := newDeskEnv(t)
	seedHistory(t, e, 1)
	e.m.agents.History().Open = true
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt(recentRows(e.m)[0].Key)
	pressC(e.m)
	if e.m.notice != "That is a finished agent" || e.m.agentPickerOpen() {
		t.Errorf("notice = %q, picker open = %v", e.m.notice, e.m.agentPickerOpen())
	}
}

func TestRecordKeysAreUniqueForSameNameSameMoment(t *testing.T) {
	at := time.Now()
	keys := agentsview.RecordKeys([]workspace.HistoryRecord{{Name: "a", Ended: at}, {Name: "a", Ended: at}, {Name: "b", Ended: at}})
	if keys[0] == keys[1] || keys[1] == keys[2] {
		t.Errorf("keys collide: %v", keys)
	}
}

func TestRecentShowsAFullFileCountAsPlus(t *testing.T) {
	e := newDeskEnv(t)
	rec := workspace.HistoryRecord{Name: "big", Branch: "b", Files: agentsview.HistoryMaxFiles, Ended: e.m.agents.HistoryNow(), HowItEnded: workspace.EndedFinished}
	e.m.agents.History().Day = today(e.m)
	e.m.agents.History().Today = []workspace.HistoryRecord{rec}
	e.m.agents.History().Open = true
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt(recentRows(e.m)[0].Key)
	if pane := ansi.Strip(e.m.agents.Detail(60, 20)); !strings.Contains(pane, "500+") {
		t.Errorf("detail = %s", pane)
	}
}
