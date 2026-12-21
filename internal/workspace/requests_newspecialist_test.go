package workspace

import (
	"os"
	"strings"
	"testing"
	"time"
)

// One request, one approval, for a specialist of an identity that does not exist
// yet (AskNewSpecialist): the y installs the identity, then the specialist
// starts; each refusal and failure leaves roles/ as it should.

func askNew(t *testing.T, w *Workspace, p Project, now time.Time) Request {
	t.Helper()
	r, err := w.AskNewSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Stats", Name: "web-stats", Why: "we need the numbers checked"}, []byte(testCraft), now)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAskNewSpecialistWritesOneRequestAndADraftOnly(t *testing.T) {
	w, p, now := requestHome(t)
	r := askNew(t, w, p, now)
	if r.Kind != RequestNewSpecialist || r.Craft != "Stats" || r.Name != "web-stats" || r.State != RequestWaiting || r.Installed != "" {
		t.Errorf("request %+v", r)
	}
	if d, err := os.ReadFile(w.DraftPath(r.ID)); err != nil || string(d) != testCraft {
		t.Errorf("draft %q %v", d, err)
	}
	if _, err := os.Stat(w.RolePath("stats.md")); !os.IsNotExist(err) {
		t.Errorf("roles/ got the identity before any approval: %v", err)
	}
	if reqs, _, _ := w.ListRequests(); len(reqs) != 1 {
		t.Errorf("%d requests, want one", len(reqs))
	}
	// Its name is held, like a plain specialist request's.
	if taken, _ := w.AgentNameTaken("web-stats", now); !taken {
		t.Error("an open new-specialist request does not hold its name")
	}
	// The identity's name is held too, both ways.
	if _, err := w.ProposeCraft(CraftProposal{ProjectID: p.ID, Lead: "boss", Name: "Stats", Data: []byte(testCraft)}, now); err == nil || !strings.Contains(err.Error(), "already waiting") {
		t.Errorf("an identity proposal of the same name: %v", err)
	}
	if _, err := w.AskNewSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Stats", Name: "web-stats-2", Why: "x"}, []byte(testCraft), now); err == nil || !strings.Contains(err.Error(), "already waiting") {
		t.Errorf("a second new specialist of the same identity: %v", err)
	}
	s, err := w.SnapshotRequest(r.ID)
	if err != nil || s.Draft != testCraft || s.Facts != "the default model and permissions" {
		t.Errorf("snapshot %+v %v", s, err)
	}
}

// The file is checked exactly as a proposed identity's is, and every refusal
// leaves no request and no draft.
func TestAskNewSpecialistRefusals(t *testing.T) {
	cases := []struct {
		name string
		ask  SpecialistAsk
		data string
		want string
	}{
		{"oversize", SpecialistAsk{Craft: "Stats"}, testCraft + strings.Repeat("x", MaxCraftFile), "at most"},
		{"not an identity", SpecialistAsk{Craft: "Stats"}, "words", "not an identity"},
		{"headless", SpecialistAsk{Craft: "Stats"}, strings.Replace(testCraft, "kind: agent", "kind: headless", 1), "kind: agent"},
		{"prompt_file", SpecialistAsk{Craft: "Stats"}, strings.Replace(testCraft, "backend: claudecode", "backend: claudecode\nprompt_file: ~/x.md", 1), "prompt_file"},
		{"extra flags", SpecialistAsk{Craft: "Stats"}, strings.Replace(testCraft, "backend: claudecode", "backend: claudecode\nextra_flags: --x", 1), "extra_flags"},
		{"variant of Lead", SpecialistAsk{Craft: "Stats"}, strings.Replace(testCraft, "backend: claudecode", "backend: claudecode\nvariant_of: Lead", 1), "variant of Lead"},
		{"names differ", SpecialistAsk{Craft: "Other"}, testCraft, "make them the same"},
		{"an identity has the name", SpecialistAsk{Craft: "Literature"}, strings.Replace(testCraft, "Stats", "Literature", 1), "already in roles"},
		{"not the lead", SpecialistAsk{Craft: "Stats", Lead: "someone"}, testCraft, "only a project's lead"},
		{"no why", SpecialistAsk{Craft: "Stats", Why: " "}, testCraft, "--why"},
		{"bad name", SpecialistAsk{Craft: "Stats", Name: "-x"}, testCraft, "not a name"},
		{"own name", SpecialistAsk{Craft: "Stats", Name: "boss"}, testCraft, "your own name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, p, now := requestHome(t)
			a := c.ask
			a.ProjectID = p.ID
			if a.Lead == "" {
				a.Lead = "boss"
			}
			if a.Name == "" {
				a.Name = "web-stats"
			}
			if a.Why == "" {
				a.Why = "x"
			}
			if _, err := w.AskNewSpecialist(a, []byte(c.data), now); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err %v, want %q", err, c.want)
			}
			if reqs, _, _ := w.ListRequests(); len(reqs) != 0 {
				t.Errorf("a refusal wrote %d requests", len(reqs))
			}
			if entries, _ := os.ReadDir(w.draftsDir()); len(entries) != 0 {
				t.Errorf("a refusal left a draft: %v", entries)
			}
		})
	}
	// Five waiting already: refused like any request.
	w, p, now := requestHome(t)
	for i := 0; i < MaxOpenRequests; i++ {
		if _, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Literature", Name: "lit" + string(rune('a'+i)), Why: "x"}, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.AskNewSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Stats", Name: "web-stats", Why: "x"}, []byte(testCraft), now); err == nil || !strings.Contains(err.Error(), "already has 5 requests") {
		t.Errorf("a sixth request: %v", err)
	}
}

