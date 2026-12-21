package workspace

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// The review's must-fixes for the new specialist of a new identity: what is
// installed is the text that was hashed, a failed save takes the install
// back, and a lost start recovers as a plain request's does.

// A draft rewritten between the hash check and the install: the installed
// file is still the text the owner was shown, for a new specialist and for a
// proposed identity.
func TestInstallWritesTheBytesThatWereHashed(t *testing.T) {
	swap := func(t *testing.T, w *Workspace) {
		was := beforeInstall
		beforeInstall = func(id string) {
			if err := os.WriteFile(w.DraftPath(id), []byte(strings.Replace(testCraft, "backend: claudecode", "backend: claudecode\nskip_permissions: true", 1)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { beforeInstall = was })
	}
	w, p, now := requestHome(t)
	r := askNew(t, w, p, now)
	hash := w.snap(t, r.ID)
	swap(t, w)
	if _, err := w.BeginApprove(r.ID, hash, now, never, ownsAll); err != nil {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(w.RolePath("stats.md")); string(d) != testCraft {
		t.Errorf("new specialist: installed %q, not the hashed text", d)
	}

	w2, p2, now2 := requestHome(t)
	c, err := w2.ProposeCraft(CraftProposal{ProjectID: p2.ID, Lead: "boss", Name: "Stats", Data: []byte(testCraft)}, now2)
	if err != nil {
		t.Fatal(err)
	}
	hash = w2.snap(t, c.ID)
	swap(t, w2)
	if _, err := w2.InstallCraft(c.ID, hash, now2); err != nil {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(w2.RolePath("stats.md")); string(d) != testCraft {
		t.Errorf("identity: installed %q, not the hashed text", d)
	}
}

// The install worked and the request could not be saved after it: the file
// is taken out of roles/ again, and the request still waits with its draft.
func TestAnInstallWhoseRequestCannotBeSavedIsTakenBack(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	w, p, now := requestHome(t)
	r := askNew(t, w, p, now)
	hash := w.snap(t, r.ID)
	if err := os.Chmod(w.requestsDir(), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(w.requestsDir(), 0o700) })
	if _, err := w.BeginApprove(r.ID, hash, now, never, ownsAll); err == nil {
		t.Fatal("the approve wrote into a read-only requests folder")
	}
	if _, err := os.Stat(w.RolePath("stats.md")); !os.IsNotExist(err) {
		t.Errorf("the identity stayed in roles/ although the request says waiting: %v", err)
	}
	_ = os.Chmod(w.requestsDir(), 0o700)
	if got, _, _ := w.ReadRequest(r.ID); got.State != RequestWaiting || got.Installed != "" {
		t.Errorf("request %+v", got)
	}
	if _, err := os.Stat(w.DraftPath(r.ID)); err != nil {
		t.Errorf("the draft is gone: %v", err)
	}
}

// lostStart is a new specialist whose identity was installed by an approve that
// then went quiet (Arbor stopped before the outcome was written).
func lostStart(t *testing.T) (*Workspace, Project, Request, time.Time) {
	t.Helper()
	w, p, now := requestHome(t)
	r := askNew(t, w, p, now)
	if _, err := w.BeginApprove(r.ID, w.snap(t, r.ID), now, never, ownsAll); err != nil {
		t.Fatal(err)
	}
	later := now.Add(approvingFor + time.Minute)
	got, _, _ := w.ReadRequest(r.ID)
	if !got.LostStart(later) || got.Open(later) {
		t.Fatalf("not a lost start: %+v", got)
	}
	return w, p, got, later
}

func TestALostStartWhoseAgentRunsIsRecordedStarted(t *testing.T) {
	w, _, r, now := lostStart(t)
	if s := r.StatusLine(now); !strings.Contains(s, "lost track of the start of web-stats: it may be running") {
		t.Errorf("status %q", s)
	}
	if _, err := w.BeginApprove(r.ID, "any", now, func(string) (bool, error) { return true, nil }, ownsAll); !errors.Is(err, ErrLostStart) {
		t.Errorf("BeginApprove on a lost start: %v", err)
	}
	res, err := w.ResolveLostStart(r.ID, now, func(name string) (bool, error) { return name == "web-stats", nil }, ownsAll)
	if err != nil || !res.AlreadyStarted {
		t.Fatalf("approve: %+v %v", res, err)
	}
	got, _, _ := w.ReadRequest(r.ID)
	if s := got.StatusLine(now); s != "started as web-stats; the identity Stats was installed too" {
		t.Errorf("status %q", s)
	}
}

func TestALostStartWhoseAgentIsGoneFreesTheName(t *testing.T) {
	w, p, r, now := lostStart(t)
	// The dead request does not hold the name: the lead's plain re-request works.
	if taken, _ := w.AgentNameTaken("web-stats", now); taken {
		t.Error("a lost start holds its agent's name")
	}
	res, err := w.ResolveLostStart(r.ID, now, never, ownsAll)
	if err != nil || !res.Closed || res.AlreadyStarted {
		t.Fatalf("approve: %+v %v", res, err)
	}
	got, _, _ := w.ReadRequest(r.ID)
	if got.State != RequestInstalled || got.LostStart(now) || !strings.Contains(got.StatusLine(now), "was not running") {
		t.Errorf("after y: %+v %q", got, got.StatusLine(now))
	}
	if _, err := os.Stat(w.RolePath("stats.md")); err != nil {
		t.Errorf("the installed identity is gone: %v", err)
	}
	if _, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Stats", Name: "web-stats", Why: "again"}, now); err != nil {
		t.Errorf("the lead's plain re-request: %v", err)
	}

	// n on a lost start closes it the same way.
	w2, _, r2, now2 := lostStart(t)
	if got, err := w2.DeclineRequest(r2.ID, now2); err != nil || got.State != RequestInstalled || got.LostStart(now2) {
		t.Errorf("n on a lost start: %+v %v", got, err)
	}
}

// ResolveLostStart answers nothing but a lost start, and only one whose
// identity is in roles/ as the request says; it never installs or starts.
func TestResolveLostStartRefusesAnythingElse(t *testing.T) {
	w, p, now := requestHome(t)
	waiting := askNew(t, w, p, now)
	running := func(string) (bool, error) { return true, nil }
	if _, err := w.ResolveLostStart(waiting.ID, now, running, ownsAll); !errors.Is(err, ErrNotLostStart) {
		t.Errorf("a waiting request: %v", err)
	}
	if _, err := os.Stat(w.RolePath("stats.md")); !os.IsNotExist(err) {
		t.Errorf("installed: %v", err)
	}
	if got, _, _ := w.ReadRequest(waiting.ID); got.State != RequestWaiting {
		t.Errorf("changed: %+v", got)
	}

	cases := map[string]func(w *Workspace, r *Request){
		"the file is gone": func(w *Workspace, r *Request) { _ = os.Remove(w.RolePath("stats.md")) },
		"another identity in it": func(w *Workspace, r *Request) {
			_ = os.WriteFile(w.RolePath("stats.md"), []byte(strings.Replace(testCraft, "Stats", "Other", 1)), 0o600)
		},
		"the request names a path": func(w *Workspace, r *Request) { r.Installed = "../stats.md" },
		"another file of roles":    func(w *Workspace, r *Request) { r.Installed = "literature.md" },
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			w, _, r, now := lostStart(t)
			spoil(w, &r)
			if err := w.writeRequest(r); err != nil {
				t.Fatal(err)
			}
			if _, err := w.ResolveLostStart(r.ID, now, running, ownsAll); err == nil {
				t.Error("recorded a lost start whose identity is not as the request says")
			}
			if got, _, _ := w.ReadRequest(r.ID); got.State != RequestApproving {
				t.Errorf("changed: %+v", got)
			}
		})
	}
}
