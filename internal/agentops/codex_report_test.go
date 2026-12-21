package agentops

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	reportedA = "0199a2b3-c4d5-7e6f-8a9b-00000000000a"
	reportedB = "0199a2b3-c4d5-7e6f-8a9b-00000000000b"
	reportedC = "0199a2b3-c4d5-7e6f-8a9b-00000000000c"
)

const notYetWords = "Arbor doesn't know which Codex conversation it is in yet: the agent tells Arbor once it has finished its first turn"

const ownNotifyWords = "Arbor can't tell which Codex conversation is this agent's when the folder is shared: Arbor added no notify of its own to this start because it could not be certain which Codex notify setting of yours Codex would use (one in a profile, in a managed, system or project config file, a value Arbor can't pass on exactly, or the Computer Use line with a Codex version Arbor can't tell), so yours runs as it is"

// reportingStart gives n the report a start of Arbor's gives a Codex agent,
// as its record keeps it, with no turn finished yet.
func reportingStart(t *testing.T, r *foldRig, n *tree.Node) {
	t.Helper()
	name, key, err := workspace.NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.h.ws.OpenTurnReport(name, key); err != nil {
		t.Fatal(err)
	}
	n.ReportAs = name
	reportKeys[name] = key
}

// reportKeys are the secrets of the reports the tests' starts gave, by name:
// only the agent's program knows one, never its record.
var reportKeys = map[string]string{}

// turnDone is what arbor codex-turn keeps when n's agent finishes a turn in
// conversation id.
func turnDone(t *testing.T, r *foldRig, n *tree.Node, id string) {
	t.Helper()
	if err := r.h.ws.SaveTurnReport(n.ReportAs, reportKeys[n.ReportAs], id, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// folderCodex makes a Codex agent Arbor started in the project folder.
func folderCodex(t *testing.T, r *foldRig, n *tree.Node, name, pane string, pid int) RestartRow {
	t.Helper()
	n.AgentRuntime, n.ClaudeID, n.ClaudeName, n.LiveKey, n.Kept = tree.RuntimeCodex, name, name, "codex:"+name, true
	n.ClaudeCwd = r.repo
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: r.h.server, Session: name, ID: pane, First: tracking.Proc{PID: pid, Start: "S"}}, At: time.Now()})
	if r.h.sources == nil {
		r.h.sources = map[string]SideSource{}
	}
	r.h.sources[n.LiveKey] = SideSource{Folder: r.repo, ListedPane: pane}
	return RestartRow{Key: "codex:" + name, Name: name, Project: "Proj", Runtime: tree.RuntimeCodex, State: "idle", ListID: name,
		Cwd: r.repo, TmuxName: name, Pane: pane, PID: pid, ProcStart: "S"}
}