// y installs the identity (exactly the draft), removes the draft and holds the
// request for the start; the start's outcome is recorded as for any
// specialist, and the status says both.
func TestNewSpecialistApproveInstallsThenStarts(t *testing.T) {
	w, p, now := requestHome(t)
	r := askNew(t, w, p, now)
	res, err := w.BeginApprove(r.ID, w.snap(t, r.ID), now, never, ownsAll)
	if err != nil {
		t.Fatal(err)
	}
	if res.Request.State != RequestApproving || res.Request.Installed != "stats.md" || res.Attempt == "" {
		t.Errorf("held: %+v", res)
	}
	if d, err := os.ReadFile(w.RolePath("stats.md")); err != nil || string(d) != testCraft {
		t.Errorf("roles/stats.md %q %v", d, err)
	}
	if _, err := os.Stat(w.DraftPath(r.ID)); !os.IsNotExist(err) {
		t.Errorf("the draft is still there: %v", err)
	}
	if role, err := w.RequestCraft("Stats"); err != nil || role.Name != "Stats" {
		t.Errorf("the installed identity can't be asked for: %v", err)
	}
	if err := w.FinishApprove(r.ID, res.Attempt, "web-stats", now); err != nil {
		t.Fatal(err)
	}
	got, _, _ := w.ReadRequest(r.ID)
	if s := got.StatusLine(now); s != "started as web-stats; the identity Stats was installed too" {
		t.Errorf("status %q", s)
	}
}

