package agentops

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// while P writes its message the notice said
// "Folding wm: writing the summary...". It is a ship, not a fold.
func TestShipSaysShippingWhileItWritesTheDescription(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.cursor = r.child.ID
	prepared := r.st.BeginShip()()
	next, _ := r.st.Update(prepared)
	if next == nil {
		t.Fatalf("no summary started; notice %q", r.h.notice)
	}
	if !strings.HasPrefix(r.h.notice, "Shipping ") || strings.Contains(r.h.notice, "Folding") {
		t.Errorf("notice while the description is written = %q", r.h.notice)
	}
	// The bottom line is the hint, not the notice.
	if h := r.st.shipHint(); !strings.HasPrefix(h, "Shipping ") || !strings.Contains(h, "pull request description") {
		t.Errorf("bottom line while the description is written = %q", h)
	}
	drain(t, r.st, next)
}

// Regression: a worktree agent started from main (no fork point saved,
// since it was not branched from another agent) showed "Changes since the
// fork point: unknown (no fork point was recorded)", while D knew its base.
func TestShipAndFoldOfAnAgentWithoutASavedForkPointStillShowTheChanges(t *testing.T) {
	for _, ship := range []bool{true, false} {
		r := newFoldRig(t, true)
		r.child.ForkPoint = ""
		if ship {
			r.ship(t)
		} else {
			r.open(t)
		}
		view := r.st.AgentFoldView()
		if strings.Contains(view, "no fork point") || !strings.Contains(view, "Changes since the fork point: 1 files, +1 -0") {
			t.Errorf("ship %v pane:\n%s", ship, view)
		}
	}
}

// Regression: an agent started with c is titled by its name, so its pull
// request was titled just "wm". A one-word title gives way to the summary's
// first sentence; a real title stays.
func TestShipOfAnAgentTitledOnlyByItsNameTitlesThePullRequestFromTheSummary(t *testing.T) {
	r := newFoldRig(t, true)
	r.child.Title, r.child.ClaudeName = "wm", "wm"
	addOrigin(t, r)
	argsFile, _ := fakeGH(t, 0, "")
	r.ship(t)
	want := "Added b.txt with the greeting the parent asked for"
	if view := r.st.AgentFoldView(); !strings.Contains(view, want+"\n\n"+foldSummaryText) {
		t.Errorf("pane:\n%s", view)
	}
	r.press(t, "y")
	args, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(args), "--title\n"+want+"\n") {
		t.Errorf("gh args = %q", args)
	}
	if got := git(t, r.repo, "log", "-1", "--format=%s", "arbor/child"); got != want {
		t.Errorf("commit subject = %q", got)
	}
}

func TestPRTitleKeepsARealTitle(t *testing.T) {
	p := foldPlan{ChildName: "wm", Title: "branch: add b"}
	if got := p.prTitle("Did things. More."); got != "branch: add b" {
		t.Errorf("title = %q", got)
	}
	p.Title = "Refactor" // one word, but not the agent's name: a real title
	if got := p.prTitle("Did things. More."); got != "Refactor" {
		t.Errorf("one-word title = %q", got)
	}
	p.Title = ""
	if got := p.prTitle(""); got != "wm" {
		t.Errorf("empty summary title = %q", got)
	}
	p.Title = "wm"
	if got := p.prTitle("Added retries, e.g. for the fetch step. Then tests."); got != "Added retries, e.g. for the fetch step" {
		t.Errorf("title cut at an abbreviation: %q", got)
	}
	// First person and long: neutral, ends at a break.
	long := "I created notes-wm.md containing the single line \"Adds a short note file for the wm task\". Done."
	got := p.prTitle(long)
	if strings.HasPrefix(got, "I ") || !strings.HasSuffix(got, "…") || len([]rune(got)) > maxTitleRunes || !strings.HasPrefix(got, "Created notes-wm.md") {
		t.Errorf("long first-person title = %q", got)
	}
	// A first sentence that fits stays whole, commas and all.
	whole := "I added notes-wm.md with a single line, as the task asked. Done."
	if got := p.prTitle(whole); got != "Added notes-wm.md with a single line, as the task asked" {
		t.Errorf("a fitting sentence was cut: %q", got)
	}
	if got := neutralTitle(strings.Repeat("word ", 30)); len([]rune(got)) > maxTitleRunes || strings.HasSuffix(got, " ") || !strings.HasSuffix(got, "word…") {
		t.Errorf("long title not cut at a word break: %q", got)
	}
	p.ClaudeTitle = "Add a notes file"
	if got := p.prTitle(long); got != "Add a notes file" {
		t.Errorf("Claude Code's own title not used: %q", got)
	}
}

// Review: when the copy of the session and the transcript summary
// both fail, P keeps its plain message; the pane and the notice say why in
// plain words, and Claude Code's own messages go to the log.
func TestShipWhenBothSummariesFailShowsAPlainReasonAndLogsTheRawOnes(t *testing.T) {
	r := newFoldRig(t, true)
	useForkRefuser(r, errors.New("Claude Code stopped before it started: Not logged in · Please run /login"))
	r.ship(t)
	view := r.st.AgentFoldView()
	for _, raw := range []string{"Please run /login", "stopped before it started", "Failed to resume"} {
		if strings.Contains(view, raw) || strings.Contains(r.h.notice, raw) {
			t.Errorf("raw failure %q shown; notice %q pane:\n%s", raw, r.h.notice, view)
		}
	}
	if !strings.Contains(view, "not signed in") || !strings.Contains(view, "no summary was written") {
		t.Errorf("pane lacks the plain reason:\n%s", view)
	}
	logged := strings.Join(r.h.events, "\n")
	for _, raw := range []string{"Please run /login", "Failed to resume session"} {
		if !strings.Contains(logged, raw) {
			t.Errorf("the log lacks %q: %q", raw, r.h.events)
		}
	}
}

// An agent whose name is longer than 40 characters still gets the summary's
// first sentence as its commit and pull request title, not its own name (the
// name was cut to 40 for the plan, so it no longer matched the title).
func TestPRTitleIsNotALongAgentName(t *testing.T) {
	name := "refactor-the-queue-worker-retry-logic-now"
	n := &tree.Node{Title: name}
	p := foldPlan{ChildName: agentName(n), Title: common.CleanLine(n.Title, 70)}
	if p.ChildName != name {
		t.Fatalf("the agent's name was cut: %q", p.ChildName)
	}
	if got := p.prTitle("I moved the retry logic into the queue worker. Tests pass."); got != "Moved the retry logic into the queue worker" {
		t.Errorf("title = %q", got)
	}
}

// A first sentence that does not fit ends with a mark, or at a whole clause of
// at least 30 characters, never mid-sentence with nothing.
func TestNeutralTitleMarksACut(t *testing.T) {
	got := neutralTitle("I added notes.md containing a single line, \"hello\", and committed it as the final step of the task")
	if got != "Added notes.md containing a single line, \"hello\"" {
		t.Errorf("clause cut = %q", got)
	}
	got = neutralTitle("I rewrote the queue worker retry logic so every failed task waits longer between attempts than before")
	if !strings.HasSuffix(got, "…") || len([]rune(got)) > maxTitleRunes {
		t.Errorf("cut with no clause = %q", got)
	}
}