func twoInTheFolder(t *testing.T) (*foldRig, string, *tree.Node, *tree.Node, []RestartRow) {
	t.Helper()
	home := codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	a := r.parent
	b, err := r.h.tree.AddAgentNode(tree.RootID, "other", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	rows := []RestartRow{folderCodex(t, r, a, "par", "%3", 300), folderCodex(t, r, b, "que", "%4", 400)}
	reportingStart(t, r, a)
	reportingStart(t, r, b)
	codexThread(t, home, reportedA, r.repo, time.Minute)
	codexThread(t, home, reportedB, r.repo, 2*time.Minute)
	turnDone(t, r, a, reportedA)
	turnDone(t, r, b, reportedB)
	polled(r.h, codexListed("par", r.repo), codexListed("que", r.repo))
	syncTimes(r.st, 1)
	return r, home, a, b, rows
}

func TestTwoCodexAgentsInOneFolderEachKeepTheConversationTheyReported(t *testing.T) {
	r, _, a, b, rows := twoInTheFolder(t)
	if a.ResumeID != reportedA || b.ResumeID != reportedB || !a.ResumeReported || !b.ResumeReported {
		t.Fatalf("learned %q %v and %q %v", a.ResumeID, a.ResumeReported, b.ResumeID, b.ResumeReported)
	}
	if tracking.SharedFolderRefusal(a) != "" || BringBackRefusal(a) != "" {
		t.Errorf("refused: %q %q", tracking.SharedFolderRefusal(a), BringBackRefusal(a))
	}
	r.h.restartRows = rows
	r.beginRestart(t)
	if len(r.st.fold.Restart.Items) != 2 {
		t.Fatalf("items %v skipped %v", r.st.fold.Restart.Items, r.st.fold.Restart.Skipped)
	}
	r.press(t, "y")
	syncTimes(r.st, 1)
	got := map[string]resumeCall{}
	for _, c := range r.h.resumes {
		got[c.Name] = c
	}
	if c := got["par"]; c.ID != reportedA || c.Dir != r.repo || c.Runtime != tree.RuntimeCodex {
		t.Errorf("par resumed %+v", c)
	}
	if c := got["que"]; c.ID != reportedB || c.Dir != r.repo {
		t.Errorf("que resumed %+v", c)
	}
	if a.ResumeID != reportedA || b.ResumeID != reportedB || !a.ResumeReported || !b.ResumeReported {
		t.Errorf("after :restart %q %q", a.ResumeID, b.ResumeID)
	}
	a.StoppedByRestart = true
	it, why := r.st.restoreItemFor(a)
	if why != "" || it.Spec.ID != reportedA || it.Spec.Dir != r.repo || !it.Reported {
		t.Errorf("R: %q %+v", why, it)
	}
	a.StoppedByRestart = false
	if _, why := r.st.planPause(b, false); why != "" {
		t.Errorf("w: %q", why)
	}
}

func TestWPausesAndResumesACodexAgentInASharedFolderInItsReportedConversation(t *testing.T) {
	r, _, _, b, _ := twoInTheFolder(t)
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if !r.st.AgentFoldOpen() {
		t.Fatalf("no question: %q", r.h.notice)
	}
	r.press(t, "y")
	if !b.Paused || b.ResumeID != reportedB {
		t.Fatalf("paused %v in %q: %q", b.Paused, b.ResumeID, r.h.notice)
	}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != 1 || r.h.resumes[0].ID != reportedB || r.h.resumes[0].Dir != r.repo {
		t.Fatalf("resumes %v (notice %q)", r.h.resumes, r.h.notice)
	}
	if b.Paused || b.ResumeID != reportedB || !b.ResumeReported {
		t.Errorf("record %+v", b)
	}
}

func TestANewConversationInsideTheAgentMovesItsReportedOne(t *testing.T) {
	r, home, a, b, _ := twoInTheFolder(t)
	codexThread(t, home, reportedC, r.repo, 3*time.Minute)
	turnDone(t, r, a, reportedC)
	syncTimes(r.st, 1)
	if a.ResumeID != reportedC || b.ResumeID != reportedB {
		t.Fatalf("after /new: %q %q", a.ResumeID, b.ResumeID)
	}
	if id, why := r.st.conversationNow(a); id != reportedC || why != "" {
		t.Errorf("at a use: %q %q", id, why)
	}
}

func TestACodexAgentThatHasNotFinishedATurnIsRefusedHonestly(t *testing.T) {
	codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	row := folderCodex(t, r, r.parent, "par", "%3", 300)
	reportingStart(t, r, r.parent)
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 1)
	r.h.cursor = r.parent.ID
	drain(t, r.st, r.st.PauseOrResume())
	if r.st.AgentFoldOpen() || r.h.notice != "Not paused, as it could not be resumed later: "+notYetWords || r.parent.Paused {
		t.Errorf("w: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	run := r.st.planRestart([]RestartRow{row})
	if len(run.Items) != 0 || len(run.Skipped) != 1 || run.Skipped[0].Why != notYetWords {
		t.Errorf(":restart: %v %v", run.Items, run.Skipped)
	}
	if len(r.h.stopCalls) != 0 {
		t.Errorf("stopped %v", r.h.stopCalls)
	}
}

func TestAReportedConversationNotInTheAgentsFolderIsRefusedBeforeTheStop(t *testing.T) {
	home := codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	row := folderCodex(t, r, r.parent, "par", "%3", 300)
	reportingStart(t, r, r.parent)
	codexThread(t, home, reportedA, t.TempDir(), time.Minute)
	turnDone(t, r, r.parent, reportedA)
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 1)
	want := "Arbor can't find a Codex conversation of this agent's own: Codex has not reported one yet, or keeps none for it in this agent's folder, so Arbor will not resume one"
	r.h.restartRows = []RestartRow{row}
	run := r.st.planRestart(r.h.restartRows)
	if len(run.Items) != 0 || len(run.Skipped) != 1 || run.Skipped[0].Why != want {
		t.Errorf(":restart: %v %v", run.Items, run.Skipped)
	}
	r.h.cursor = r.parent.ID
	drain(t, r.st, r.st.PauseOrResume())
	if r.st.AgentFoldOpen() || !strings.HasSuffix(r.h.notice, want) || r.parent.Paused {
		t.Errorf("w: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	r.parent.StoppedByRestart = true
	if _, why := r.st.restoreItemFor(r.parent); !strings.Contains(why, want) {
		t.Errorf("R: %q", why)
	}
	if len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 || len(r.h.restores) != 0 {
		t.Errorf("stops %v resumes %v restores %v", r.h.stopCalls, r.h.resumes, r.h.restores)
	}
}

func TestTheirOwnNotifySettingKeepsTheSharedFolderRefusalAndSaysWhy(t *testing.T) {
	codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	row := folderCodex(t, r, r.parent, "par", "%3", 300)
	r.parent.ReportOwn = true
	if _, why := r.st.planPause(r.parent, false); why != ownNotifyWords {
		t.Errorf("w: %q", why)
	}
	run := r.st.planRestart([]RestartRow{row})
	if len(run.Skipped) != 1 || run.Skipped[0].Why != ownNotifyWords {
		t.Errorf(":restart: %v", run.Skipped)
	}
	r.parent.ResumeID, r.parent.StoppedByRestart = reportedA, true
	if why := BringBackRefusal(r.parent); why != "par: "+ownNotifyWords {
		t.Errorf("R: %q", why)
	}
}

func TestAnOlderCodexRecordInTheProjectFolderIsRefusedAsBefore(t *testing.T) {
	codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	folderCodex(t, r, r.parent, "par", "%3", 300)
	r.parent.ResumeID = reportedA
	if _, why := r.st.planPause(r.parent, false); why != sharedFolderWords {
		t.Errorf("w: %q", why)
	}
}

func TestAHandRunConversationInTheWorktreeIsNotTakenFromAnAgentThatReports(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	reportingStart(t, r, r.child)
	codexThread(t, home, "by-hand", r.cwt, time.Minute)
	polled(r.h, codexListed("add-b", r.cwt))
	syncTimes(r.st, 2)
	if r.child.ResumeID != "" {
		t.Fatalf("took %q", r.child.ResumeID)
	}
	if _, why := r.st.conversationOf(r.child); why != notYetWords {
		t.Errorf("why %q", why)
	}
	codexThread(t, home, reportedA, r.cwt, 2*time.Minute)
	turnDone(t, r, r.child, reportedA)
	syncTimes(r.st, 1)
	if r.child.ResumeID != reportedA {
		t.Fatalf("conversation %q", r.child.ResumeID)
	}
	if id, why := r.st.conversationNow(r.child); id != reportedA || why != "" {
		t.Errorf("two conversations in the worktree, one reported: %q %q", id, why)
	}
}

func TestTheRecordLearnsTheReportItsStartGave(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	name, key, err := workspace.NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.h.ws.OpenTurnReport(name, key); err != nil {
		t.Fatal(err)
	}
	e := codexListed("add-b", r.cwt)
	e.StartedHere, e.StartedPane, e.StartedPID, e.PID = true, r.child.Process.TmuxPane, r.child.Process.TmuxPID, r.child.Process.TmuxPID
	e.StartedReport = tmuxdesk.Report{Name: name, Key: key}
	polled(r.h, e)
	syncTimes(r.st, 1)
	if r.child.ReportAs != name || r.child.ReportOwn {
		t.Fatalf("record %q %v", r.child.ReportAs, r.child.ReportOwn)
	}
	codexThread(t, home, reportedA, r.cwt, time.Minute)
	if err := r.h.ws.SaveTurnReport(name, key, reportedA, time.Now()); err != nil {
		t.Fatal(err)
	}
	syncTimes(r.st, 1)
	if r.child.ResumeID != reportedA || !strings.Contains(strings.Join(r.h.events, "\n"), "(the agent reported it)") {
		t.Errorf("conversation %q, log %q", r.child.ResumeID, r.h.events)
	}
	saved := r.h.tree.Get(r.child.ID)
	if saved.ReportAs != name {
		t.Errorf("not kept on the record")
	}
	if err := tree.Save(filepath.Join(r.h.ws.Home(), "session.json"), r.h.tree.State()); err != nil {
		t.Fatal(err)
	}
	_ = filepath.WalkDir(r.h.ws.Home(), func(path string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return nil
		}
		if b, err := os.ReadFile(path); err == nil && strings.Contains(string(b), key) {
			t.Errorf("%s holds the report's key", path)
		}
		return nil
	})
}

func TestARecordWhoseConfigCouldNotBeReadSaysSo(t *testing.T) {
	codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	folderCodex(t, r, r.parent, "par", "%3", 300)
	e := codexListed("par", r.repo)
	e.StartedHere, e.StartedPane, e.StartedPID, e.PID = true, "%3", 300, 300
	e.StartedReport = tmuxdesk.Report{Own: true, Unread: true}
	polled(r.h, e)
	syncTimes(r.st, 1)
	if !r.parent.ReportOwn || !r.parent.ReportUnread {
		t.Fatalf("record own %v unread %v", r.parent.ReportOwn, r.parent.ReportUnread)
	}
	want := "Arbor can't tell which Codex conversation is this agent's when the folder is shared: Arbor could not read your Codex config for certain, so it did not add its own notify"
	if _, why := r.st.planPause(r.parent, false); why != want {
		t.Errorf("w: %q", why)
	}
}

func TestTheRecordLearnsItsOwnNotifySetting(t *testing.T) {
	codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	e := codexListed("add-b", r.cwt)
	e.StartedHere, e.StartedPane, e.StartedPID, e.PID = true, r.child.Process.TmuxPane, r.child.Process.TmuxPID, r.child.Process.TmuxPID
	e.StartedReport = tmuxdesk.Report{Own: true}
	polled(r.h, e)
	syncTimes(r.st, 1)
	if !r.child.ReportOwn || r.child.ReportAs != "" {
		t.Errorf("record %q %v", r.child.ReportAs, r.child.ReportOwn)
	}
}

func TestAStartAgainThatCouldNotSetUpItsReportLeavesTheRecordWithNone(t *testing.T) {
	home := codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	folderCodex(t, r, r.parent, "par", "%3", 300)
	reportingStart(t, r, r.parent)
	old, oldKey := r.parent.ReportAs, reportKeys[r.parent.ReportAs]
	codexThread(t, home, reportedA, r.repo, time.Minute)
	turnDone(t, r, r.parent, reportedA)
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 1)
	if r.parent.ResumeID != reportedA || !r.parent.ResumeReported {
		t.Fatalf("learned %q", r.parent.ResumeID)
	}
	e := codexListed("par", r.repo)
	e.StartedHere, e.StartedPane, e.StartedPID, e.PID = true, "%3", 300, 300
	e.StartedReport = tmuxdesk.Report{Missing: true}
	polled(r.h, e)
	syncTimes(r.st, 1)
	if r.parent.ReportAs != "" || r.parent.ResumeReported || r.parent.ReportOwn {
		t.Fatalf("record %q %v %v", r.parent.ReportAs, r.parent.ResumeReported, r.parent.ReportOwn)
	}
	if err := r.h.ws.SaveTurnReport(old, oldKey, reportedB, time.Now()); err != workspace.ErrTurnReportRefused {
		t.Errorf("a note for the old report: %v", err)
	}
	if _, why := r.st.planPause(r.parent, false); why != sharedFolderWords {
		t.Errorf("w: %q", why)
	}
}

func TestDeletingAReportingAgentRemovesItsReport(t *testing.T) {
	codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	folderCodex(t, r, r.parent, "par", "%3", 300)
	reportingStart(t, r, r.parent)
	name := r.parent.ReportAs
	turnDone(t, r, r.parent, reportedA)
	r.st.finishDelete(r.parent, "")
	if r.parent.ReportAs != "" || r.parent.ResumeReported {
		t.Errorf("record %q %v", r.parent.ReportAs, r.parent.ResumeReported)
	}
	if _, _, ok := r.h.ws.TurnReportOf(name); ok {
		t.Error("the report file is still there")
	}
}

func TestARecordWhoseReportIsGoneIsLeftWithNoneAtTheNextPoll(t *testing.T) {
	home := codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	folderCodex(t, r, r.parent, "par", "%3", 300)
	reportingStart(t, r, r.parent)
	codexThread(t, home, reportedA, r.repo, time.Minute)
	turnDone(t, r, r.parent, reportedA)
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 1)
	if !r.parent.ResumeReported {
		t.Fatal("no report learned")
	}
	r.h.ws.DropTurnReport(r.parent.ReportAs)
	syncTimes(r.st, 1)
	if r.parent.ReportAs != "" || r.parent.ResumeReported {
		t.Fatalf("record %q %v", r.parent.ReportAs, r.parent.ResumeReported)
	}
	if !strings.Contains(strings.Join(r.h.events, "\n"), "Agent \"par\""+LostReportWords) {
		t.Errorf("the log does not say what to do: %q", r.h.events)
	}
	if _, why := r.st.planPause(r.parent, false); why != sharedFolderWords {
		t.Errorf("w: %q", why)
	}
}

