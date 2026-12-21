package app

import (
	"context"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The inbox (inbox.go, internal/inboxview): Tab, its three groups, its count
// in the border, its keys and the reads behind it. Every test uses temp
// homes, the fake tmux and claude, and a fake gh (or none): nothing here
// reaches GitHub or opens a browser.

// stepClock is a clock that moves 200 ms per read (so panels count as seen)
// and can be jumped.
type stepClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *stepClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(200 * time.Millisecond)
	return c.t
}

func (c *stepClock) jump(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func withClock(m *Model) *stepClock {
	c := &stepClock{t: time.Unix(1_700_000_000, 0)}
	m.one.now = c.now
	return c
}

// tabFeed presses Tab and runs what it started (the flags read, the pull
// request read), as Bubbletea would.
func tabFeed(m *Model) {
	feed(m, pressCmd(m, "tab"))
	m.View()
}

// lineIndex is the first screen line holding text, -1 for none.
func lineIndex(screen, text string) int {
	for i, l := range strings.Split(screen, "\n") {
		if strings.Contains(l, text) {
			return i
		}
	}
	return -1
}

// fakeInboxData puts two pull requests and two flags in the inbox, as reads
// would have.
func fakeInboxData(m *Model, projectID, project string) {
	at := time.Unix(1_700_000_000, 0)
	m.inbox.TakePRs(inboxview.PRResult{At: at, PRs: []inboxview.PR{
		{Repo: "o/web", Number: 4, Title: "older pull request", Updated: at.Add(-3 * time.Hour), URL: "https://github.com/o/web/pull/4", ProjectID: projectID, Project: project},
		{Repo: "o/web", Number: 9, Title: "newer pull request", Updated: at.Add(-time.Hour), URL: "https://github.com/o/web/pull/9",
			Comment: "## Arbor review: 2 findings", CommentID: "c1", ProjectID: projectID, Project: project},
	}})
	m.inbox.TakeFlags([]inboxview.Item{
		{Kind: inboxview.KindFlag, ID: "flag:p:1", Key: "flag:p:1:failed:x", Title: "check 1 · old failure", Short: "check 1", Detail: "old failure", Line: "failed: the check failed", When: at.Add(-5 * time.Hour), Project: project},
		{Kind: inboxview.KindFlag, ID: "autopilot:r", Key: "autopilot:r:y", Title: "autopilot · lead", Short: "autopilot", Detail: "lead", Line: "stopped: 8am", When: at.Add(-30 * time.Minute), Project: project},
	}, "")
}

// ---- Tab ----

func TestTabSwitchesBetweenTheListAndTheInbox(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	list := oneScreenText(m)
	if !strings.Contains(list, "▸ other") || m.inbox.Open {
		t.Fatalf("the list is not showing:\n%s", list)
	}
	tabFeed(m)
	if !m.inbox.Open || !m.inboxShowing() {
		t.Fatal("Tab did not open the inbox")
	}
	in := oneScreenText(m)
	for _, want := range []string{"needs you · 1", "needy", "pull requests · 0", inboxview.NoteNoGH, "flags · 0", "nothing waiting", "Tab list", "welcome"} {
		if !strings.Contains(in, want) {
			t.Errorf("the inbox has no %q:\n%s", want, in)
		}
	}
	if strings.Contains(in, "▸ other") || strings.Contains(in, "bg-one") {
		t.Errorf("the list is still drawn in the inbox:\n%s", in)
	}
	press(m, "tab")
	if m.inbox.Open || !strings.Contains(oneScreenText(m), "▸ other") {
		t.Errorf("Tab did not go back to the list:\n%s", oneScreenText(m))
	}
	// Tab opens it again, and ? there lists the inbox's keys.
	press(m, "tab")
	if !m.inboxShowing() {
		t.Fatalf("Tab did not open the inbox (notice %q)", m.notice)
	}
	var help []string
	for _, k := range m.helpFor().Keys {
		help = append(help, k.Keys+" "+k.Does)
	}
	for _, want := range []string{"Tab back to the agent list", "x dismiss a flag or a pull request", "o open the pull request in the browser", "r reply to the agent"} {
		if !strings.Contains(strings.Join(help, "\n"), want) || m.helpFor().Title != "the inbox" {
			t.Errorf("? in the inbox has no %q: %q", want, help)
		}
	}
	press(m, "?")
	if s := oneScreenText(m); !strings.Contains(s, "back to the agent list") {
		t.Errorf("? did not open the inbox's list:\n%s", s)
	}
	press(m, "esc")
	press(m, "tab")
	named := false
	for _, k := range m.helpFor().Keys {
		named = named || k.Keys == "Tab" && strings.Contains(k.Does, "switch to the inbox")
	}
	if !named {
		t.Errorf("? on the list does not name Tab: %+v", m.helpFor().Keys)
	}
}

// Inside a text input or a panel Tab keeps doing what it did there: the
// inbox does not open (and, inside the inbox, it does not close).
func TestTabDoesNotFireInsideInputsAndPanels(t *testing.T) {
	cases := map[string]func(m *Model){
		"the palette line": func(m *Model) { press(m, ":") },
		"the usage panel":  func(m *Model) { command(m, "usage") },
		"the c picker":     func(m *Model) { press(m, "c") },
		"Settings":         func(m *Model) { press(m, ",") },
	}
	for name, open := range cases {
		m := oneSceneKeys(t, 120, 30).m // with settings, so , opens Settings
		open(m)
		m.View()
		if !m.oneOverlayOpen() && !m.line.open() && !m.agents.PickerOpen() {
			t.Fatalf("%s did not open", name)
		}
		press(m, "tab")
		if m.inbox.Open {
			t.Errorf("%s: Tab opened the inbox", name)
		}
	}
	// The reply box, on the list and in the inbox.
	for _, from := range []string{"list", "inbox"} {
		e := newInboxPreviewEnv(t, treeIdleScreen)
		if from == "inbox" {
			goView(e.m, common.ViewAgents)
			e.key("tab")
		} else {
			e.pick(t, "arbor-live-one")
		}
		feed(e.m, e.m.agentsAfterKey())
		e.key("r")
		if !e.m.agents.ReplyOpen() {
			t.Fatalf("%s: r did not open the reply box (notice %q)", from, e.m.notice)
		}
		e.m.View()
		e.key("tab")
		if !e.m.agents.ReplyOpen() || e.m.inbox.Open != (from == "inbox") {
			t.Errorf("%s: Tab in the reply box: box open %v, inbox open %v", from, e.m.agents.ReplyOpen(), e.m.inbox.Open)
		}
	}
	// The A digit wait: Tab ends it as any other key does, and opens nothing.
	e := newInboxPreviewEnv(t, treePermScreen)
	e.pick(t, "arbor-live-one")
	feed(e.m, e.m.agentsAfterKey())
	e.key("A")
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("A did not wait for a digit (notice %q)", e.m.notice)
	}
	e.m.View() // the options are on screen, so the next key counts
	e.key("tab")
	if e.m.inbox.Open || e.m.agents.AnswerModeOn() {
		t.Errorf("Tab after A: inbox %v, still waiting %v", e.m.inbox.Open, e.m.agents.AnswerModeOn())
	}
}

