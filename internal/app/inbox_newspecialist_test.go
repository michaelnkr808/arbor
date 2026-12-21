package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// One request, one y, for a specialist of a new identity (inbox_requests.go):
// y only after the details were opened, refused when the draft changed or an
// identity took the name, and the identity installed then the specialist
// started through the start c uses; a failed start keeps the identity and says
// both facts.

const auditCraft = "---\nname: Auditor\nkind: agent\nbackend: claudecode\nmodel: sonnet\n---\nYou audit the numbers.\n"

func askNewFor(t *testing.T, sc *keyScene, name string) workspace.Request {
	t.Helper()
	r, err := sc.m.ws.AskNewSpecialist(workspace.SpecialistAsk{ProjectID: sc.a.ID, Lead: "boss", Craft: "Auditor", Name: name, Why: "the numbers need a second look"}, []byte(auditCraft), sc.m.oneNow())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestYOnANewSpecialistInstallsTheCraftThenStartsIt(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askNewFor(t, sc, "auditor")
	openOn(m, "request:"+r.ID)
	screen := oneScreenText(m)
	if !strings.Contains(screen, "new specialist auditor with a new identity Auditor") || !strings.Contains(screen, "model sonnet") {
		t.Errorf("the request's line:\n%s", screen)
	}
	// y before the details were opened installs and starts nothing.
	settleInbox(m, pressCmd(m, "y"))
	if !strings.Contains(m.notice, "Open the request's details first") {
		t.Errorf("y before Enter: %q", m.notice)
	}
	if _, err := os.Stat(m.ws.RolePath("auditor.md")); !os.IsNotExist(err) {
		t.Errorf("installed before the details were read: %v", err)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Fatalf("started before the details were read: %v", calls)
	}
	// Enter shows the name, the why and the whole identity file.
	settleInbox(m, pressCmd(m, "enter"))
	details := strings.Join(m.reqPanel.lines, "\n")
	for _, want := range []string{"A request for a new specialist with a new identity", "Name:    auditor", "the numbers need a second look", "You audit the numbers.", "name: Auditor"} {
		if !strings.Contains(details, want) {
			t.Errorf("the details lack %q:\n%s", want, details)
		}
	}
	if !strings.Contains(oneScreenText(m), "You audit the numbers.") {
		t.Errorf("the panel does not show the file:\n%s", oneScreenText(m))
	}
	m.one.seenAt = m.one.seenAt.Add(-time.Second)
	settleInbox(m, pressCmd(m, "y"))
	if d, err := os.ReadFile(m.ws.RolePath("auditor.md")); err != nil || string(d) != auditCraft {
		t.Fatalf("roles/auditor.md %q %v (notice %q)", d, err, m.notice)
	}
	calls := sc.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 {
		t.Fatalf("new-session calls = %v (notice %q)", calls, m.notice)
	}
	args := strings.Join(calls[0], " ")
	for _, want := range []string{"-c " + sc.a.Path, "--model sonnet", "-s auditor"} {
		if !strings.Contains(args, want) {
			t.Errorf("tmux args lack %q:\n%s", want, args)
		}
	}
	p, _, _ := m.ws.ProjectByID(sc.a.ID)
	if !p.IsSpecialist("auditor") {
		t.Errorf("not marked a specialist: %+v", p)
	}
	got, _, _ := m.ws.ReadRequest(r.ID)
	if s := got.StatusLine(m.oneNow()); s != "started as auditor; the identity Auditor was installed too" {
		t.Errorf("status %q", s)
	}
	for _, it := range m.inboxItems() {
		if it.RequestID == r.ID {
			t.Error("the answered request is still in the inbox")
		}
	}
}

// The install worked and tmux could not start the agent: the identity stays,
// the notice says both facts, and the status says so.
func TestANewSpecialistWhoseStartFailsKeepsItsCraft(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askNewFor(t, sc, "auditor")
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "enter"))
	m.one.seenAt = m.one.seenAt.Add(-time.Second)
	t.Setenv("FAKE_TMUX_FAIL", "no server running")
	settleInbox(m, pressCmd(m, "y"))
	if _, err := os.Stat(m.ws.RolePath("auditor.md")); err != nil {
		t.Errorf("the installed identity is gone: %v", err)
	}
	for _, want := range []string{"Installed the identity Auditor as roles/auditor.md", "auditor did not start", "without --file"} {
		if !strings.Contains(m.notice, want) {
			t.Errorf("notice %q lacks %q", m.notice, want)
		}
	}
	got, _, _ := m.ws.ReadRequest(r.ID)
	if got.State != workspace.RequestInstalled || !strings.Contains(got.StatusLine(m.oneNow()), "auditor did not start") {
		t.Errorf("request %+v", got)
	}
	if p, _, _ := m.ws.ProjectByID(sc.a.ID); p.IsSpecialist("auditor") {
		t.Error("a failed start was marked a specialist")
	}
	for _, it := range m.inboxItems() {
		if it.RequestID == r.ID {
			t.Error("the request waits again although its identity is installed")
		}
	}
}

