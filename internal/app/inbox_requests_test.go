package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The inbox's Requests group and retirement flags (inbox_requests.go): the
// group's place, y starting the specialist through the start c uses (the
// fake tmux and claude of newDeskEnv; no real Claude), n, the refusals, a
// identity's install, and the idle flag with p.

const litRole = "---\nname: Literature\nkind: agent\nbackend: claudecode\nmodel: opus\neffort: high\npermission: plan\n---\nYou read papers.\n"

// requestScene is the one screen with the scene's project led by "boss" and
// a Literature identity in roles/.
func requestScene(t *testing.T) *keyScene {
	t.Helper()
	sc := oneScene(t, 120, 40)
	if err := sc.m.ws.SetProjectLead(sc.a.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	sc.writeRole(t, "literature.md", litRole)
	return sc
}

func askFor(t *testing.T, sc *keyScene, name string, at time.Time) workspace.Request {
	t.Helper()
	r, err := sc.m.ws.AskSpecialist(workspace.SpecialistAsk{ProjectID: sc.a.ID, Lead: "boss", Craft: "Literature", Name: name, Why: "we need the related work"}, at)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// openOn opens the inbox, reads the requests, and puts the cursor on id.
func openOn(m *Model, id string) {
	if !m.inbox.Open {
		tabFeed(m)
	}
	refreshRequests(m)
	m.inbox.Point(id)
	m.View()
}

func refreshRequests(m *Model) { settleInbox(m, m.inboxRequestsCmd()) }

// settleInbox runs a command and feeds the inbox's and the start's messages back,
// and theirs, as Bubbletea would (a few rounds; the agents poll's own
// messages are left out).
func settleInbox(m *Model, cmd tea.Cmd) {
	for round := 0; round < 6 && cmd != nil; round++ {
		var next []tea.Cmd
		for _, msg := range messages(cmd) {
			switch msg.(type) {
			case requestAnsweredMsg, requestLoadedMsg, inboxRequestsMsg, inboxFlagsMsg,
				agentsview.AgentStartedMsg, agentsview.SpecialistMarkedMsg:
				_, c := m.Update(msg)
				next = append(next, c)
			}
		}
		cmd = tea.Batch(next...)
	}
	m.View()
}

func TestTheRequestsGroupComesRightAfterNeedsYou(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askFor(t, sc, "lit", m.oneNow())
	tabFeed(m)
	fakeInboxData(m, sc.a.ID, sc.a.Name)
	refreshRequests(m)
	var kinds []inboxview.Kind
	for _, it := range m.inboxItems() {
		if len(kinds) == 0 || kinds[len(kinds)-1] != it.Kind {
			kinds = append(kinds, it.Kind)
		}
	}
	want := []inboxview.Kind{inboxview.KindNeeds, inboxview.KindRequest, inboxview.KindPR, inboxview.KindFlag}
	if len(kinds) != len(want) {
		t.Fatalf("groups %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("groups %v, want %v", kinds, want)
		}
	}
	screen := oneScreenText(m)
	needs, reqs, prs := lineIndex(screen, "needs you ·"), lineIndex(screen, "requests · 1"), lineIndex(screen, "pull requests ·")
	if !(needs >= 0 && needs < reqs && reqs < prs) {
		t.Errorf("headings at %d, %d, %d:\n%s", needs, reqs, prs, screen)
	}
	if !strings.Contains(screen, "Literature specialist lit, from boss's pane") || !strings.Contains(screen, "model opus") {
		t.Errorf("the request's line is missing:\n%s", screen)
	}
	if !strings.Contains(bottomLine(func() *Model { m.inbox.Point("request:" + r.ID); return m }()), "y approve") {
		t.Errorf("the bottom line on a request: %q", bottomLine(m))
	}
}

func TestYStartsTheSpecialistAsItsCraftInTheProjectFolder(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askFor(t, sc, "lit", m.oneNow())
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "y"))
	if !strings.HasPrefix(m.notice, "Started lit as a specialist") {
		t.Fatalf("notice %q", m.notice)
	}
	calls := sc.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 {
		t.Fatalf("new-session calls = %v", calls)
	}
	args := strings.Join(calls[0], " ")
	for _, want := range []string{"-c " + sc.a.Path, "--model opus", "--effort high", "--permission-mode plan", "-s lit"} {
		if !strings.Contains(args, want) {
			t.Errorf("tmux args lack %q:\n%s", want, args)
		}
	}
	if strings.Contains(args, "worktrees") {
		t.Errorf("it was started in a worktree:\n%s", args)
	}
	p, _, _ := m.ws.ProjectByID(sc.a.ID)
	if !p.IsSpecialist("lit") {
		t.Errorf("not marked a specialist: %+v", p)
	}
	got, _, _ := m.ws.ReadRequest(r.ID)
	if got.StatusLine(m.oneNow()) != "started as lit" {
		t.Errorf("request: %+v", got)
	}
	for _, it := range m.inboxItems() {
		if it.RequestID == r.ID {
			t.Error("the answered request is still in the inbox")
		}
	}
	// A second y on the same request (its old line) starts nothing.
	settleInbox(m, m.inboxAnswer(r.ID, workspace.RequestSpecialist, mustSnap(t, m, r.ID), true))
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 1 || !strings.HasPrefix(m.notice, "Not approved") {
		t.Errorf("a second y: %d starts, notice %q", len(calls), m.notice)
	}
}

