package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// Esc hides the shown agent, the border names the way back from the
// owner's own tmux, the preview says how to answer, and skip is never implicit.

func TestEscPutsTheShownAgentBackAndSaysSoInTheHint(t *testing.T) {
	r, fs := labelRig(t)
	fs.origins = map[string]string{"%8": "bg"} // s2 is beside Arbor
	r.s.syncLabels()
	if got, want := r.s.ShownHint().Text(), "Esc hides"; got != want {
		t.Fatalf("hint = %q, want %q", got, want)
	}
	cmd, used := r.key("esc")
	if !used || cmd != nil || fs.hides != 1 {
		t.Fatalf("esc: used %v, hides %d, notice %q", used, fs.hides, r.h.notice)
	}
	if !strings.Contains(r.h.notice, "back where it came from") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestEscWithNothingShownIsNotTakenAndAdvertisedNowhere(t *testing.T) {
	r, fs := labelRig(t)
	if cmd, used := r.key("esc"); used || cmd != nil || fs.hides != 0 {
		t.Errorf("esc with nothing shown: used %v hides %d", used, fs.hides)
	}
	if got := r.s.ShownHint(); got != (ui.Hint{}) {
		t.Errorf("hint with nothing shown = %q", got)
	}
}

func TestSpaceFoldsHeadingsTheWorkersLineAndFinishedAndNothingElse(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", "idle", threeWorkersAndADoneOne()...)
	// the workers line opens and closes
	s.agents.CursorKey = "workers:claude:L1"
	s.handleAgentsKey(keyRunes(" "))
	if !hasRow(s, "worker:L1:w1") {
		t.Error("space on the workers line did not open it")
	}
	s.handleAgentsKey(keyRunes(" "))
	if hasRow(s, "worker:L1:w1") {
		t.Error("the second space did not close it")
	}
	// a project heading folds and opens
	s.agents.CursorKey = "head:" + alpha.ID
	s.handleAgentsKey(keyRunes(" "))
	if hasRow(s, "workers:claude:L1") {
		t.Error("space on the project heading did not fold the project")
	}
	s.handleAgentsKey(keyRunes(" "))
	if !hasRow(s, "workers:claude:L1") {
		t.Error("the second space did not open the project")
	}
	// a plain agent row has nothing to fold: space says so
	s.agents.CursorKey = "claude:L1"
	if cmd, used := s.handleAgentsKey(keyRunes(" ")); cmd != nil || !used {
		t.Errorf("space on an agent: used %v", used)
	}
}

func TestPreviewListsTheOptionsWithAThenOneToN(t *testing.T) {
	if got := ui.AnswerHint(3); got != "A then 1-3" {
		t.Errorf("AnswerHint(3) = %q", got)
	}
	d := ui.ClaudeDetail{Name: "agent", Slim: true, Hint: "A then 1-2 · F shows it", AnswerKeys: "A then 1-2",
		Answer: []string{"Do this?", "", "Options (A answers):", "  1  yes", "  2  no"}, AnswerOptions: 3}
	out := ui.RenderClaudeDetail(d, 60, 14)
	for _, want := range []string{"1  yes", "2  no", "A then 1-2"} {
		if !strings.Contains(out, want) {
			t.Errorf("preview lacks %q:\n%s", want, out)
		}
	}
}

// ---- skip is never implicit ----

func TestResumeKeepsSkipOnlyWhenItWasRecordedAndOtherwiseAsks(t *testing.T) {
	for _, recorded := range []bool{false, true} {
		r := newBranchRig(t, tree.RuntimeClaude)
		wt := filepath.Join(t.TempDir(), "wt")
		if err := os.MkdirAll(wt, 0o755); err != nil {
			t.Fatal(err)
		}
		r.h.home = t.TempDir()
		writeLines(t, filepath.Join(claudeSessionDir(r.h.home, wt), "sess-1.jsonl"), `{}`)
		skipOn := true
		r.s.agents.PickerSkip = &skipOn // the picker's line is on, and must not leak into a resume
		// recorded: the agent's own node says it was started with skip, and the
		// caller passes that; a record of another agent under the name never counts.
		r.s.agents.Started = map[string]StartedAgent{"arbor-worker": {At: time.Now(), Skip: !recorded}}
		if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", wt, "arbor-worker", recorded); err != nil {
			t.Fatal(err)
		}
		if got := r.opts[0].SkipPermissions; got != recorded {
			t.Errorf("recorded %v: resume skip = %v", recorded, got)
		}
	}
}

func TestBranchNeverSkipsWhateverThePickerSays(t *testing.T) {
	skipOn := true
	r := newBranchRig(t, tree.RuntimeClaude)
	r.s.agents.PickerSkip = &skipOn
	r.branch(t, "try the other way")
	if len(r.opts) != 1 || r.opts[0].SkipPermissions {
		t.Errorf("branch opts = %+v", r.opts)
	}
}

func TestThePickerSkipFollowsOnlyTheSettingOrTab(t *testing.T) {
	s, h, _, _ := newState(t)
	if s.pickerSkip() {
		t.Error("skip is on with no setting and no Tab")
	}
	h.defaultSkip = true
	if !s.pickerSkip() {
		t.Error("default_permissions=skip did not turn skip on")
	}
	off := false
	s.agents.PickerSkip = &off
	if s.pickerSkip() {
		t.Error("Tab (off) did not win over the setting")
	}
}

func TestAgentOptionsHaveTheSkipFlagOnlyWhenThePickerSaysSkip(t *testing.T) {
	s, _, alpha, _ := newState(t)
	_ = alpha
	for _, skip := range []bool{false, true} {
		c := AgentChoice{Kind: ChoicePlain, PickSkip: skip}
		opts, problem := s.AgentOptions(c, "n1")
		if problem != "" || opts.SkipPermissions != skip {
			t.Errorf("plain, picker skip %v: opts %+v problem %q", skip, opts, problem)
		}
	}
}
