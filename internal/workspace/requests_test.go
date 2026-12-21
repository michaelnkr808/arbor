package workspace

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The requests a lead makes to the owner (requests.go): the answers and their
// refusals, an identity's install, and the specialists' activity stamps.

const testCraft = "---\nname: Stats\nkind: agent\nbackend: claudecode\n---\nYou check the statistics.\n"

func requestHome(t *testing.T) (*Workspace, Project, time.Time) {
	t.Helper()
	w := Open(t.TempDir())
	p, err := w.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetProjectLead(p.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(w.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.RolePath("literature.md"), []byte("---\nname: Literature\nkind: agent\nbackend: claudecode\n---\nRead.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, _, _ = w.ProjectByID(p.ID)
	return w, p, time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
}

func TestAnswersRefuseAnExpiredRequestOrADemotedLead(t *testing.T) {
	w, p, now := requestHome(t)
	ask := func() Request {
		t.Helper()
		r, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "literature", Name: "lit" + now.Format("150405"), Why: "x"}, now)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	old := ask()
	later := now.Add(RequestTTL)
	if _, err := w.BeginApprove(old.ID, w.snap(t, old.ID), later, never, ownsAll); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Errorf("approve of an expired request: %v", err)
	}
	if _, err := w.DeclineRequest(old.ID, later); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Errorf("decline of an expired request: %v", err)
	}

	now = now.Add(time.Minute)
	fresh := ask()
	if err := w.SetProjectLead(p.ID, "newboss"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.BeginApprove(fresh.ID, w.snap(t, fresh.ID), now, never, ownsAll); err == nil || !strings.Contains(err.Error(), "no longer the lead") {
		t.Errorf("approve after the lead changed: %v", err)
	}
	if _, err := w.DeclineRequest(fresh.ID, now); err == nil || !strings.Contains(err.Error(), "no longer the lead") {
		t.Errorf("decline after the lead changed: %v", err)
	}
	if r, _, _ := w.ReadRequest(fresh.ID); r.State != RequestWaiting {
		t.Errorf("a refused answer changed the request: %+v", r)
	}

	// Back to the asking lead: y holds it, a second y is refused, a failed
	// start puts it back, n declines it.
	if err := w.SetProjectLead(p.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	res, err := w.BeginApprove(fresh.ID, w.snap(t, fresh.ID), now, never, ownsAll)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.BeginApprove(fresh.ID, w.snap(t, fresh.ID), now, never, ownsAll); err == nil {
		t.Error("a request was approved twice")
	}
	if _, err := w.AbandonApprove(fresh.ID, "another attempt", "no"); err != nil {
		t.Fatal(err)
	}
	if r, _, _ := w.ReadRequest(fresh.ID); r.State != RequestApproving {
		t.Errorf("another attempt's failure changed it: %+v", r)
	}
	if _, err := w.AbandonApprove(fresh.ID, res.Attempt, "tmux said no"); err != nil {
		t.Fatal(err)
	}
	if r, _, _ := w.ReadRequest(fresh.ID); r.State != RequestWaiting || r.Note != "tmux said no" {
		t.Errorf("after a failed start: %+v", r)
	}
	if r, err := w.DeclineRequest(fresh.ID, now); err != nil || r.StatusLine(now) != "declined" {
		t.Errorf("decline: %+v %v", r, err)
	}
}

func TestInstallCraftPutsItIntoRolesAndRefusesANameClash(t *testing.T) {
	w, p, now := requestHome(t)
	r, err := w.ProposeCraft(CraftProposal{ProjectID: p.ID, Lead: "boss", Name: "Stats", Data: []byte(testCraft)}, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.InstallCraft(r.ID, w.snap(t, r.ID), now)
	if err != nil || got.State != RequestInstalled || got.Outcome != "stats.md" {
		t.Fatalf("install: %+v %v", got, err)
	}
	if data, err := os.ReadFile(w.RolePath("stats.md")); err != nil || string(data) != testCraft {
		t.Errorf("roles/stats.md: %q %v", data, err)
	}
	if _, err := os.Stat(w.DraftPath(r.ID)); !os.IsNotExist(err) {
		t.Errorf("the draft is still there: %v", err)
	}
	roles, _, _ := w.LoadRoles()
	if _, ok := FindRole(roles, "Stats"); !ok {
		t.Error("the installed identity does not load")
	}

	// A name that appeared in roles/ after the proposal: refused, nothing written.
	clash := strings.Replace(testCraft, "Stats", "Survey", 1)
	r2, err := w.ProposeCraft(CraftProposal{ProjectID: p.ID, Lead: "boss", Name: "Survey", Data: []byte(clash)}, now)
	if err != nil {
		t.Fatal(err)
	}
	owner := "---\nname: survey\nkind: agent\nbackend: claudecode\n---\nThe owner's own.\n"
	if err := os.WriteFile(w.RolePath("my-survey.md"), []byte(owner), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.InstallCraft(r2.ID, w.snap(t, r2.ID), now); err == nil || !strings.Contains(err.Error(), "already in roles") {
		t.Errorf("install over a clash: %v", err)
	}
	if _, err := os.Stat(w.RolePath("survey.md")); !os.IsNotExist(err) {
		t.Errorf("a clash still wrote survey.md: %v", err)
	}
	if got, _, _ := w.ReadRequest(r2.ID); got.State != RequestWaiting {
		t.Errorf("a refused install changed the request: %+v", got)
	}
	// The same file name taken by another identity's file.
	if err := os.Remove(w.RolePath("my-survey.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.RolePath("survey.md"), []byte(strings.Replace(owner, "survey", "Other", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.InstallCraft(r2.ID, w.snap(t, r2.ID), now); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("install over a file: %v", err)
	}
	if data, _ := os.ReadFile(w.RolePath("survey.md")); !strings.Contains(string(data), "The owner's own") {
		t.Error("the owner's file was replaced")
	}
	// A proposed identity can't be declined after it was installed.
	if _, err := w.DeclineRequest(r.ID, now); err == nil {
		t.Error("an installed identity was declined")
	}
}

func TestLeadLinesNameTheBinaryAndTheOwnersApproval(t *testing.T) {
	lines := LeadPositionLines("/t/team.md", nil, nil, true, "/Users/me/go/bin/arbor")
	for _, want := range []string{
		"/Users/me/go/bin/arbor specialist request --identity NAME --why",
		"the specialist is named PROJECT-IDENTITY",
		"/Users/me/go/bin/arbor identity propose --name NAME --file PATH",
		"add --file PATH to that same command",
		"one approval installs the identity and starts its specialist",
		"To propose a new identity without a specialist",
		"/Users/me/go/bin/arbor specialist status ID",
		"Only the owner approves, in Arbor",
		"say in chat what you asked for and why",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("lead lines lack %q:\n%s", want, lines)
		}
	}
	if spaced := LeadPositionLines("/t/team.md", nil, nil, true, "/Applications/My Tools/arbor"); !strings.Contains(spaced, "'/Applications/My Tools/arbor' specialist request") {
		t.Errorf("a path with a space is not quoted:\n%s", spaced)
	}
	if none := LeadPositionLines("/t/team.md", nil, nil, true, ""); strings.Contains(none, "specialist request") {
		t.Error("no binary path still gave the asking lines")
	}

	// The composed prompt uses the running binary's absolute path.
	w, p, _ := requestHome(t)
	was := arborExecutable
	arborExecutable = func() string { return "/opt/arbor/bin/arbor" }
	t.Cleanup(func() { arborExecutable = was })
	path, changed, err := w.ComposeBriefPrompt(p.ID, "boss", "")
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "/opt/arbor/bin/arbor specialist request") {
		t.Errorf("the lead's prompt lacks the binary's path:\n%s", data)
	}
	if reader, _, _ := w.ComposeBriefPrompt(p.ID, "someone-else", ""); reader != "" {
		if d, _ := os.ReadFile(reader); strings.Contains(string(d), "specialist request") {
			t.Error("a non-lead was told how to ask for specialists")
		}
	}
	if real := was(); !strings.HasPrefix(real, "/") {
		t.Errorf("the real executable path is not absolute: %q", real)
	}
}

func TestActivityStampsMergeAndKeepTheNewest(t *testing.T) {
	w, p, now := requestHome(t)
	k := ActivityKey(p.ID, "lit")
	if err := w.SaveActivity(map[string]time.Time{k: now}); err != nil {
		t.Fatal(err)
	}
	if err := w.SaveActivity(map[string]time.Time{k: now.Add(-time.Hour), "x/y": now}); err != nil {
		t.Fatal(err)
	}
	got, err := w.ReadActivity()
	if err != nil || !got[k].Equal(now) || !got["x/y"].Equal(now) {
		t.Errorf("stamps: %v %v", got, err)
	}
}

func never(string) (bool, error) { return false, nil }

// snap is the hash the owner would be shown for a request now.
func (w *Workspace) snap(t *testing.T, id string) string {
	t.Helper()
	s, err := w.SnapshotRequest(id)
	if err != nil {
		t.Fatal(err)
	}
	return s.Hash
}

func TestApproveRefusesWhatChangedSinceTheOwnerLooked(t *testing.T) {
	w, p, now := requestHome(t)
	// An identity whose draft is edited after the owner read it.
	r, err := w.ProposeCraft(CraftProposal{ProjectID: p.ID, Lead: "boss", Name: "Stats", Data: []byte(testCraft)}, now)
	if err != nil {
		t.Fatal(err)
	}
	seen := w.snap(t, r.ID)
	edited := strings.Replace(testCraft, "backend: claudecode", "backend: claudecode\nskip_permissions: true", 1)
	if err := os.WriteFile(w.DraftPath(r.ID), []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.InstallCraft(r.ID, seen, now); err != ErrChanged {
		t.Errorf("install of an edited draft: %v", err)
	}
	if _, err := os.Stat(w.RolePath("stats.md")); !os.IsNotExist(err) {
		t.Error("the edited draft was installed")
	}
	if s, _ := w.SnapshotRequest(r.ID); !strings.Contains(s.Facts, "skips permission prompts") {
		t.Errorf("the new facts do not show the skip: %q", s.Facts)
	}

	// A specialist request whose identity is swapped in its file.
	if err := os.WriteFile(w.RolePath("other.md"), []byte("---\nname: Other\nkind: agent\nbackend: claudecode\nskip_permissions: true\n---\nx\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	q, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Literature", Name: "lit", Why: "x"}, now)
	if err != nil {
		t.Fatal(err)
	}
	seen = w.snap(t, q.ID)
	q.Craft = "Other"
	if err := writeJSON(w.requestPath(q.ID), q); err != nil {
		t.Fatal(err)
	}
	if _, err := w.BeginApprove(q.ID, seen, now, never, ownsAll); err != ErrChanged {
		t.Errorf("approve of a swapped identity: %v", err)
	}
	// Its identity's own file edited (a new permission): refused too.
	q.Craft = "Literature"
	_ = writeJSON(w.requestPath(q.ID), q)
	seen = w.snap(t, q.ID)
	_ = os.WriteFile(w.RolePath("literature.md"), []byte("---\nname: Literature\nkind: agent\nbackend: claudecode\npermission: plan\n---\nRead.\n"), 0o600)
	if _, err := w.BeginApprove(q.ID, seen, now, never, ownsAll); err != ErrChanged {
		t.Errorf("approve after the identity's file changed: %v", err)
	}
	if got, _, _ := w.ReadRequest(q.ID); got.State != RequestWaiting {
		t.Errorf("a refused approve changed it: %+v", got)
	}
}

func TestApproveRefusesATakenNameAndRecordsAStaleStart(t *testing.T) {
	w, p, now := requestHome(t)
	q, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Literature", Name: "lit", Why: "x"}, now)
	if err != nil {
		t.Fatal(err)
	}
	// 3b: an agent called lit exists by now.
	inUse := func(n string) (bool, error) { return n == "lit", nil }
	if _, err := w.BeginApprove(q.ID, w.snap(t, q.ID), now, inUse, ownsAll); err == nil || !strings.Contains(err.Error(), "name lit is taken; n declines, the lead can ask again") {
		t.Errorf("approve with the name taken: %v", err)
	}
	// 3c: only the attempt that holds it may record the outcome.
	res, err := w.BeginApprove(q.ID, w.snap(t, q.ID), now, never, ownsAll)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.FinishApprove(q.ID, "someone else's", "lit", now); err == nil {
		t.Error("another attempt recorded the start")
	}
	// 3a: the attempt goes stale (Arbor stopped mid-start) and the agent runs.
	later := now.Add(approvingFor + time.Minute)
	if err := w.FinishApprove(q.ID, res.Attempt, "lit", later); err != nil {
		// still held by this attempt: allowed
		t.Fatal(err)
	}
	q2, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Literature", Name: "lit2", Why: "x"}, now)
	if err != nil {
		t.Fatal(err)
	}
	res2, err := w.BeginApprove(q2.ID, w.snap(t, q2.ID), now, never, ownsAll)
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.BeginApprove(q2.ID, w.snap(t, q2.ID), later, func(n string) (bool, error) { return n == "lit2", nil }, ownsAll)
	if err != nil || !got.AlreadyStarted {
		t.Fatalf("stale approve with the agent running: %+v %v", got, err)
	}
	if r, _, _ := w.ReadRequest(q2.ID); r.StatusLine(later) != "started as lit2" {
		t.Errorf("stale: %+v", r)
	}
	if err := w.FinishApprove(q2.ID, res2.Attempt, "lit2", later); err == nil {
		t.Error("the stale attempt overwrote the recorded start")
	}
	// A stale approve whose agent is not running is answerable again.
	q3, _ := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Literature", Name: "lit3", Why: "x"}, now)
	if _, err := w.BeginApprove(q3.ID, w.snap(t, q3.ID), now, never, ownsAll); err != nil {
		t.Fatal(err)
	}
	if got, err := w.BeginApprove(q3.ID, w.snap(t, q3.ID), later, never, ownsAll); err != nil || got.AlreadyStarted || got.Attempt == "" {
		t.Errorf("stale approve with no agent: %+v %v", got, err)
	}
}

func TestARequestFromTheFutureIsExpiredAndNotCounted(t *testing.T) {
	w, p, now := requestHome(t)
	for i := 0; i < MaxOpenRequests; i++ {
		r := Request{ID: newRequestID(now.Add(time.Duration(i) * time.Second)), Kind: RequestSpecialist, ProjectID: p.ID, Project: p.Name, Lead: "boss",
			Craft: "Literature", Name: "f" + string(rune('a'+i)), Created: now.Add(48 * time.Hour), State: RequestWaiting}
		if err := w.writeRequest(r); err != nil {
			t.Fatal(err)
		}
		if r.StateAt(now) != RequestExpired {
			t.Errorf("future request: %s", r.StateAt(now))
		}
	}
	if _, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Literature", Name: "lit", Why: "x"}, now); err != nil {
		t.Errorf("future requests counted toward the limit: %v", err)
	}
	approving := Request{Created: now, State: RequestApproving, Decided: now.Add(time.Hour)}
	if approving.StateAt(now) == RequestApproving {
		t.Error("an approve dated in the future holds the request")
	}
}