// ---- what is in it ----

func TestInboxShowsTheThreeGroupsInOrderNewestFirst(t *testing.T) {
	sc := oneScene(t, 160, 45)
	m := sc.m
	press(m, "tab") // its reads are not run: the data below is what they found
	fakeInboxData(m, sc.a.ID, sc.a.Name)
	s := oneScreenText(m)
	needs, prs, flags := lineIndex(s, "needs you · 1"), lineIndex(s, "pull requests · 2"), lineIndex(s, "flags · 2")
	if needs < 0 || !(needs < prs && prs < flags) {
		t.Fatalf("the groups are not in order (needs %d, prs %d, flags %d):\n%s", needs, prs, flags, s)
	}
	order := []int{lineIndex(s, "needy"), lineIndex(s, sc.a.Name+" #9"), lineIndex(s, sc.a.Name+" #4"), lineIndex(s, "autopilot · stopped"), lineIndex(s, "check 1 · failed")}
	for i := 1; i < len(order); i++ {
		if order[i-1] < 0 || order[i-1] >= order[i] {
			t.Errorf("items out of order %v:\n%s", order, s)
			break
		}
	}
	if !(needs < order[0] && order[0] < prs && prs < order[1] && order[2] < flags && flags < order[3]) {
		t.Errorf("an item is under the wrong heading:\n%s", s)
	}
	for _, want := range []string{"## Arbor review: 2 findings", "stopped: 8am", "failed: the check failed", sc.a.Name} {
		if !strings.Contains(s, want) {
			t.Errorf("the inbox has no %q:\n%s", want, s)
		}
	}
}