func newReport(t *testing.T, r *foldRig) string {
	t.Helper()
	name, key, err := workspace.NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.h.ws.OpenTurnReport(name, key); err != nil {
		t.Fatal(err)
	}
	reportKeys[name] = key
	return name
}

func resumedListing(r *foldRig, name, report string) AgentEntry {
	e := codexListed(name, r.repo)
	e.Pane, e.PanePID, e.PID = "%77", 7777, 7777
	e.StartedHere, e.StartedPane, e.StartedPID = true, "%77", 7777
	if report != "" {
		e.StartedReport = tmuxdesk.Report{Name: report, Key: reportKeys[report]}
	}
	return e
}

// reportingHost is the made-up host whose starts give a Codex agent the
// report next, as Arbor's desk does (tmuxdesk.TellReport).
type reportingHost struct {
	*fakeHost
	next tmuxdesk.Report
}

func (h *reportingHost) ResumePaused(ctx context.Context, runtime, id, dir, name string, skip bool) (string, string, int, bool, error) {
	tmuxdesk.TellReport(ctx, h.next)
	return h.fakeHost.ResumePaused(ctx, runtime, id, dir, name, skip)
}

func (h *reportingHost) ResumeAgent(ctx context.Context, runtime, id, dir, name string, skip bool) (string, string, int, error) {
	tmuxdesk.TellReport(ctx, h.next)
	return h.fakeHost.ResumeAgent(ctx, runtime, id, dir, name, skip)
}

