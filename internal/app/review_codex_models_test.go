package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/review"
)

const modelsCodexScript = `#!/bin/sh
echo "$*" >> "$FAKE_REVIEW_LOG"
if [ "$1" = debug ]; then
  if [ -n "$FAKE_MODELS_FAIL" ]; then echo broken >&2; exit 1; fi
  echo '{"models":[{"slug":"gpt-a","visibility":"list"},{"slug":"gpt-b","visibility":"list"},{"slug":"gpt-h","visibility":"hide"}]}'
fi
exit 0
`

func (e *reviewEnv) useModelsCodex(t *testing.T) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "codex")
	writeFile(t, bin, strings.NewReplacer("$FAKE_REVIEW_LOG", e.log, "$FAKE_MODELS_FAIL", os.Getenv("FAKE_MODELS_FAIL")).Replace(modelsCodexScript))
	e.m.reviewDeps.Codex = func() *codexcli.Client {
		c := codexcli.New()
		c.Bin = bin
		return c
	}
}

func (e *reviewEnv) modelReads(t *testing.T) int {
	n := 0
	for _, c := range e.calls(t) {
		if c == "debug models" {
			n++
		}
	}
	return n
}

func (e *reviewEnv) openPickerWithCmd(t *testing.T) tea.Cmd {
	t.Helper()
	pointAtInjectedAgent(e.m)
	var found tea.Cmd
	for _, c := range feed(e.m, command(e.m, "review")) {
		if c != nil {
			found = c
		}
	}
	if !e.m.reviewPickerOpen() {
		t.Fatalf("no picker; notice %q", e.m.notice)
	}
	return found
}

func TestThePickerOnTheCodexReviewerReadsTheListOnceAndOffersIt(t *testing.T) {
	e := newReviewEnv(t)
	e.useModelsCodex(t)
	cmd := e.openPickerWithCmd(t)
	if cmd == nil {
		t.Fatal("opening on the Codex Reviewer started no read")
	}
	if e.modelReads(t) != 0 {
		t.Fatal("the read ran before its command was run")
	}
	before := e.m.review.Models[0].Options
	feed(e.m, cmd)
	if e.modelReads(t) != 1 {
		t.Fatalf("reads: %d", e.modelReads(t))
	}
	if got := e.m.codexModels; !slices.Equal(got, []string{"gpt-a", "gpt-b"}) {
		t.Fatalf("host list %q", got)
	}
	got := e.m.review.Models[0].Options
	if !slices.Contains(got, "gpt-a") || !slices.Contains(got, "gpt-b") || len(got) <= len(before) {
		t.Errorf("picker row %q (was %q)", got, before)
	}
	pressCmd(e.m, "esc")
	if e.m.review != nil {
		t.Fatal("esc did not close the picker")
	}
	if cmd := e.openPickerWithCmd(t); cmd != nil {
		t.Error("a second picker started a second read")
	}
	if !slices.Contains(e.m.review.Models[0].Options, "gpt-b") {
		t.Errorf("the next picker lacks the list: %q", e.m.review.Models[0].Options)
	}
	if e.modelReads(t) != 1 {
		t.Errorf("reads: %d", e.modelReads(t))
	}
}

func TestAFailedReadLeavesTheShortListAndOneLogLine(t *testing.T) {
	e := newReviewEnv(t)
	t.Setenv("FAKE_MODELS_FAIL", "1")
	e.useModelsCodex(t)
	cmd := e.openPickerWithCmd(t)
	before := slices.Clone(e.m.review.Models[0].Options)
	notice := e.m.notice
	feed(e.m, cmd)
	if e.m.codexModels != nil || !slices.Equal(e.m.review.Models[0].Options, before) || e.m.notice != notice {
		t.Errorf("a failure changed the screen: list %q row %q notice %q", e.m.codexModels, e.m.review.Models[0].Options, e.m.notice)
	}
	if n := strings.Count(e.today(t), "Codex model list not read"); n != 1 {
		t.Errorf("log lines: %d\n%s", n, e.today(t))
	}
	pressCmd(e.m, "esc")
	if cmd := e.openPickerWithCmd(t); cmd != nil {
		t.Error("a failed read was tried again in the same run")
	}
}

func TestAMessageFromAReadAfterThePickerClosedStillKeepsTheList(t *testing.T) {
	e := newReviewEnv(t)
	cmd, ok := e.m.reviewUpdate(review.ModelsMsg{Names: []string{"gpt-z"}})
	if !ok || cmd != nil || !slices.Equal(e.m.codexModels, []string{"gpt-z"}) {
		t.Errorf("ok %v cmd %v list %q", ok, cmd != nil, e.m.codexModels)
	}
}