// The count is in the border in both views, and counts every item.
func TestInboxCountIsInTheBorderInBothViews(t *testing.T) {
	sc := oneScene(t, 160, 45)
	m := sc.m
	if top := strings.Split(oneScreenText(m), "\n")[0]; !strings.Contains(top, "arbor · 2 projects · 3 agents · inbox 1") {
		t.Errorf("the list's border: %q", top)
	}
	fakeInboxData(m, sc.a.ID, sc.a.Name)
	if top := strings.Split(oneScreenText(m), "\n")[0]; !strings.Contains(top, "· inbox 5") {
		t.Errorf("the list's border after the reads: %q", top)
	}
	press(m, "tab")
	if top := strings.Split(oneScreenText(m), "\n")[0]; !strings.Contains(top, "arbor · inbox 5") {
		t.Errorf("the inbox's border: %q", top)
	}
	narrow := oneScene(t, 80, 24) // a 30 column list keeps the count
	if top := strings.Split(oneScreenText(narrow.m), "\n")[0]; !strings.Contains(top, "inbox 1") {
		t.Errorf("the narrow list's border: %q", top)
	}
}

// ---- acting in place ----

// newInboxPreviewEnv is the preview desk with arbor-live-one waiting for an
// answer (it needs you), the one screen on.
func newInboxPreviewEnv(t *testing.T, screen string) *previewEnv {
	t.Helper()
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(screen) // what the agent's pane shows
	asking := interactive("i0000001", "x", e.a.Path, 500, "blocked", "waiting")
	asking.Waiting = "permission prompt"
	e.listing(asking,
		interactive("i0000002", "y", e.a.Path, 700, "working", "busy"),
		interactive("i0000003", "plain-terminal", e.a.Path, 900, "working", "busy"),
	)
	e.pollAndSettle(t)
	oneOnAt(e.m, 100, 30)
	feed(e.m, goView(e.m, common.ViewAgents)) // the selected agent's screen is read, as after any key
	// The poll took the start row's agent (arbor-bg) off the list: the new
	// start row has been on screen a while.
	settledScreen(e.m)
	return e
}

// fromInbox opens the inbox on the one screen; its cursor starts on the
// first item, arbor-live-one.
func fromInbox(t *testing.T, e *previewEnv) {
	t.Helper()
	goView(e.m, common.ViewAgents)
	e.m.agents.Inner().Cursor, e.m.agents.Inner().CursorKey = 0, ""
	e.key("tab")
	it, ok := e.m.inbox.Selected(e.m.inboxItems())
	if !ok || it.Title != "arbor-live-one" {
		t.Fatalf("the inbox's first item is %+v", it)
	}
}

// replyBuffer is the name of a reply's paste buffer.
var replyBuffer = regexp.MustCompile(`arbor-reply-[0-9]+-[0-9]+`)