// The approved specialist's prompt file says it is a specialist from the very
// first start, not only after a restart.
func TestYStartsTheSpecialistWithItsSpecialistLines(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askFor(t, sc, "lit", m.oneNow())
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "y"))
	calls := sc.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 {
		t.Fatalf("new-session calls = %v (notice %q)", calls, m.notice)
	}
	args := strings.Fields(strings.Join(calls[0], " "))
	file := ""
	for i, a := range args {
		if a == "--append-system-prompt-file" && i+1 < len(args) {
			file = args[i+1]
		}
	}
	if file == "" {
		t.Fatalf("no prompt file in %v", args)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); !strings.Contains(text, "You are a specialist in") || strings.Contains(text, "kept by the project lead") {
		t.Errorf("the first prompt: %q", text)
	}
}

func TestNDeclinesAndBothRefuseExpiredOrDemoted(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	now := m.oneNow()
	declined := askFor(t, sc, "lit-a", now)
	openOn(m, "request:"+declined.ID)
	settleInbox(m, pressCmd(m, "n"))
	if got, _, _ := m.ws.ReadRequest(declined.ID); got.State != workspace.RequestDeclined || !strings.HasPrefix(m.notice, "Declined") {
		t.Errorf("n: %+v, notice %q", got, m.notice)
	}

	expired := askFor(t, sc, "lit-b", now.Add(-workspace.RequestTTL-time.Minute))
	for _, key := range []string{"y", "n"} {
		// It is no longer listed; the answer is checked against the file anyway.
		settleInbox(m, m.inboxAnswer(expired.ID, workspace.RequestSpecialist, mustSnap(t, m, expired.ID), key == "y"))
		if !strings.Contains(m.notice, "expired") {
			t.Errorf("%s on an expired request: notice %q", key, m.notice)
		}
	}

	fresh := askFor(t, sc, "lit-c", m.oneNow())
	if err := m.ws.SetProjectLead(sc.a.ID, "someone-else"); err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+fresh.ID)
	for _, key := range []string{"y", "n"} {
		m.inbox.Point("request:" + fresh.ID)
		if settleInbox(m, pressCmd(m, key)); !strings.Contains(m.notice, "no longer the lead") {
			t.Errorf("%s with the lead changed: notice %q", key, m.notice)
		}
	}
	if got, _, _ := m.ws.ReadRequest(fresh.ID); got.State != workspace.RequestWaiting {
		t.Errorf("a refused answer changed it: %+v", got)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Errorf("something started: %v", calls)
	}
}

const statsCraft = "---\nname: Stats\nkind: agent\nbackend: claudecode\n---\nYou check the statistics.\n"

