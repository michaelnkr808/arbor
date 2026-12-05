//go:build live

package app

// A live check of the review action. It is skipped unless built with -tags
// live and ARBOR_LIVE_REPO is set to a throwaway repository that has a main
// branch and a checked-out feature branch with a planted bug. It runs the
// real codex (the Reviewer role) and the real claude on haiku (the Quick
// role) through the whole screen flow: R, the picker, the run, the findings.
// gh is never run. Both tools run on the owner's subscriptions, with the API
// key variables stripped by their wrappers.
//
//	ARBOR_LIVE_REPO=/path/to/repo go test ./internal/app -tags live -run ReviewLive -v

import (
	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/review"
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/codexcli"
)

func TestReviewLive(t *testing.T) {
	repo := os.Getenv("ARBOR_LIVE_REPO")
	if repo == "" {
		t.Skip("ARBOR_LIVE_REPO is not set")
	}
	e := newReviewEnv(t)
	e.m.reviewDeps = review.Deps{} // the real codex and gh
	if bin := os.Getenv("ARBOR_LIVE_CODEX_BIN"); bin != "" {
		// A wrapper script that runs the real codex and logs the calls and
		// thread ids, so the run can be checked afterwards.
		e.m.reviewDeps.Codex = func() *codexcli.Client {
			c := codexcli.New()
			c.Bin = bin
			return c
		}
	}
	e.m.tv.Factory = agentops.NewProvider // the real claude
	e.m.agents.Inner().Worktrees = map[string][]agentsview.WorkerWorktree{e.a.ID: {{Dir: repo, Branch: "feature", Known: true}}}
	e.writeRole(t, "quick.md", "---\nname: Quick\nkind: review\nbackend: claudecode\nmodel: haiku\neffort: low\n---\nYou are a terse code reviewer. Report concrete bugs as file:line, one line each.\n")

	for _, role := range []string{"Reviewer", "Quick"} {
		e.openPicker(t)
		e.runReview(t, role)
		rv := e.m.review
		if rv.Problem != "" {
			t.Fatalf("%s: the review failed: %s", role, rv.Problem)
		}
		if rv.Note != "" {
			t.Errorf("%s: note %q (a Codex session may have been left behind)", role, rv.Note)
		}
		t.Logf("%s findings:\n%s", role, rv.Findings)
		if !strings.Contains(rv.Findings, "calc.go") {
			t.Errorf("%s: the findings do not mention calc.go", role)
		}
		t.Logf("%s view:\n%s", role, e.m.View())
		press(e.m, "esc")
	}
	t.Logf("log:\n%s", e.today(t))
}