func (h *reportingHost) RestoreAgent(ctx context.Context, spec RestoreSpec) (RestoreResult, error) {
	tmuxdesk.TellReport(ctx, h.next)
	return h.fakeHost.RestoreAgent(ctx, spec)
}

func pausedInTheFolder(t *testing.T) (*foldRig, *tree.Node, *tree.Node) {
	t.Helper()
	r, _, a, b, _ := twoInTheFolder(t)
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	r.press(t, "y")
	if !b.Paused {
		t.Fatalf("not paused: %q", r.h.notice)
	}
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 1)
	r.h.running = map[int]string{7777: "S7777"}
	return r, a, b
}

func codexRecordsNamed(r *foldRig, name string) []*tree.Node {
	var out []*tree.Node
	for _, n := range codexRecords(r) {
		if n.Title == name || n.ClaudeID == name || n.Process.TmuxSession == name {
			out = append(out, n)
		}
	}
	return out
}

func TestAPollDuringAResumeOfAReportingFolderAgentMakesNoSecondRecord(t *testing.T) {
	for _, withReport := range []bool{true, false} {
		r, _, b := pausedInTheFolder(t)
		report := newReport(t, r)
		listed := report
		if !withReport {
			listed = ""
		}
		old := b.ReportAs
		r.h.duringStart = func() {
			r.h.ws.DropTurnReport(old)
			polled(r.h, codexListed("par", r.repo), resumedListing(r, "que", listed))
			syncTimes(r.st, 1)
		}
		r.h.cursor = b.ID
		drain(t, r.st, r.st.PauseOrResume())
		r.h.duringStart = nil
		if b.Paused {
			t.Fatalf("report listed %v: not resumed: %q", withReport, r.h.notice)
		}
		polled(r.h, codexListed("par", r.repo), resumedListing(r, "que", report))
		syncTimes(r.st, 3)
		if recs := codexRecordsNamed(r, "que"); len(recs) != 1 {
			for _, x := range recs {
				t.Logf("record %s %q killed=%v paused=%v key=%q id=%q as=%q session=%q pid=%d", x.ID, x.Title, x.Status == tree.StatusKilled, x.Paused, x.LiveKey, x.ResumeID, x.ReportAs, x.Process.TmuxSession, x.Process.TmuxPID)
			}
			t.Fatalf("report listed %v: %d records of the agent (log %q)", withReport, len(recs), r.h.events)
		}
		if b.Status == tree.StatusKilled || b.ReportAs != report || b.ResumeID != reportedB || !b.ResumeReported {
			t.Errorf("report listed %v: record killed=%v as=%q (want %q) id=%q", withReport, b.Status == tree.StatusKilled, b.ReportAs, report, b.ResumeID)
		}
		if _, why := r.st.planPause(b, false); why != "" {
			t.Errorf("report listed %v: w: %q", withReport, why)
		}
	}
}