func TestYInstallsACraftAndRefusesANameClash(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r, err := m.ws.ProposeCraft(workspace.CraftProposal{ProjectID: sc.a.ID, Lead: "boss", Name: "Stats", Data: []byte(statsCraft)}, m.oneNow())
	if err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+r.ID)
	if !strings.Contains(oneScreenText(m), "new identity Stats, from boss's pane") {
		t.Errorf("no identity line:\n%s", oneScreenText(m))
	}
	// y before the file was read installs nothing.
	settleInbox(m, pressCmd(m, "y"))
	if !strings.Contains(m.notice, "Open the identity's details first") {
		t.Errorf("y before Enter: %q", m.notice)
	}
	// Enter shows the whole file in a panel, and y there installs it.
	settleInbox(m, pressCmd(m, "enter"))
	if m.one.overlay != ovRequest || !strings.Contains(oneScreenText(m), "You check the statistics.") {
		t.Fatalf("the details panel: overlay %v\n%s", m.one.overlay, oneScreenText(m))
	}
	m.one.seenAt = m.one.seenAt.Add(-time.Second) // the panel has been on screen long enough for a confirming key
	settleInbox(m, pressCmd(m, "y"))
	if data, err := os.ReadFile(m.ws.RolePath("stats.md")); err != nil || string(data) != statsCraft {
		t.Fatalf("roles/stats.md: %q %v (notice %q)", data, err, m.notice)
	}
	if !strings.Contains(m.notice, "Installed the identity Stats") {
		t.Errorf("notice %q", m.notice)
	}

	clash, err := m.ws.ProposeCraft(workspace.CraftProposal{ProjectID: sc.a.ID, Lead: "boss", Name: "Survey", Data: []byte(strings.Replace(statsCraft, "Stats", "Survey", 1))}, m.oneNow())
	if err != nil {
		t.Fatal(err)
	}
	sc.writeRole(t, "mine.md", "---\nname: Survey\nkind: agent\nbackend: claudecode\n---\nThe owner's.\n")
	openOn(m, "request:"+clash.ID)
	settleInbox(m, pressCmd(m, "enter"))
	m.one.seenAt = m.one.seenAt.Add(-time.Second)
	settleInbox(m, pressCmd(m, "y"))
	if !strings.HasPrefix(m.notice, "Not installed") {
		t.Errorf("notice %q", m.notice)
	}
	if _, err := os.Stat(m.ws.RolePath("survey.md")); !os.IsNotExist(err) {
		t.Errorf("survey.md was written: %v", err)
	}
}

// The details panel scrolls a long identity file.
func TestTheRequestPanelScrolls(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	long := strings.Replace(statsCraft, "You check the statistics.", strings.Repeat("a line of the prompt\n", 80)+"THE LAST LINE", 1)
	r, err := m.ws.ProposeCraft(workspace.CraftProposal{ProjectID: sc.a.ID, Lead: "boss", Name: "Stats", Data: []byte(long)}, m.oneNow())
	if err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "enter"))
	if strings.Contains(oneScreenText(m), "THE LAST LINE") {
		t.Fatal("the whole file fits; the test needs a longer one")
	}
	pressCmd(m, "G")
	if !strings.Contains(oneScreenText(m), "THE LAST LINE") {
		t.Errorf("G did not reach the end:\n%s", oneScreenText(m))
	}
	pressCmd(m, "esc")
	if m.one.overlay != ovNone || !m.inbox.Open {
		t.Errorf("Esc: overlay %v, inbox open %v", m.one.overlay, m.inbox.Open)
	}
}

func mustSnap(t *testing.T, m *Model, id string) string {
	t.Helper()
	s, err := m.ws.SnapshotRequest(id)
	if err != nil {
		t.Fatal(err)
	}
	return s.Hash
}