// recShown is the pane swap that records which pane each show was for.
type recShown struct {
	*fakeShown
	shown []string
}

func (r *recShown) Toggle(_ context.Context, target tmuxdesk.Target, _ string) (tmuxdesk.Outcome, error) {
	r.shown = append(r.shown, target.PaneID)
	return tmuxdesk.Shown, nil
}

// r, A and a digit, and Enter on an inbox item do what they do on the list,
// to the same agent: the same typing into the same pane, the same show.
func TestInboxKeysReachTheSameAgentAsTheList(t *testing.T) {
	type result struct {
		sent  []string
		shown []string
	}
	run := func(fromList bool, screen string, keys func(e *previewEnv)) result {
		t.Setenv("FAKE_TMUX_CAPDIR", "") // the one screen of the env, not an earlier run's pasteScreens
		e := newInboxPreviewEnv(t, screen)
		e.inTmux(t, "desk")
		rec := &recShown{fakeShown: &fakeShown{}}
		e.m.agents.UseLiveSidebar(rec)
		if fromList {
			e.pick(t, "arbor-live-one")
		} else {
			fromInbox(t, e)
		}
		feed(e.m, e.m.agentsAfterKey()) // the selected agent's screen is read (pick may not have moved)
		keys(e)
		if !fromList && !e.m.inbox.Open {
			t.Error("the key closed the inbox")
		}
		sent := e.sent(t)
		for i := range sent { // a reply's paste buffer is named after the moment
			sent[i] = replyBuffer.ReplaceAllString(sent[i], "arbor-reply-N")
		}
		return result{sent: sent, shown: rec.shown}
	}
	same := func(what, screen string, keys func(e *previewEnv), check func(r result) bool) {
		list, inbox := run(true, screen, keys), run(false, screen, keys)
		if !check(list) {
			t.Fatalf("%s on the list did not do it: %+v", what, list)
		}
		if strings.Join(list.sent, "\n") != strings.Join(inbox.sent, "\n") || strings.Join(list.shown, ",") != strings.Join(inbox.shown, ",") {
			t.Errorf("%s: the list did %+v, the inbox %+v", what, list, inbox)
		}
	}
	same("A then 3", treePermScreen, func(e *previewEnv) {
		e.key("A")
		e.m.View()
		e.key("3")
	}, func(r result) bool { return len(r.sent) == 1 && strings.HasSuffix(r.sent[0], "-t %400 -l -- 3") })
	same("r and a reply", treeIdleScreen, func(e *previewEnv) {
		e.key("r")
		e.m.View()
		for _, ch := range "zz9" {
			e.key(string(ch))
		}
		e.m.View()
		e.pasteScreens(t, "\n────────────────────────────────\n❯ zz9\n────────────────────────────────\n  ? for shortcuts\n")
		e.key("enter")
	}, func(r result) bool { return strings.Contains(strings.Join(r.sent, "\n"), " -- zz9") })
	same("Enter", treeIdleScreen, func(e *previewEnv) { e.key("enter") }, func(r result) bool { return len(r.shown) == 1 && r.shown[0] == "%400" })
}