func TestWRightAfterAResumeOfAReportingFolderAgentAsksToPause(t *testing.T) {
	r, _, b := pausedInTheFolder(t)
	old, report := b.ReportAs, newReport(t, r)
	r.st.host = &reportingHost{fakeHost: r.h, next: tmuxdesk.Report{Name: report, Key: reportKeys[report]}}
	r.h.duringStart = func() { r.h.ws.DropTurnReport(old) }
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if b.Paused {
		t.Fatalf("not resumed: %q", r.h.notice)
	}
	if b.ReportAs != report {
		t.Errorf("the record keeps report %q, not the start's %q", b.ReportAs, report)
	}
	if _, why := r.st.planPause(b, false); why != "" {
		t.Errorf("w before any poll: %q", why)
	}
	polled(r.h, codexListed("par", r.repo), resumedListing(r, "que", ""))
	syncTimes(r.st, 1)
	if _, why := r.st.planPause(b, false); why != "" {
		t.Errorf("w after a poll that doesn't know the start yet: %q", why)
	}
	if recs := codexRecordsNamed(r, "que"); len(recs) != 1 {
		t.Errorf("%d records", len(recs))
	}
}

func TestAPollThatBeganBeforeAPauseMakesNoSecondRecordOfTheAgent(t *testing.T) {
	r, _, _, b, _ := twoInTheFolder(t)
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	began := time.Now()
	r.press(t, "y")
	if !b.Paused {
		t.Fatalf("not paused: %q", r.h.notice)
	}
	stopped := codexListed("que", r.repo)
	stopped.Pane, stopped.PanePID, stopped.PID = "%4", 400, 400
	polled(r.h, codexListed("par", r.repo), stopped)
	r.st.SyncClaudeNodes(began)
	if !b.Paused {
		t.Fatal("a poll that began before the pause took the paused agent off pause")
	}
	if recs := codexRecordsNamed(r, "que"); len(recs) != 1 {
		t.Fatalf("%d records of the paused agent after a poll that still lists it", len(recs))
	}
	r.h.running = map[int]string{7777: "S7777"}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	polled(r.h, codexListed("par", r.repo), resumedListing(r, "que", ""))
	syncTimes(r.st, 3)
	if recs := codexRecordsNamed(r, "que"); len(recs) != 1 || b.Paused || b.Status == tree.StatusKilled || b.ResumeID != reportedB {
		t.Fatalf("%d records; record paused %v killed %v in %q (log %q)", len(recs), b.Paused, b.Status == tree.StatusKilled, b.ResumeID, r.h.events)
	}
	r.h.sources[b.LiveKey] = SideSource{Folder: r.repo, ListedPane: "%77"}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if !r.st.AgentFoldOpen() || len(r.h.resumes) != 1 {
		t.Errorf("w after the resume: question %v, %d starts (notice %q)", r.st.AgentFoldOpen(), len(r.h.resumes), r.h.notice)
	}
}

