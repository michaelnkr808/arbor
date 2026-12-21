package workspace

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// A running agent of the request's name is recorded as the project's
// specialist only when it is the one Arbor started in this project. Any
// other agent of the name (another project's, one Arbor did not start, a
// forged request's target) closes the request and is recorded as nothing.

func notOurs(string, string) (bool, error) { return false, nil }

// oursOnlyIn is the check of an agent Arbor started in project id under name.
func oursOnlyIn(id, name string) func(string, string) (bool, error) {
	return func(p, n string) (bool, error) { return p == id && n == name, nil }
}

func running(n string) func(string) (bool, error) {
	return func(x string) (bool, error) { return x == n, nil }
}

func TestAStaleApproveRecordsOnlyTheAgentStartedHere(t *testing.T) {
	w, p, now := requestHome(t)
	later := now.Add(approvingFor + time.Minute)
	stale := func(name string) Request {
		q, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Literature", Name: name, Why: "x"}, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.BeginApprove(q.ID, w.snap(t, q.ID), now, never, ownsAll); err != nil {
			t.Fatal(err)
		}
		return q
	}

	// The true case: the agent Arbor started in this project is recorded.
	q := stale("lit")
	res, err := w.BeginApprove(q.ID, w.snap(t, q.ID), later, running("lit"), oursOnlyIn(p.ID, "lit"))
	if err != nil || !res.AlreadyStarted || res.Closed {
		t.Fatalf("own agent: %+v %v", res, err)
	}
	if got, _, _ := w.ReadRequest(q.ID); got.State != RequestStarted || got.Outcome != "lit" {
		t.Errorf("own agent: %+v", got)
	}

	// Another project's agent, or one Arbor did not start: closed, nothing recorded.
	for name, ours := range map[string]func(string, string) (bool, error){
		"another project's or not Arbor's": oursOnlyIn("some-other-project", "lit2"),
		"no check at all":                  nil,
		"nothing is ours":                  notOurs,
	} {
		t.Run(name, func(t *testing.T) {
			q := stale("lit2")
			res, err := w.BeginApprove(q.ID, w.snap(t, q.ID), later, running("lit2"), ours)
			if err != nil || !res.Closed || res.AlreadyStarted || res.Why == "" {
				t.Fatalf("foreign agent: %+v %v", res, err)
			}
			got, _, _ := w.ReadRequest(q.ID)
			if got.State == RequestStarted || got.Outcome != "" || got.Open(later) {
				t.Errorf("a foreign agent was recorded or the request stayed open: %+v", got)
			}
			if s := got.StatusLine(later); !strings.Contains(s, "not as an agent Arbor started") || !strings.Contains(s, "stop it and have the lead ask again") || !strings.Contains(res.Why, "or ask under another name") {
				t.Errorf("status %q", got.StatusLine(later))
			}
			// The name is free again for the lead's next request.
			if _, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Literature", Name: "lit3", Why: "x"}, later); err != nil {
				t.Errorf("a closed request still holds things: %v", err)
			}
		})
		// the next case needs a fresh name
		w, p, now = requestHome(t)
		later = now.Add(approvingFor + time.Minute)
	}

	// A check that cannot tell refuses, and leaves the request as it was.
	w, p, now = requestHome(t)
	later = now.Add(approvingFor + time.Minute)
	q = stale("lit4")
	broken := func(string, string) (bool, error) { return false, errors.New("tmux is not answering") }
	if _, err := w.BeginApprove(q.ID, w.snap(t, q.ID), later, running("lit4"), broken); err == nil || !strings.Contains(err.Error(), "can't tell whether lit4 was started by Arbor") {
		t.Errorf("a check that failed: %v", err)
	}
	if got, _, _ := w.ReadRequest(q.ID); got.State != RequestApproving {
		t.Errorf("a failed check changed the request: %+v", got)
	}
}

func TestALostStartRecordsOnlyTheAgentStartedHere(t *testing.T) {
	// The true case.
	w, p, r, now := lostStart(t)
	res, err := w.ResolveLostStart(r.ID, now, running("web-stats"), oursOnlyIn(p.ID, "web-stats"))
	if err != nil || !res.AlreadyStarted || res.Closed {
		t.Fatalf("own agent: %+v %v", res, err)
	}

	for name, ours := range map[string]func(string, string) (bool, error){
		"another project's or not Arbor's": oursOnlyIn("some-other-project", "web-stats"),
		"no check at all":                  nil,
		"nothing is ours":                  notOurs,
	} {
		t.Run(name, func(t *testing.T) {
			w, _, r, now := lostStart(t)
			res, err := w.ResolveLostStart(r.ID, now, running("web-stats"), ours)
			if err != nil || !res.Closed || res.AlreadyStarted || res.Why == "" {
				t.Fatalf("foreign agent: %+v %v", res, err)
			}
			got, _, _ := w.ReadRequest(r.ID)
			if got.State != RequestInstalled || got.Outcome != "" || got.LostStart(now) {
				t.Errorf("a foreign agent was recorded or the request stayed open: %+v", got)
			}
			if !strings.Contains(got.StatusLine(now), "not as an agent Arbor started") {
				t.Errorf("status %q", got.StatusLine(now))
			}
		})
	}

	// A check that cannot tell refuses, and the lost start stays answerable.
	w, _, r, now = lostStart(t)
	broken := func(string, string) (bool, error) { return false, errors.New("tmux is not answering") }
	if _, err := w.ResolveLostStart(r.ID, now, running("web-stats"), broken); err == nil {
		t.Error("a check that failed was taken for an answer")
	}
	if got, _, _ := w.ReadRequest(r.ID); !got.LostStart(now) {
		t.Errorf("a failed check changed the request: %+v", got)
	}
}