// r, A and Enter on what is not an agent that needs you say what they are
// for, and act on nothing; o opens only a pull request, from gh's address.
func TestInboxKeysOnOtherItems(t *testing.T) {
	sc := oneScene(t, 120, 40)
	m := sc.m
	var opened []string
	m.inboxOpener = func(_ context.Context, url string) error { opened = append(opened, url); return nil }
	press(m, "tab")
	fakeInboxData(m, sc.a.ID, sc.a.Name)
	m.inbox.Point("pr:o/web#9")
	for _, k := range []string{"r", "A"} {
		press(m, k)
		if !strings.Contains(m.notice, "answers an agent that needs you") || m.agents.ReplyOpen() || m.agents.AnswerModeOn() {
			t.Errorf("%s on a pull request: notice %q", k, m.notice)
		}
	}
	press(m, "enter")
	if !strings.Contains(m.notice, "has no lead running") {
		t.Errorf("Enter on a pull request of a project with no lead: %q", m.notice)
	}
	feed(m, pressCmd(m, "o"))
	if len(opened) != 1 || opened[0] != "https://github.com/o/web/pull/9" {
		t.Errorf("o opened %q", opened)
	}
	m.inbox.Point("flag:p:1")
	press(m, "o")
	if len(opened) != 1 || !strings.Contains(m.notice, "opens a pull request") {
		t.Errorf("o on a flag: opened %q, notice %q", opened, m.notice)
	}
	press(m, "enter")
	if !strings.Contains(m.notice, "not running any more") {
		t.Errorf("Enter on a flag with no agent: %q", m.notice)
	}
	m.inbox.Point("agent:" + m.inboxItems()[0].RowKey)
	press(m, "x")
	if !strings.Contains(m.notice, "leaves the inbox by itself") || len(m.inboxItems()) != 5 {
		t.Errorf("x on an agent that needs you: %q", m.notice)
	}
	press(m, "b") // a list row's key: used up here, it acts on nothing behind the inbox
	if !strings.Contains(m.notice, "Tab goes back") || m.tv.ConfirmOpen() || m.agents.PromptOpen() {
		t.Errorf("b in the inbox: %q", m.notice)
	}

	// o opens only this repository's github.com page of that pull request.
	for _, url := range []string{"https://evil.example/o/web/pull/9", "https://github.com/someone/else/pull/9", "https://github.com/o/web/pull/10", ""} {
		m.inbox.TakePRs(inboxview.PRResult{At: time.Unix(1_700_000_000, 0), PRs: []inboxview.PR{{Repo: "o/web", Number: 9, URL: url}}})
		m.inbox.Point("pr:o/web#9")
		feed(m, pressCmd(m, "o"))
		if len(opened) != 1 || !strings.Contains(m.notice, "no address") {
			t.Errorf("o on %q: opened %q, notice %q", url, opened, m.notice)
		}
	}
	m.inbox.TakePRs(inboxview.PRResult{At: time.Unix(1_700_000_000, 0), PRs: []inboxview.PR{{Repo: "O/Web", Number: 9, URL: "https://github.com/O/Web/pull/9"}}})
	m.inbox.Point("pr:O/Web#9")
	feed(m, pressCmd(m, "o"))
	if len(opened) != 2 || opened[1] != "https://github.com/O/Web/pull/9" {
		t.Errorf("o with GitHub's own capitals: opened %q (notice %q)", opened, m.notice)
	}
}

// The keys that work everywhere still work in the inbox: , opens Settings,
// : the palette, ? the key list; a digit does what it does on the list.
func TestInboxLetsTheEverywhereKeysThrough(t *testing.T) {
	m := oneSceneKeys(t, 120, 30).m
	press(m, "tab")
	press(m, ",")
	if m.one.overlay != ovSettings {
		t.Errorf(", in the inbox: overlay %v, notice %q", m.one.overlay, m.notice)
	}
	press(m, "esc")
	m.View()
	if !m.inboxShowing() {
		t.Fatal("Esc on Settings did not come back to the inbox")
	}
	press(m, "2")
	if strings.Contains(m.notice, "works on") {
		t.Errorf("a digit in the inbox: %q", m.notice)
	}
	press(m, ":")
	if !m.line.open() {
		t.Error(": in the inbox did not open the palette")
	}
}

// j and k never unfold a project of the list; Enter (an action) does.
func TestInboxMovingDoesNotUnfold(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	m.agents.SetCursorKey("head:" + sc.a.ID)
	m.agents.Fold("c") // fold the project the needy agent is in
	press(m, "tab")
	fakeInboxData(m, sc.a.ID, sc.a.Name)
	press(m, "j")
	press(m, "k")
	for _, r := range m.agents.AgentRows() {
		if r.Name == "needy" {
			t.Fatal("moving through the inbox unfolded the project")
		}
	}
	press(m, "enter")
	unfolded := false
	for _, r := range m.agents.AgentRows() {
		unfolded = unfolded || r.Name == "needy"
	}
	if !unfolded {
		t.Error("Enter on the agent did not reach its row")
	}
}