func TestARestartWritesTheReportItsStartGaveInTheRecord(t *testing.T) {
	r, _, a, b, rows := twoInTheFolder(t)
	report := newReport(t, r)
	r.st.host = &reportingHost{fakeHost: r.h, next: tmuxdesk.Report{Name: report, Key: reportKeys[report]}}
	r.h.restartRows = rows[1:]
	r.h.cursor = b.ID
	r.beginRestart(t)
	r.press(t, "y")
	if b.ReportAs != report || b.ResumeID != reportedB || !b.ResumeReported || a.ReportAs == report {
		t.Errorf("after :restart: %q %q %v (other %q)", b.ReportAs, b.ResumeID, b.ResumeReported, a.ReportAs)
	}
}

func TestAResumeThatFailsAfterCodexStartedLeavesOneRecordAndNoSecondCopy(t *testing.T) {
	r, _, b := pausedInTheFolder(t)
	r.h.resumeErrByName = map[string]error{"que": errors.New("tmux answered late")}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if !b.Paused || len(r.h.resumes) != 1 {
		t.Fatalf("paused %v after %d starts: %q", b.Paused, len(r.h.resumes), r.h.notice)
	}
	polled(r.h, codexListed("par", r.repo), resumedListing(r, "que", ""))
	syncTimes(r.st, 2)
	recs := codexRecordsNamed(r, "que")
	if len(recs) != 1 || b.Paused || b.Status == tree.StatusKilled || b.LiveKey != "codex:que" {
		t.Fatalf("%d records; record paused %v killed %v key %q (log %q)", len(recs), b.Paused, b.Status == tree.StatusKilled, b.LiveKey, r.h.events)
	}
	r.h.sources[b.LiveKey] = SideSource{Folder: r.repo, ListedPane: "%77"}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != 1 {
		t.Errorf("a second w started another copy: %d starts (notice %q)", len(r.h.resumes), r.h.notice)
	}
}

