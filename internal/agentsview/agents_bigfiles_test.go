package agentsview

import (
	"errors"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// The large-files warning comes before anything is written: the normal
// path stays Enter, b, text, Enter, and only the big case asks again.

func TestBigUntrackedFilesWarnBeforeAnythingIsWrittenAndAskASecondEnter(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.g.untracked = 80 << 20
	r.ask(t)
	r.enter(t, "go")
	if len(r.g.calls) != 0 || len(r.opts) != 0 {
		t.Fatalf("something ran before the warning was answered: %v", r.g.calls)
	}
	h := r.s.agents.Prompt.Header
	if !strings.Contains(h, "about 80 MB") || !strings.Contains(h, "Enter again starts anyway, Esc cancels") {
		t.Errorf("the prompt does not carry the warning: %q", h)
	}
	if r.s.agents.Prompt.branch == nil {
		t.Fatal("the question closed: the second Enter has nothing to answer")
	}
	// the second Enter goes ahead
	r.enter(t, "go")
	if got := strings.Join(r.g.calls, ","); got != "snapshot,slug,worktree:snap123,start,started" {
		t.Errorf("after the second Enter: %q", got)
	}
}

func TestBigUntrackedWarningCancelsWithEscSmallOnesNeverAskAndUnknownGoesOn(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.g.untracked = 80 << 20
	r.ask(t)
	r.enter(t, "go")
	plan := r.s.agents.Prompt.branch
	r.s.ClosePrompt() // Esc
	if len(r.g.calls) != 0 {
		t.Errorf("Esc after the warning still made something: %v", r.g.calls)
	}
	// a size result that arrives after Esc is dropped
	if cmd := r.s.handleBranchSize(branchSizeMsg{Plan: plan, Bytes: 1}); cmd != nil {
		t.Error("a result for a closed question started something")
	}
	// small: one Enter does everything
	s := newBranchRig(t, tree.RuntimeClaude)
	s.g.untracked = 1 << 20
	s.branch(t, "go")
	if got := strings.Join(s.g.calls, ","); got != "snapshot,slug,worktree:snap123,start,started" {
		t.Errorf("small files: %q", got)
	}
	if strings.Contains(s.s.agents.Prompt.Header, "Warning:") {
		t.Errorf("a small branch was warned: %q", s.s.agents.Prompt.Header)
	}
	// an unreadable size goes on: the snapshot refuses what must be refused
	u := newBranchRig(t, tree.RuntimeClaude)
	u.g.untrackedErr = errors.New("not a repo")
	u.branch(t, "go")
	if len(u.opts) != 1 {
		t.Errorf("an unreadable size stopped the branch: %q", u.h.notice)
	}
}
