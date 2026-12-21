package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The stale-brief nudge and the two lead flags (leadkeep.go): typed only when
// the brief is stale AND the lead worked since it changed, at most once a
// day, never while an autopilot run owns the lead, never at a busy lead or a
// box with text in it; the flags in the inbox.

// sentText is one message the fake typing path was given.
type sentText struct {
	pane, text string
}

// fakeSend records the checked path's calls; fail, when set, is what it
// answers (nothing typed).
type fakeSend struct {
	mu   sync.Mutex
	sent []sentText
	fail error
}

func (f *fakeSend) send(_ context.Context, t autopilot.Target, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	f.sent = append(f.sent, sentText{t.Pane, text})
	return nil
}

func (f *fakeSend) all() []sentText {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sentText(nil), f.sent...)
}

// leadEnv is the one screen with "boss", idle in its own tmux session, the
// lead of the project, whose brief exists; the typing path is a fake.
type leadEnv struct {
	*deskEnv
	clock      *stepClock
	send       *fakeSend
	transcript string
	brief      string
}

func newLeadEnv(t *testing.T) *leadEnv {
	t.Helper()
	e := newDeskEnv(t)
	e.listing(fakeSession{ID: "ag000010", Name: "boss", Cwd: e.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-boss"})
	e.poll(t)
	m := e.m
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.showViewRaw(common.ViewAgents)
	clock := withClock(m)
	selectAgent(t, m, "boss")
	command(m, "lead")
	if lead := m.agents.LeadOf(e.a.ID); lead != "boss" {
		t.Fatalf("lead %q (notice %q)", lead, m.notice)
	}
	l := &leadEnv{deskEnv: e, clock: clock, send: &fakeSend{}, brief: m.ws.BriefPath(e.a.ID)}
	m.leadSendFn = l.send.send
	m.leadKeep.live = true
	dir := e.a.Path
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	l.transcript = filepath.Join(e.userHome, ".claude", "projects", crew.Slug(dir), "sess-boss.jsonl")
	if err := os.MkdirAll(filepath.Dir(l.transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.transcript, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l.setTimes(t, 3*24*time.Hour, 4*24*time.Hour) // an old brief, quiet since
	return l
}

// setTimes sets how long ago the brief changed and the transcript was written.
func (l *leadEnv) setTimes(t *testing.T, briefAgo, workedAgo time.Duration) {
	t.Helper()
	now := l.clock.now()
	if _, err := os.Stat(l.brief); err != nil {
		t.Fatalf("no brief: %v", err)
	}
	b, w := now.Add(-briefAgo), now.Add(-workedAgo)
	if err := os.Chtimes(l.brief, b, b); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(l.transcript, w, w); err != nil {
		t.Fatal(err)
	}
}

// tick runs one read of the leads (and its nudges) to the end.
func (l *leadEnv) tick(t *testing.T) {
	t.Helper()
	l.clock.jump(leadKeepEvery + time.Second)
	l.m.leadKeep.busy = false // a poll's own commands (a read it started) are not run in these tests
	cmd := l.m.leadKeepTick()
	if cmd == nil {
		t.Fatalf("no read of the leads started")
	}
	l.m.Update(cmd())
}

func (l *leadEnv) flag(prefix string) (inboxview.Item, bool) {
	for _, it := range l.m.inboxItems() {
		if strings.HasPrefix(it.ID, prefix) {
			return it, true
		}
	}
	return inboxview.Item{}, false
}

func TestTheBriefNudgeNeedsAStaleBriefAndWorkSinceItChanged(t *testing.T) {
	l := newLeadEnv(t)
	m := l.m
	l.tick(t)
	if got := l.send.all(); len(got) != 0 {
		t.Fatalf("nudged a lead that did not work since its brief changed: %v", got)
	}
	if _, ok := l.flag("brief:"); ok {
		t.Error("a flag for a quiet lead")
	}
	// Young brief, worked since: not stale yet.
	l.setTimes(t, 24*time.Hour, time.Hour)
	l.tick(t)
	if got := l.send.all(); len(got) != 0 {
		t.Fatalf("nudged about a one-day-old brief: %v", got)
	}
	// Old brief, worked an hour ago: one nudge, with the brief's path and age.
	l.setTimes(t, 3*24*time.Hour, time.Hour)
	l.tick(t)
	got := l.send.all()
	if len(got) != 1 || got[0].text != inboxview.NudgeText(l.brief, 3) || !strings.Contains(got[0].text, l.brief) {
		t.Fatalf("nudges %v", got)
	}
	if !strings.HasPrefix(got[0].text, "Arbor: your brief (") || !strings.Contains(got[0].text, "has not changed in 3 days while you have been working. Please update it now: goal, decided, in flight, open questions, under 40 lines; replace stale lines.") {
		t.Errorf("text %q", got[0].text)
	}
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if !strings.Contains(string(data), "nudged") {
		t.Errorf("no log line:\n%s", data)
	}
	it, ok := l.flag("brief:")
	if !ok || it.Kind != inboxview.KindFlag || it.Short != "boss's brief is 3 days old" || !strings.HasPrefix(it.Line, "nudged at ") {
		t.Fatalf("flag %+v %v", it, ok)
	}
	// The same day: no second nudge, the flag stays.
	l.clock.jump(5 * time.Hour)
	l.tick(t)
	if got := l.send.all(); len(got) != 1 {
		t.Fatalf("a second nudge the same day: %v", got)
	}
	if _, ok := l.flag("brief:"); !ok {
		t.Error("the flag went before the brief changed")
	}
	// x dismisses it until the brief changes.
	m.inbox.Open = true
	m.inbox.Point(it.ID)
	if cmd := pressCmd(m, "x"); cmd != nil {
		cmd()
	}
	if _, ok := l.flag("brief:"); ok {
		t.Error("x did not dismiss the flag")
	}
	m.inbox.Open = false
	// The next day: a second nudge.
	l.clock.jump(24 * time.Hour)
	l.setTimes(t, 4*24*time.Hour, time.Hour)
	l.tick(t)
	if got := l.send.all(); len(got) != 2 {
		t.Fatalf("no nudge the next day: %v", got)
	}
	// The brief changed: no flag.
	l.setTimes(t, time.Minute, time.Minute)
	l.tick(t)
	if _, ok := l.flag("brief:"); ok {
		t.Error("a flag after the brief changed")
	}
	// Off in Settings: nothing.
	m.keys.settings.LeadBriefStaleDays = -1
	l.clock.jump(48 * time.Hour)
	l.setTimes(t, 10*24*time.Hour, time.Hour)
	l.tick(t)
	if got := l.send.all(); len(got) != 2 {
		t.Errorf("nudged with the row off: %v", got)
	}
	if _, ok := l.flag("brief:"); ok {
		t.Error("a flag with the row off")
	}
}

// A lead that is not idle is not typed into; a failed try is tried again
// later that day.
func TestTheBriefNudgeWaitsForAnIdleLead(t *testing.T) {
	l := newLeadEnv(t)
	l.setTimes(t, 3*24*time.Hour, time.Hour)
	l.listing(working("ag000010", "boss", l.a.Path))
	l.poll(t)
	l.tick(t)
	if got := l.send.all(); len(got) != 0 {
		t.Fatalf("typed into a working lead: %v", got)
	}
	if it, ok := l.flag("brief:"); !ok || !strings.HasPrefix(it.Line, "not nudged yet") {
		t.Errorf("flag %+v %v", it, ok)
	}
	l.listing(fakeSession{ID: "ag000010", Name: "boss", Cwd: l.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-boss"})
	l.poll(t)
	l.send.fail = errInputNotEmpty // the box holds the owner's text: nothing typed
	l.tick(t)
	if got := l.send.all(); len(got) != 0 {
		t.Fatalf("typed: %v", got)
	}
	l.send.fail = nil
	l.clock.jump(leadNudgeRetry)
	l.tick(t)
	if got := l.send.all(); len(got) != 1 {
		t.Fatalf("not tried again later: %v", got)
	}
}

// A nudge whose paste step failed may be in the lead's box: it is not tried
// again that day.
func TestTheBriefNudgeIsNotRetriedAfterAFailedPaste(t *testing.T) {
	l := newLeadEnv(t)
	l.setTimes(t, 3*24*time.Hour, time.Hour)
	l.listing(fakeSession{ID: "ag000010", Name: "boss", Cwd: l.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-boss"})
	l.poll(t)
	l.send.fail = fmt.Errorf("tmux timed out: %w", tmuxdesk.ErrPasteTried)
	l.tick(t)
	l.send.fail = nil
	l.clock.jump(leadNudgeRetry)
	l.tick(t)
	if got := l.send.all(); len(got) != 0 {
		t.Errorf("tried again after a paste that may have landed: %v", got)
	}
}

// While an autopilot run owns the lead, the nudge never types into it.
func TestTheBriefNudgeLeavesAnAutopilotRunAlone(t *testing.T) {
	l := newLeadEnv(t)
	l.setTimes(t, 3*24*time.Hour, time.Hour)
	var row agentsview.RestartRow
	for _, r := range l.m.leadRows() {
		row = r
	}
	st := autopilot.State{Target: autopilot.Target{Name: "boss", Session: row.TmuxName, Pane: row.Pane, Cwd: row.Cwd, ProjectID: row.ProjectID},
		ProjectID: row.ProjectID, Goal: "go on", Log: filepath.Join(row.Cwd, ".arbor-autopilot", "x.md")}
	if _, err := (autopilot.Store{Home: l.m.ws.Home()}).Start(st, time.Now()); err != nil {
		t.Fatal(err)
	}
	l.tick(t)
	if got := l.send.all(); len(got) != 0 {
		t.Fatalf("typed into the autopilot's agent: %v", got)
	}
}

// Through the real checked path (a fake tmux desk): a busy screen or text in
// the box types nothing and records no nudge; an idle, empty box gets it.
func TestTheBriefNudgeGoesThroughTheCheckedPaste(t *testing.T) {
	now := time.Now()
	setup := func(t *testing.T) (*workspace.Workspace, string) {
		ws := workspace.Open(t.TempDir())
		brief := ws.BriefPath("p1")
		if err := os.MkdirAll(filepath.Dir(brief), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(brief, []byte("# Brief\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := now.Add(-3 * 24 * time.Hour)
		if err := os.Chtimes(brief, old, old); err != nil {
			t.Fatal(err)
		}
		return ws, brief
	}
	mem := map[string]time.Time{workspace.ActivityKey("p1", "lead"): now.Add(-time.Hour)}
	seen := []inboxview.LeadSeen{{Key: "k", Name: "lead", TmuxName: "lead", ProjectID: "p1", Project: "proj"}}
	targets := map[string]leadTarget{"k": {target: autopilotTestTarget, usable: true, idle: true}}
	key := workspace.LeadNudgeKey("p1", "lead")
	for name, screen := range map[string]string{
		"text in the box": claudeTyped("let me think about"),
		"working":         claudeEmpty + "✻ Working (3s · esc to interrupt)\n",
	} {
		ws, _ := setup(t)
		d, log := autopilotDesk(t, screen)
		out := leadKeepRun(ws, seen, targets, mem, "", now, 2, newAutopilotSender(d).Send)
		if typed := autopilotTyped(t, log); len(typed) != 0 || len(out.events) != 0 {
			t.Errorf("%s: typed %q, events %v", name, typed, out.events)
		}
		// The day's try was recorded before typing, and the failure leaves
		// one retry after the wait.
		n, _ := ws.LeadNudges()
		if rec := n[key]; rec.Claimed.IsZero() || !rec.At.IsZero() || rec.Failed.IsZero() {
			t.Errorf("%s: record %+v", name, rec)
		}
		d2, log2 := autopilotDesk(t, screen)
		leadKeepRun(ws, seen, targets, mem, "", now.Add(time.Minute), 2, newAutopilotSender(d2).Send)
		if calls := autopilotTyped(t, log2); len(calls) != 0 {
			t.Errorf("%s: retried before the wait: %q", name, calls)
		}
	}
	ws, brief := setup(t)
	text := inboxview.NudgeText(brief, 3)
	d, log := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(text))
	out := leadKeepRun(ws, seen, targets, mem, "", now, 2, newAutopilotSender(d).Send)
	typed := autopilotTyped(t, log)
	if len(out.events) != 1 || len(typed) != 2 || typed[1] != "send-keys -t %7 Enter" {
		t.Fatalf("typed %q, events %v", typed, out.events)
	}
	if n, _ := ws.LeadNudges(); n[key].At.IsZero() {
		t.Error("the nudge was not recorded")
	}
	// Never a second one that day, even after the retry wait.
	d3, log3 := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(text))
	if out := leadKeepRun(ws, seen, targets, mem, "", now.Add(time.Hour), 2, newAutopilotSender(d3).Send); len(out.events) != 0 || len(autopilotTyped(t, log3)) != 0 {
		t.Errorf("a second nudge the same day: %v", out.events)
	}
	// A lead a close holds (in any window) is left alone.
	ws2, _ := setup(t)
	if err := ws2.ClaimClose(workspace.CloseKey("p1", "lead"), workspace.CloseClaim{Token: "x", Session: "lead", Pane: "%7", Until: time.Now().Add(time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	d4, log4 := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(text))
	if out := leadKeepRun(ws2, seen, targets, mem, "", now, 2, newAutopilotSender(d4).Send); len(out.events) != 0 || len(autopilotTyped(t, log4)) != 0 {
		t.Errorf("nudged a lead being closed: %v", out.events)
	}
}

// A lead that came back as name-2 keeps its record: no second nudge that day.
func TestTheBriefNudgeRecordFollowsThePlainName(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	now := time.Now()
	if ok, _ := ws.ClaimLeadNudge(inboxview.NudgeKey(inboxview.LeadSeen{ProjectID: "p1", Name: "boss", Plain: "boss"}), now, leadNudgeEvery, leadNudgeRetry); !ok {
		t.Fatal("claim")
	}
	again := inboxview.LeadSeen{ProjectID: "p1", Name: "boss-2", Plain: tmuxdesk.PlainName("boss-2")}
	if ok, _ := ws.ClaimLeadNudge(inboxview.NudgeKey(again), now.Add(time.Hour), leadNudgeEvery, leadNudgeRetry); ok {
		t.Error("boss-2 got a second nudge the same day")
	}
}

func TestANudgeOfLeadArb97LeavesLeadArbsRecordAlone(t *testing.T) {
	l := newLeadEnv(t)
	m := l.m
	delete(fixtureHosts[l.deskEnv], "ag000010")
	l.listing(fakeSession{ID: "ag000010", Name: "arb-97", Cwd: l.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-boss"})
	l.poll(t)
	m.tv.ClaudeNodeFor("ag000010").AskedName = "arb-97"
	if err := m.ws.SetProjectLead(l.a.ID, "arb-97"); err != nil {
		t.Fatal(err)
	}
	l.poll(t)
	if lead := m.agents.LeadOf(l.a.ID); lead != "arb-97" {
		t.Fatalf("lead %q (notice %q)", lead, m.notice)
	}
	l.setTimes(t, 3*24*time.Hour, time.Hour)
	arbKey := workspace.LeadNudgeKey(l.a.ID, "arb")
	now := l.clock.now()
	if ok, _ := m.ws.ClaimLeadNudge(arbKey, now, leadNudgeEvery, leadNudgeRetry); !ok {
		t.Fatal("claim")
	}
	before, _ := m.ws.LeadNudges()
	l.tick(t)
	if got := l.send.all(); len(got) != 1 {
		t.Fatalf("arb-97 was not nudged: %v", got)
	}
	after, _ := m.ws.LeadNudges()
	if after[arbKey] != before[arbKey] {
		t.Errorf("arb's record changed: %+v to %+v", before[arbKey], after[arbKey])
	}
	if rec := after[workspace.LeadNudgeKey(l.a.ID, "arb-97")]; rec.At.IsZero() {
		t.Errorf("no record for arb-97: %+v", after)
	}
}

// The context flag: from the status line's figure for the lead's own
// conversation, at 80% or more; none without a figure.
func TestTheContextFlag(t *testing.T) {
	l := newLeadEnv(t)
	l.tick(t)
	if _, ok := l.flag("context:"); ok {
		t.Fatal("a context flag with no figure")
	}
	if _, err := l.m.ws.SaveContextFigure("sess-boss", 0.6, time.Now()); err != nil {
		t.Fatal(err)
	}
	l.tick(t)
	if _, ok := l.flag("context:"); ok {
		t.Fatal("a context flag at 60%")
	}
	if _, err := l.m.ws.SaveContextFigure("sess-boss", 0.86, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	l.tick(t)
	it, ok := l.flag("context:")
	if !ok || it.Short != "boss's context is nearly full" || it.Line != ":close" || it.Kind != inboxview.KindFlag {
		t.Fatalf("flag %+v %v", it, ok)
	}
	l.m.inbox.Open = true
	if screen := oneScreenText(l.m); !strings.Contains(screen, "boss's context is nearly full · :close") {
		t.Errorf("the inbox does not show it:\n%s", screen)
	}
	if len(l.send.all()) != 0 {
		t.Error("the context flag typed something")
	}
}