func TestTheResumeOfAReportingAgentSaysWhatItChecks(t *testing.T) {
	r, _, b := pausedInTheFolder(t)
	said := ""
	r.h.duringStart = func() { said = r.h.notice }
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if said != "Resuming que... (checking that the Codex conversation it reported is still in Codex's folder)" {
		t.Errorf("while resuming: %q", said)
	}
}

// endedInTheFolder is twoInTheFolder with que's Codex quit on its own: the
// poll no longer lists it and its record ends.
func endedInTheFolder(t *testing.T) (*foldRig, *tree.Node) {
	t.Helper()
	r, _, _, b, _ := twoInTheFolder(t)
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 5)
	if b.Status != tree.StatusKilled || b.Paused || b.StoppedByRestart || b.ResumeID != reportedB {
		t.Fatalf("que after its Codex quit: status %v paused %v stopped %v id %q", b.Status, b.Paused, b.StoppedByRestart, b.ResumeID)
	}
	return r, b
}

func TestWOnACodexAgentThatQuitOnItsOwnStartsCodexInItsReportedConversation(t *testing.T) {
	r, b := endedInTheFolder(t)
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != 0 {
		t.Fatalf("w started %+v", r.h.resumes)
	}
	if len(r.h.restores) != 1 || r.h.restores[0].Runtime != tree.RuntimeCodex || r.h.restores[0].ID != reportedB || r.h.restores[0].Dir != r.repo {
		t.Fatalf("w restored %+v (notice %q)", r.h.restores, r.h.notice)
	}
	if b.Status == tree.StatusKilled || !strings.HasPrefix(r.h.notice, "Restored que") {
		t.Errorf("record status %v, notice %q", b.Status, r.h.notice)
	}
}