// y approves what the owner saw: a draft edited after the details were
// read, and a request whose identity was swapped after its line was read, are
// both refused.
func TestYRefusesWhatChangedSinceTheOwnerLooked(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r, err := m.ws.ProposeCraft(workspace.CraftProposal{ProjectID: sc.a.ID, Lead: "boss", Name: "Stats", Data: []byte(statsCraft)}, m.oneNow())
	if err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "enter"))
	if m.one.overlay != ovRequest {
		t.Fatalf("no panel: %q", m.notice)
	}
	edited := strings.Replace(statsCraft, "backend: claudecode", "backend: claudecode\nskip_permissions: true", 1)
	if err := os.WriteFile(m.ws.DraftPath(r.ID), []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	m.one.seenAt = m.one.seenAt.Add(-time.Second)
	settleInbox(m, pressCmd(m, "y"))
	if !strings.Contains(m.notice, "changed since you looked") {
		t.Errorf("y on an edited draft: %q", m.notice)
	}
	if _, err := os.Stat(m.ws.RolePath("stats.md")); !os.IsNotExist(err) {
		t.Error("the edited draft was installed")
	}
	// Looking again shows the skip, on the row and in the details.
	refreshRequests(m)
	if !strings.Contains(oneScreenText(m), "skips permission prompts") {
		t.Errorf("the row does not show the skip:\n%s", oneScreenText(m))
	}

	sc.writeRole(t, "other.md", "---\nname: Other\nkind: agent\nbackend: claudecode\nskip_permissions: true\n---\nx\n")
	q := askFor(t, sc, "lit", m.oneNow())
	openOn(m, "request:"+q.ID)
	q.Craft = "Other"
	data, _ := json.Marshal(q)
	if err := os.WriteFile(filepath.Join(m.ws.Home(), workspace.RequestsDir, q.ID+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	m.inbox.Point("request:" + q.ID)
	settleInbox(m, pressCmd(m, "y"))
	if !strings.Contains(m.notice, "changed since you looked") {
		t.Errorf("y on a swapped identity: %q", m.notice)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Errorf("something started: %v", calls)
	}
}

// A name an agent on the list has by now is refused at approval, never
// changed to name-2.
func TestYRefusesANameTakenSinceTheRequest(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askFor(t, sc, "needy", m.oneNow()) // needy is on the list
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "y"))
	if !strings.Contains(m.notice, "name needy is taken; n declines, the lead can ask again") {
		t.Errorf("notice %q", m.notice)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Errorf("something started: %v", calls)
	}
}