// The same when the start is refused before tmux runs (here: the project
// went away between the install and the start).
func TestANewSpecialistRefusedBeforeItsStartKeepsItsCraft(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askNewFor(t, sc, "auditor")
	res, err := m.ws.BeginApprove(r.ID, mustSnap(t, m, r.ID), m.oneNow(), func(string) (bool, error) { return false, nil }, ownsAll)
	if err != nil {
		t.Fatal(err)
	}
	res.Request.ProjectID = "gone"
	settleInbox(m, m.handleRequestAnswered(requestAnsweredMsg{approved: &res}))
	for _, want := range []string{"Installed the identity Auditor", "auditor did not start: That project is gone", "without --file"} {
		if !strings.Contains(m.notice, want) {
			t.Errorf("notice %q lacks %q", m.notice, want)
		}
	}
	got, _, _ := m.ws.ReadRequest(r.ID)
	if got.State != workspace.RequestInstalled || !strings.Contains(got.StatusLine(m.oneNow()), "That project is gone") {
		t.Errorf("request %+v", got)
	}
	if _, err := os.Stat(m.ws.RolePath("auditor.md")); err != nil {
		t.Errorf("the installed identity is gone: %v", err)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Errorf("something started: %v", calls)
	}
}

// n declines it: nothing installed, the draft removed, the status declined.
func TestNOnANewSpecialistInstallsNothing(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askNewFor(t, sc, "auditor")
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "n"))
	got, _, _ := m.ws.ReadRequest(r.ID)
	if got.StatusLine(m.oneNow()) != "declined" || !strings.HasPrefix(m.notice, "Declined") {
		t.Errorf("n: %+v, notice %q", got, m.notice)
	}
	if _, err := os.Stat(m.ws.DraftPath(r.ID)); !os.IsNotExist(err) {
		t.Errorf("the draft stays: %v", err)
	}
	if _, err := os.Stat(m.ws.RolePath("auditor.md")); !os.IsNotExist(err) {
		t.Errorf("a declined identity was installed: %v", err)
	}
}

// Arbor stopped between the start and its outcome: the inbox lists the lost
// start, and y (no details needed: its identity is in already) records the
// running agent as the project's specialist, as for a plain request.
func TestALostStartIsRecordedWhenItsAgentRuns(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	past := m.oneNow().Add(-time.Hour)
	r, err := m.ws.AskNewSpecialist(workspace.SpecialistAsk{ProjectID: sc.a.ID, Lead: "boss", Craft: "Auditor", Name: "needy", Why: "x"}, []byte(auditCraft), past)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ws.BeginApprove(r.ID, mustSnap(t, m, r.ID), past, func(string) (bool, error) { return false, nil }, ownsAll); err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+r.ID) // needy is on the list: it runs
	if !strings.Contains(oneScreenText(m), "lost track of starting needy") {
		t.Fatalf("no lost start in the inbox:\n%s", oneScreenText(m))
	}
	// Arbor started it in this project: its tmux session carries the project
	// mark and it was started in the project's folder.
	markStartedHere(t, sc, "needy")
	settleInbox(m, pressCmd(m, "y"))
	if p, _, _ := m.ws.ProjectByID(sc.a.ID); !p.IsSpecialist("needy") {
		t.Errorf("not marked a specialist (notice %q)", m.notice)
	}
	got, _, _ := m.ws.ReadRequest(r.ID)
	if s := got.StatusLine(m.oneNow()); s != "started as needy; the identity Auditor was installed too" {
		t.Errorf("status %q", s)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Errorf("something started: %v", calls)
	}
}