func TestWOnAnEndedCodexAgentWhoseConversationIsGoneRefusesAndStartsNothing(t *testing.T) {
	r, b := endedInTheFolder(t)
	b.ResumeID, b.ReportAs, b.ResumeReported = "0199a2b3-c4d5-7e6f-8a9b-0000000000ff", "", true
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != 0 || len(r.h.restores) != 0 {
		t.Errorf("started %+v %+v (notice %q)", r.h.resumes, r.h.restores, r.h.notice)
	}
	if !strings.Contains(r.h.notice, "que") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestROrRestartNeverStartsClaudeForAnEndedCodexAgent(t *testing.T) {
	r, b := endedInTheFolder(t)
	r.st.beginRestoreAll()
	if r.st.RestorePending() {
		t.Errorf("R offers an agent that ended on its own: %q", r.st.RestorePrompt())
	}
	r.h.restartRows = nil
	r.h.polled = true
	drain(t, r.st, r.st.BeginRestartOne("codex:que"))
	if len(r.h.resumes) != 0 || len(r.h.restores) != 0 || b.Status != tree.StatusKilled {
		t.Errorf(":restart que on the ended agent started %+v %+v (notice %q)", r.h.resumes, r.h.restores, r.h.notice)
	}
}

func TestACodexRunByHandUnderAPausedAgentsNameIsNotTakenForIt(t *testing.T) {
	r, _, b := pausedInTheFolder(t)
	byHand := codexListed("que", r.repo)
	byHand.Pane, byHand.PanePID, byHand.PID = "%88", 8888, 8888
	polled(r.h, codexListed("par", r.repo), byHand)
	syncTimes(r.st, 3)
	if !b.Paused || b.ResumeID != reportedB || b.Process.TmuxPane == "%88" {
		t.Fatalf("the paused agent: paused %v in %q, pane %q (log %q)", b.Paused, b.ResumeID, b.Process.TmuxPane, r.h.events)
	}
	var own *tree.Node
	for _, n := range codexRecordsNamed(r, "que") {
		if n != b {
			own = n
		}
	}
	if own == nil || own.Paused || own.ResumeID == reportedB {
		t.Fatalf("the session run by hand has no row of its own: %+v", own)
	}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if strings.Contains(r.h.notice, "can't confirm") {
		t.Errorf("w on the paused agent: %q", r.h.notice)
	}
}

func TestWHalfASecondAfterAResumeAsksToPauseBeforeAnyPollListsTheNewProcess(t *testing.T) {
	r, _, b := pausedInTheFolder(t)
	report := newReport(t, r)
	r.st.host = &reportingHost{fakeHost: r.h, next: tmuxdesk.Report{Name: report, Key: reportKeys[report]}}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if b.Paused || r.st.fold != nil {
		t.Fatalf("not resumed: %q", r.h.notice)
	}
	for _, stale := range []bool{false, true} {
		if stale {
			polled(r.h, codexListed("par", r.repo))
			syncTimes(r.st, 1)
		}
		r.h.notice = ""
		drain(t, r.st, r.st.PauseOrResume())
		if f := r.st.fold; f == nil || f.Mode != modePause {
			t.Fatalf("w right after the resume (a poll between: %v): %q", stale, r.h.notice)
		}
		r.st.closeFold()
	}
}