// retireScene has an idle specialist "spec" under the lead "boss".
func retireScene(t *testing.T) (*deskEnv, *stepClock) {
	t.Helper()
	e := newDeskEnv(t)
	e.listing(working("ag000010", "boss", e.a.Path), fakeSession{ID: "ag000011", Name: "spec", Cwd: e.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-spec"})
	e.poll(t)
	m := e.m
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.showViewRaw(common.ViewAgents)
	clock := withClock(m)
	selectAgent(t, m, "boss")
	command(m, "lead")
	selectAgent(t, m, "spec")
	command(m, "specialist")
	if p, _, _ := m.ws.ProjectByID(e.a.ID); !p.IsSpecialist("spec") {
		t.Fatalf("spec is not a specialist: %+v (notice %q)", p, m.notice)
	}
	return e, clock
}

// retireFlag runs the background read (the activity file, the transcripts)
// and returns the idle specialist's flag.
func retireFlag(m *Model) (inboxview.Item, bool) {
	m.inbox.Open = true
	settleInbox(m, m.inboxTick(true))
	for _, it := range m.inboxItems() {
		if it.Retire {
			return it, true
		}
	}
	return inboxview.Item{}, false
}

func TestTheRetireFlagAppearsAfterTheIdleDaysAndPReachesTheStop(t *testing.T) {
	e, clock := retireScene(t)
	m := e.m
	m.inboxStampActivity() // seen running: the count starts now
	clock.jump(2 * 24 * time.Hour)
	if _, ok := retireFlag(m); ok {
		t.Fatal("a flag after 2 days with the default of 3")
	}
	clock.jump(2 * 24 * time.Hour)
	it, ok := retireFlag(m)
	if !ok {
		t.Fatalf("no flag after 4 days: %+v", m.inboxItems())
	}
	if it.Short != "spec idle 4 days" || it.Line != "p pauses it, conversation kept" || it.Kind != inboxview.KindFlag {
		t.Errorf("flag %+v", it)
	}
	m.keys.settings.RetireIdleDays = -1
	if _, ok := retireFlag(m); ok {
		t.Error("a flag with the offer off")
	}
	m.keys.settings.RetireIdleDays = 0

	// The dismiss key changes once it works again, so x holds only until then.
	key := it.Key
	m.inboxActivity.seen[workspace.ActivityKey(e.a.ID, "spec")] = m.oneNow()
	clock.jump(5 * 24 * time.Hour)
	again, ok := retireFlag(m)
	if !ok || again.Key == key {
		t.Errorf("after new activity and a new idle spell: %+v %v", again, ok)
	}

	// p reaches the restart's stop with this agent, and the stop's own answer
	// is the notice.
	var stopped []string
	was := inboxStop
	inboxStop = func(m *Model, key string) tea.Cmd { stopped = append(stopped, key); return was(m, key) }
	t.Cleanup(func() { inboxStop = was })
	m.inbox.Point(again.ID)
	m.View()
	if ctx := m.inboxHintContext(); ctx != ui.HintInboxRetire {
		t.Errorf("hint context %q", ctx)
	}
	pressCmd(m, "p")
	if len(stopped) != 1 || stopped[0] != again.RowKey {
		t.Fatalf("p did not reach the stop with spec (%v), notice %q", stopped, m.notice)
	}
	if !strings.HasPrefix(m.notice, "Not paused") && !strings.HasPrefix(m.notice, "Pausing") {
		t.Errorf("p: notice %q", m.notice)
	}
	if p, _, _ := m.ws.ProjectByID(e.a.ID); !p.IsSpecialist("spec") {
		t.Error("p took it off the specialists")
	}
}

// A specialist seen running again (after w or R, or Arbor's start) starts
// counting again: it is not flagged at once.
func TestAResumedSpecialistIsNotFlagged(t *testing.T) {
	e, clock := retireScene(t)
	m := e.m
	m.inboxStampActivity()
	clock.jump(4 * 24 * time.Hour)
	if _, ok := retireFlag(m); !ok {
		t.Fatal("no flag after 4 days")
	}
	// It was stopped (p, a restart) and comes back with w: one poll without it
	// running, then one with it.
	e.listing(working("ag000010", "boss", e.a.Path))
	e.poll(t)
	m.inboxStampActivity()
	e.listing(working("ag000010", "boss", e.a.Path), fakeSession{ID: "ag000011", Name: "spec", Cwd: e.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-spec"})
	e.poll(t)
	m.inboxStampActivity()
	if _, ok := retireFlag(m); ok {
		t.Error("a specialist resumed just now is flagged")
	}
}

// Activity Arbor did not see itself counts: the transcript changing (it
// worked while Arbor was closed) and another window's stamps.
func TestTranscriptAndOtherWindowsActivityCount(t *testing.T) {
	e, clock := retireScene(t)
	m := e.m
	m.inboxStampActivity()
	clock.jump(4 * 24 * time.Hour)
	if _, ok := retireFlag(m); !ok {
		t.Fatal("no flag after 4 days")
	}
	dir := e.a.Path
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	transcript := filepath.Join(e.userHome, ".claude", "projects", crew.Slug(dir), "sess-spec.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(transcript, m.oneNow(), m.oneNow()); err != nil {
		t.Fatal(err)
	}
	if _, ok := retireFlag(m); ok {
		t.Error("flagged although its transcript changed just now")
	}
	_ = os.Chtimes(transcript, m.oneNow().Add(-30*24*time.Hour), m.oneNow().Add(-30*24*time.Hour))
	if _, ok := retireFlag(m); !ok {
		t.Fatal("no flag with an old transcript")
	}
	if err := m.ws.SaveActivity(map[string]time.Time{workspace.ActivityKey(e.a.ID, "spec"): m.oneNow()}); err != nil {
		t.Fatal(err)
	}
	if _, ok := retireFlag(m); ok {
		t.Error("another window's stamp did not count")
	}
}

func TestAWorkingSpecialistIsNeverFlagged(t *testing.T) {
	e, clock := retireScene(t)
	m := e.m
	m.inboxStampActivity()
	clock.jump(10 * 24 * time.Hour)
	for _, s := range m.agents.SpecialistRows() {
		if s.Name == "spec" && (!s.Running || s.Active) {
			t.Fatalf("spec row %+v", s)
		}
	}
	e.listing(working("ag000010", "boss", e.a.Path), working("ag000011", "spec", e.a.Path))
	e.poll(t)
	m.inboxStampActivity()
	if _, ok := retireFlag(m); ok {
		t.Error("a working specialist is flagged")
	}
}