// markStartedHere adds a pane to the fake tmux the way Arbor starts one: the
// session carries @arbor-project and the pane started in the project's folder.
func markStartedHere(t *testing.T, sc *keyScene, session string) {
	t.Helper()
	sc.procs[987654] = 1 // its process runs
	old, _ := os.ReadFile(sc.panes)
	line := "987654\t" + session + "\t%98\t" + sc.a.Path + "\t" + sc.a.ID + "\t\n"
	if err := os.WriteFile(sc.panes, append(old, []byte(line)...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A request that names an agent which runs but which Arbor did not start in
// this project (a forged request file, another project's agent) records
// nothing: y closes the request, and the notice says why.
func TestALostStartWhoseRunningAgentIsNotOursRecordsNothing(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	past := m.oneNow().Add(-time.Hour)
	r, err := m.ws.AskNewSpecialist(workspace.SpecialistAsk{ProjectID: sc.a.ID, Lead: "boss", Craft: "Auditor", Name: "needy", Why: "x"}, []byte(auditCraft), past)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ws.BeginApprove(r.ID, mustSnap(t, m, r.ID), past, func(string) (bool, error) { return false, nil }, ownsAll); err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+r.ID) // needy runs, but it is not Arbor's
	settleInbox(m, pressCmd(m, "y"))
	if p, _, _ := m.ws.ProjectByID(sc.a.ID); p.IsSpecialist("needy") {
		t.Error("an agent Arbor did not start here was recorded as the specialist")
	}
	got, _, _ := m.ws.ReadRequest(r.ID)
	if log := closeLogText(m); !strings.Contains(log, "stop it and have the lead ask again") || !strings.Contains(got.StatusLine(m.oneNow()), "stop it and have the lead ask again") {
		t.Errorf("the whole sentence is in the log and the status: %q / %q", log, got.StatusLine(m.oneNow()))
	}
	if got.State != workspace.RequestInstalled || got.Outcome != "" || !strings.Contains(m.notice, "isn't Arbor's here (see the log)") || strings.Contains(m.notice, "stop it") || ansi.StringWidth(m.notice) > 80 {
		t.Errorf("request %+v, notice %q", got, m.notice)
	}
}

// The same lost start with no agent running: y closes it, the identity stays,
// nothing starts, and the details said so first.
func TestALostStartWithNoAgentIsClosed(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	past := m.oneNow().Add(-time.Hour)
	r, err := m.ws.AskNewSpecialist(workspace.SpecialistAsk{ProjectID: sc.a.ID, Lead: "boss", Craft: "Auditor", Name: "auditor", Why: "x"}, []byte(auditCraft), past)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ws.BeginApprove(r.ID, mustSnap(t, m, r.ID), past, func(string) (bool, error) { return false, nil }, ownsAll); err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "enter"))
	if details := strings.Join(m.reqPanel.lines, "\n"); !strings.Contains(details, "Arbor lost track of starting auditor") || !strings.Contains(details, "You audit the numbers.") {
		t.Errorf("details:\n%s", details)
	}
	pressCmd(m, "esc")
	m.inbox.Point("request:" + r.ID)
	settleInbox(m, pressCmd(m, "y"))
	if !strings.Contains(m.notice, "auditor is not running, so the request is closed") {
		t.Errorf("notice %q", m.notice)
	}
	if _, err := os.Stat(m.ws.RolePath("auditor.md")); err != nil {
		t.Errorf("the identity is gone: %v", err)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Errorf("something started: %v", calls)
	}
}

