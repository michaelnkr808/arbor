package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

func TestAnAgentRecognisedByItsMarksCarriesItsAskedName(t *testing.T) {
	r := newPollRig(t)
	r.specialist(t, func(a *pollAgent) {
		a.session = "api-reviewer-2"
		a.flags = "\t\t" + tmuxdesk.EncodeAskedOption("api-reviewer-2", "api-reviewer")
	})
	r.poll(t)
	rec, ok := r.s.agents.Recognised["term-r"]
	if !ok || rec.Asked != "api-reviewer" {
		t.Fatalf("recognised = %+v (ok %v), want the asked name api-reviewer", rec, ok)
	}
	r.h.project = r.api
	found := false
	for _, e := range r.s.TreeEntries() {
		if e.ID == "term-r" {
			found = true
			if e.StartedAsked != "api-reviewer" {
				t.Errorf("the tree entry carries asked name %q, so its record keeps the -2 for good", e.StartedAsked)
			}
		}
	}
	if !found {
		t.Error("no tree entry for the agent")
	}
}

func TestADigitInTheAskedNameIsNotCutToAnotherAgentsPrompt(t *testing.T) {
	build := func(t *testing.T, option string) *pollRig {
		r := newPollRig(t)
		r.specialist(t, func(a *pollAgent) {
			a.session = "api-7"
			a.args = launched(r.composedPrompt(t, r.api, "api", "Reviewer"))
			a.flags = option
		})
		r.poll(t)
		return r
	}
	r := build(t, "")
	if w := r.s.whoIs(sessionOf(t, r.s, "term-r")); w.origin != tracking.ByMarks {
		t.Fatalf("with no asked name the old shape rule no longer holds: origin %v", w.origin)
	}
	r = build(t, "\t\t"+tmuxdesk.EncodeAskedOption("api-7", "api-7"))
	if w := r.s.whoIs(sessionOf(t, r.s, "term-r")); w.origin == tracking.ByMarks {
		t.Error("api-7, asked as api-7, was proven Arbor's by the prompt of an agent called api")
	}
	if arborsName("api", "api-7", "", "api-7", nil) {
		t.Error("a /rename to api inside api-7 asked as api-7 was taken for Arbor's name")
	}
	if !arborsName("api", "api-7", "", "", nil) {
		t.Error("with no asked name the shape rule no longer holds")
	}
}