// Another identity took that name since the request was made: y is
// refused, nothing is installed over it, nothing starts, the draft stays.
func TestNewSpecialistApproveRefusesAnIdentityThatTookTheName(t *testing.T) {
	w, p, now := requestHome(t)
	r := askNew(t, w, p, now)
	hash := w.snap(t, r.ID)
	owners := "---\nname: Stats\nkind: agent\nbackend: claudecode\n---\nThe owner's own.\n"
	if err := os.WriteFile(w.RolePath("my-stats.md"), []byte(owners), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := w.BeginApprove(r.ID, hash, now, never, ownsAll)
	if err == nil || !strings.Contains(err.Error(), "already in roles") || !strings.Contains(err.Error(), "nothing was installed or started") {
		t.Fatalf("approve: %v", err)
	}
	if _, err := os.Stat(w.RolePath("stats.md")); !os.IsNotExist(err) {
		t.Errorf("stats.md was written: %v", err)
	}
	if d, _ := os.ReadFile(w.RolePath("my-stats.md")); string(d) != owners {
		t.Errorf("the owner's identity changed: %q", d)
	}
	got, _, _ := w.ReadRequest(r.ID)
	if got.State != RequestWaiting || got.Installed != "" {
		t.Errorf("request after the refusal: %+v", got)
	}
}

// The install worked and the start failed: the identity stays, the request ends
// installed (never waiting again: its draft is in roles/ now), and the
// status says both facts and how to ask again.
func TestNewSpecialistInstalledButNotStarted(t *testing.T) {
	w, p, now := requestHome(t)
	r := askNew(t, w, p, now)
	res, err := w.BeginApprove(r.ID, w.snap(t, r.ID), now, never, ownsAll)
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.AbandonApprove(r.ID, res.Attempt, "the start failed: tmux said no")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != RequestInstalled || got.Open(now) {
		t.Errorf("after the failed start: %+v", got)
	}
	s := got.StatusLine(now)
	for _, want := range []string{"the identity Stats was installed", "web-stats did not start", "tmux said no", "without --file", "--identity Stats"} {
		if !strings.Contains(s, want) {
			t.Errorf("status %q lacks %q", s, want)
		}
	}
	if _, err := os.Stat(w.RolePath("stats.md")); err != nil {
		t.Errorf("the installed identity was removed: %v", err)
	}
	if _, err := w.BeginApprove(r.ID, w.snap(t, r.ID), now, never, ownsAll); err == nil {
		t.Error("an installed-not-started request was approved again")
	}
	// The lead asks again without --file: a plain request of the new identity.
	if _, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Stats", Name: "web-stats", Why: "again"}, now); err != nil {
		t.Errorf("asking again without --file: %v", err)
	}

	// An approve that went quiet after the install is not waiting again.
	w2, p2, now2 := requestHome(t)
	q := askNew(t, w2, p2, now2)
	if _, err := w2.BeginApprove(q.ID, w2.snap(t, q.ID), now2, never, ownsAll); err != nil {
		t.Fatal(err)
	}
	later := now2.Add(approvingFor + time.Minute)
	if q, _, _ := w2.ReadRequest(q.ID); q.StateAt(later) != RequestInstalled || q.Open(later) || !strings.Contains(q.StatusLine(later), "lost track") {
		t.Errorf("a quiet approve after the install: %s %q", q.StateAt(later), q.StatusLine(later))
	}
}

// Declined or expired: nothing installed, the draft removed.
func TestNewSpecialistDeclinedOrExpiredLeavesNothing(t *testing.T) {
	w, p, now := requestHome(t)
	r := askNew(t, w, p, now)
	got, err := w.DeclineRequest(r.ID, now)
	if err != nil || got.StatusLine(now) != "declined" {
		t.Fatalf("decline: %+v %v", got, err)
	}
	if _, err := os.Stat(w.DraftPath(r.ID)); !os.IsNotExist(err) {
		t.Errorf("a declined request's draft stays: %v", err)
	}
	if _, err := os.Stat(w.RolePath("stats.md")); !os.IsNotExist(err) {
		t.Errorf("a declined identity was installed: %v", err)
	}

	w2, p2, now2 := requestHome(t)
	old := askNew(t, w2, p2, now2)
	later := now2.Add(RequestTTL)
	if s := old.StatusLine(later); s != "expired" {
		t.Errorf("status after 24h: %q", s)
	}
	if _, err := w2.BeginApprove(old.ID, w2.snap(t, old.ID), later, never, ownsAll); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Errorf("approve of an expired request: %v", err)
	}
	// The next write prunes the draft of a request that no longer waits.
	if _, err := w2.AskSpecialist(SpecialistAsk{ProjectID: p2.ID, Lead: "boss", Craft: "Literature", Name: "lit", Why: "x"}, later); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w2.DraftPath(old.ID)); !os.IsNotExist(err) {
		t.Errorf("an expired request's draft stays: %v", err)
	}
	if _, err := os.Stat(w2.RolePath("stats.md")); !os.IsNotExist(err) {
		t.Errorf("an expired identity was installed: %v", err)
	}
}