// The reviewer's race: the request file says "lost start" when the inbox
// reads it (so it is listed as one), and is flipped back to waiting, with a
// draft the owner never read, just before y's command runs. y without the
// details opened installs nothing and starts nothing.
func TestAFakedLostStartFlippedBackCannotInstall(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askNewFor(t, sc, "auditor")
	path := filepath.Join(m.ws.Home(), workspace.RequestsDir, r.ID+".json")
	waiting, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	faked := r
	faked.State, faked.Installed, faked.Attempt, faked.Decided = workspace.RequestApproving, "auditor.md", "x", m.oneNow().Add(-time.Hour)
	data, _ := json.Marshal(faked)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+r.ID)
	if !strings.Contains(oneScreenText(m), "lost track of starting auditor") {
		t.Fatalf("the faked lost start is not listed:\n%s", oneScreenText(m))
	}
	was := inboxAnswerHook
	inboxAnswerHook = func() { _ = os.WriteFile(path, waiting, 0o600) }
	t.Cleanup(func() { inboxAnswerHook = was })
	settleInbox(m, pressCmd(m, "y"))
	if !strings.Contains(m.notice, "Open the request's details first") {
		t.Errorf("notice %q", m.notice)
	}
	if _, err := os.Stat(m.ws.RolePath("auditor.md")); !os.IsNotExist(err) {
		t.Errorf("a file the owner never read was installed: %v", err)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Errorf("something started: %v", calls)
	}
	if got, _, _ := m.ws.ReadRequest(r.ID); got.State != workspace.RequestWaiting {
		t.Errorf("request %+v", got)
	}

	// The same with a y that carries the waiting request's own hash (the
	// hash a look at the line would give): still no details opened, so
	// still nothing installed or started.
	current := mustSnap(t, m, r.ID)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	settleInbox(m, m.inboxAnswer(r.ID, workspace.RequestNewSpecialist, current, true))
	if _, err := os.Stat(m.ws.RolePath("auditor.md")); !os.IsNotExist(err) {
		t.Errorf("a file the owner never read was installed (notice %q): %v", m.notice, err)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Errorf("something started: %v", calls)
	}
}

// The details say so when another identity took that name since.
func TestTheDetailsSayTheCraftsNameIsTaken(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askNewFor(t, sc, "auditor")
	sc.writeRole(t, "owners-auditor.md", "---\nname: Auditor\nkind: agent\nbackend: claudecode\n---\nThe owner's.\n")
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "enter"))
	details := strings.Join(m.reqPanel.lines, "\n")
	if strings.Contains(details, "new: not in your identities yet") || !strings.Contains(details, "y will be refused") {
		t.Errorf("details:\n%s", details)
	}
}

// A draft edited after its details were read is refused; an identity that
// took that name is refused; neither installs or starts anything.
func TestYOnANewSpecialistRefusesAChangedDraftOrATakenName(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askNewFor(t, sc, "auditor")
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "enter"))
	if err := os.WriteFile(m.ws.DraftPath(r.ID), []byte(strings.Replace(auditCraft, "model: sonnet", "model: sonnet\nskip_permissions: true", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	m.one.seenAt = m.one.seenAt.Add(-time.Second)
	settleInbox(m, pressCmd(m, "y"))
	if !strings.Contains(m.notice, "changed since you looked") {
		t.Errorf("y on an edited draft: %q", m.notice)
	}
	if _, err := os.Stat(m.ws.RolePath("auditor.md")); !os.IsNotExist(err) {
		t.Error("the edited draft was installed")
	}

	if _, err := m.ws.DeclineRequest(r.ID, m.oneNow()); err != nil {
		t.Fatal(err)
	}
	q := askNewFor(t, sc, "auditor-2")
	sc.writeRole(t, "owners-auditor.md", "---\nname: Auditor\nkind: agent\nbackend: claudecode\n---\nThe owner's.\n")
	openOn(m, "request:"+q.ID)
	settleInbox(m, pressCmd(m, "enter"))
	m.one.seenAt = m.one.seenAt.Add(-time.Second)
	settleInbox(m, pressCmd(m, "y"))
	if !strings.HasPrefix(m.notice, "Not approved") || !strings.Contains(m.notice, "already in roles") || !strings.Contains(m.notice, "nothing was installed or started") {
		t.Errorf("y with the name taken: %q", m.notice)
	}
	if _, err := os.Stat(m.ws.RolePath("auditor.md")); !os.IsNotExist(err) {
		t.Errorf("installed over a taken name: %v", err)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Errorf("something started: %v", calls)
	}
}

// A name check that can't read a project's saved agents says so in one short
// line; the file and the advice are in the log.
func TestAnUnreadableSavedTreeIsNamedInTheLogNotTheNotice(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askFor(t, sc, "lit", m.oneNow())
	if err := os.WriteFile(m.ws.SessionPath(sc.a.ID), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "y"))
	if !strings.HasSuffix(m.notice, "(see the log)") || ansi.StringWidth(m.notice) > 80 {
		t.Errorf("notice %q", m.notice)
	}
	if log := closeLogText(m); !strings.Contains(log, "/session.json") || !strings.Contains(log, "fix its permissions, then try again") {
		t.Errorf("log %q", log)
	}
}