// ---- x ----

// writeStoppedAutopilot saves an autopilot run that ended at ended: the flag
// the inbox shows for it.
func writeStoppedAutopilot(t *testing.T, ws *workspace.Workspace, ended time.Time) {
	t.Helper()
	_, err := autopilot.Store{Home: ws.Home()}.Change(func(st *autopilot.State) error {
		*st = autopilot.State{Run: "r1", Phase: autopilot.PhaseEnded, Ended: ended, EndWhy: "the morning came", Project: "web",
			Target: autopilot.Target{Name: "lead", Session: "lead"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// fakeGHFor is a pull request read of project's folder (o/web) whose newest
// comment is comment.
func fakeGHFor(dir string, comment *string) *inboxview.Poller {
	return &inboxview.Poller{
		LookPath: func(string) (string, error) { return "/fake/gh", nil },
		RepoOf: func(_ context.Context, d string) string {
			if d == dir {
				return "o/web"
			}
			return ""
		},
		Run: func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
			if args[0] == "auth" {
				return nil, nil
			}
			return []byte(`[{"number": 9, "title": "the inbox", "url": "https://github.com/o/web/pull/9", "updatedAt": "2023-11-14T20:00:00Z",
				"comments": [{"id": "` + *comment + `", "body": "a comment", "createdAt": "2023-11-14T20:00:00Z"}]}]`), nil
		},
	}
}

// x puts a flag or a pull request away for good: it stays away after a
// restart, and comes back on a new failure or a new comment.
func TestDismissSurvivesARestartAndComesBackOnSomethingNew(t *testing.T) {
	e := newProjectEnv(t)
	m := e.m
	clock := withClock(m)
	ended := time.Unix(1_699_990_000, 0)
	writeStoppedAutopilot(t, e.ws, ended)
	comment := "c1"
	m.inboxPoller = fakeGHFor(e.a.Path, &comment)
	goView(m, common.ViewAgents)
	tabFeed(m)
	s := oneScreenText(m)
	if !strings.Contains(s, "the morning came") || !strings.Contains(s, e.a.Name+" #9") {
		t.Fatalf("the flag and the pull request are not listed:\n%s", s)
	}
	m.inbox.Point("autopilot:r1")
	feed(m, pressCmd(m, "x")) // the file is written in a command
	m.inbox.Point("pr:o/web#9")
	feed(m, pressCmd(m, "x"))
	if s := oneScreenText(m); strings.Contains(s, "the morning came") || strings.Contains(s, e.a.Name+" #9") || !strings.Contains(m.notice, "comes back") {
		t.Fatalf("x left them (notice %q):\n%s", m.notice, s)
	}

	// A restart: a new model on the same home (on the other project).
	m2 := openModel(t, e.ws, e.b, e.userHome)
	clock2 := withClock(m2)
	send(m2, tea.WindowSizeMsg{Width: 140, Height: 30})
	m2.inboxPoller = fakeGHFor(e.a.Path, &comment)
	goView(m2, common.ViewAgents)
	tabFeed(m2)
	if s := oneScreenText(m2); strings.Contains(s, "the morning came") || strings.Contains(s, e.a.Name+" #9") || !strings.Contains(s, "flags · 0") {
		t.Fatalf("after a restart the dismissed items are back:\n%s", s)
	}

	// The autopilot stops again, and the pull request gets a new comment.
	writeStoppedAutopilot(t, e.ws, ended.Add(time.Hour))
	comment = "c2"
	clock2.jump(2 * time.Minute) // past the minute an opening waits for
	press(m2, "tab")
	tabFeed(m2)
	if s := oneScreenText(m2); !strings.Contains(s, "the morning came") || !strings.Contains(s, e.a.Name+" #9") {
		t.Errorf("a new failure and a new comment did not bring them back:\n%s", s)
	}
	_ = clock
}

// ---- the reads ----

// The pull request read runs in the background at most every five minutes,
// from the agents poll, and once on opening when the last is a minute old;
// never two at once. gh is the fake.
func TestInboxPullRequestReadIsRateLimited(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	clock := withClock(m)
	var mu sync.Mutex
	calls := 0
	m.inboxPoller = &inboxview.Poller{
		LookPath: func(string) (string, error) { return "/fake/gh", nil },
		RepoOf:   func(context.Context, string) string { return "o/web" },
		Run: func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
			if args[0] == "auth" {
				mu.Lock()
				calls++
				mu.Unlock()
				return nil, nil
			}
			return []byte("[]"), nil
		},
	}
	reads := func() int { mu.Lock(); defer mu.Unlock(); return calls }

	sc.poll(t) // the background reads are off in tests unless asked for
	if m.inbox.PRsPolling() {
		t.Fatal("a test model read in the background")
	}
	m.inboxLive = true
	sc.poll(t) // a successful agents poll starts the first read
	if !m.inbox.PRsPolling() {
		t.Fatal("the agents poll did not start a read")
	}
	feed(m, m.inboxTick(false)) // nothing more is due while it runs
	m.inbox.TakePRs(inboxview.PRResult{At: clock.now()})
	feed(m, m.inboxTick(false))
	if reads() != 0 {
		t.Fatalf("%d reads ran, the poll's own was not run here", reads())
	}
	clock.jump(4 * time.Minute)
	feed(m, m.inboxTick(false))
	if reads() != 0 {
		t.Errorf("a read ran four minutes after the last")
	}
	clock.jump(time.Minute)
	feed(m, m.inboxTick(false))
	if reads() != 1 {
		t.Errorf("%d reads five minutes after the last, want 1", reads())
	}
	clock.jump(30 * time.Second)
	tabFeed(m) // opening, half a minute after the last: not again
	if reads() != 1 {
		t.Errorf("opening half a minute later read again")
	}
	press(m, "tab")
	clock.jump(31 * time.Second)
	tabFeed(m) // a minute after the last: once
	if reads() != 2 {
		t.Errorf("%d reads after opening a minute later, want 2", reads())
	}
}

// A gh that hangs is given up on, and the inbox says so; no gh at all is one
// dim line under the heading.
func TestInboxPullRequestTimeoutAndMissingGH(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	m.inboxPoller = &inboxview.Poller{
		LookPath: func(string) (string, error) { return "/fake/gh", nil },
		RepoOf:   func(context.Context, string) string { return "o/web" },
		Run: func(ctx context.Context, _, _ string, _ ...string) ([]byte, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		Timeout: 100 * time.Millisecond,
	}
	tabFeed(m)
	s := oneScreenText(m)
	if at, under := lineIndex(s, "pull requests · 0"), lineIndex(s, "gh could not reach"); at < 0 || under != at+1 {
		t.Errorf("no timeout line under the heading:\n%s", s)
	}
	none := oneScene(t, 120, 30).m // the tests' gh is never found
	tabFeed(none)
	s = oneScreenText(none)
	if at, under := lineIndex(s, "pull requests · 0"), lineIndex(s, "gh is not installed"); at < 0 || under != at+1 {
		t.Errorf("no gh-missing line under the heading:\n%s", s)
	}
}

// ---- W and the motions ----

func TestWInTheInboxMovesItsCursor(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	press(m, "tab")
	fakeInboxData(m, sc.a.ID, sc.a.Name)
	m.inbox.Point("flag:p:1")
	press(m, "W")
	if it, _ := m.inbox.Selected(m.inboxItems()); it.Kind != inboxview.KindNeeds || !m.inbox.Open {
		t.Errorf("W left the inbox's cursor on %+v (open %v)", it, m.inbox.Open)
	}
	press(m, "j")
	if it, _ := m.inbox.Selected(m.inboxItems()); it.Kind != inboxview.KindPR {
		t.Errorf("j: %+v", it)
	}
}

// ---- every key ----

// Every inbox key in the table does something on a scene with every kind of
// item, and every key the bottom line names works on the item it is named for.
func TestInboxEveryKeyDoesSomething(t *testing.T) {
	scene := func(t *testing.T, on string) *Model {
		sc := oneScene(t, 120, 40)
		m := sc.m
		m.inboxOpener = func(context.Context, string) error { return nil }
		press(m, "tab")
		fakeInboxData(m, sc.a.ID, sc.a.Name)
		if on != "" {
			m.inbox.Point(on)
		}
		m.View()
		return m
	}
	ids := []string{"", "pr:o/web#9", "flag:p:1"}
	for _, k := range ui.KeysOf(ui.KeyInbox) {
		for _, key := range k.Keys {
			done := false
			for _, id := range ids {
				if pressChanges(scene(t, id), key) {
					done = true
					break
				}
			}
			if !done && key != "esc" { // Esc only puts back a shown agent; the shown scene is checked below
				t.Errorf("inbox key %q (%s) does nothing", key, k.Does)
			}
		}
	}
	ctxOf := map[string]string{ui.HintInboxNeeds: "", ui.HintInboxPRNoLead: "pr:o/web#9", ui.HintInboxFlag: "flag:p:1"}
	checked := 0
	for _, k := range ui.KeysOf(ui.KeyInbox) {
		for ctx, frag := range k.Bar {
			id, ok := ctxOf[ctx]
			if !ok {
				continue
			}
			m := scene(t, id)
			if line := bottomLine(m); !strings.Contains(line, frag) {
				t.Errorf("%s: the bottom line %q does not name %q", ctx, line, frag)
				continue
			}
			key, _ := firstKey(frag)
			checked++
			if !pressChanges(m, key) {
				t.Errorf("%s: %q is named and does nothing", ctx, frag)
			}
		}
	}
	if checked < 7 {
		t.Errorf("only %d fragments checked", checked)
	}
	shown := newKeyScene(t)
	shown.shownBesideArbor()
	shown.pointAgents(t, "tmux agent", func(r agentsview.Row) bool { return r.TmuxName != "" && r.Session != nil })
	press(shown.m, "tab")
	if line := bottomLine(shown.m); !strings.Contains(line, "Esc hides") {
		t.Errorf("an agent is shown but the inbox's bottom line is %q", line)
	}
	press(shown.m, "esc")
	if shown.m.agents.IsShown() || !shown.m.inbox.Open {
		t.Errorf("Esc in the inbox: shown %v, inbox open %v", shown.m.agents.IsShown(), shown.m.inbox.Open)
	}
}

// ---- the snapshot ----

// The inbox at 80 columns, read line by line against the saved screen
// (ONESCREEN_GOLDEN=1 rewrites it).
func TestInboxSnapshotAt80Columns(t *testing.T) {
	sc := newKeyScene(t)
	m := sc.m
	withClock(m)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.showViewRaw(common.ViewAgents)
	press(m, "tab")
	fakeInboxData(m, sc.a.ID, sc.a.Name)
	screen := strings.ReplaceAll(oneScreenText(m), sc.a.Name, "proj-NNN")
	golden := "testdata/onescreen_inbox_80x24.txt"
	if os.Getenv("ONESCREEN_GOLDEN") != "" {
		if err := os.WriteFile(golden, []byte(screen+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	got := strings.Split(screen, "\n")
	if len(got) != 24 || len(want) != len(got) {
		t.Fatalf("%d lines, the saved screen has %d:\n%s", len(got), len(want), screen)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d:\n got %q\nwant %q", i+1, got[i], want[i])
		}
	}
}
