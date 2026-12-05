package agentops

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/llm"
)

// Tokensave: short summaries with a length cap, the same
// text as the pull request body, and the smaller model for summaries.

func TestCapSummaryKeepsShortTextAndCutsLongTextAtASentence(t *testing.T) {
	if got := capSummary("  Added b.txt.\nIt says hello.  "); got != "Added b.txt. It says hello." {
		t.Errorf("a short summary changed: %q", got)
	}
	long := strings.Repeat("It changed a thing for a reason. ", 40) // about 1300 characters
	got := capSummary(long)
	if n := utf8.RuneCountInString(got); n > MaxSummaryRunes {
		t.Errorf("the cap let %d characters through (limit %d)", n, MaxSummaryRunes)
	}
	if !strings.HasSuffix(got, "reason.") {
		t.Errorf("the cut did not fall at the end of a sentence: ...%q", got[len(got)-20:])
	}
	// no sentence end at all: cut at a word with an ellipsis
	words := capSummary(strings.Repeat("word ", 300))
	if n := utf8.RuneCountInString(words); n > MaxSummaryRunes || !strings.HasSuffix(words, "…") {
		t.Errorf("word cut: %d characters, ends %q", n, words[len(words)-6:])
	}
}

func TestAFoldSummaryTheModelWritesTooLongIsCut(t *testing.T) {
	r := newFoldRig(t, true)
	r.fake.Chunks = []string{strings.Repeat("It changed a thing for a reason. ", 60)}
	r.ship(t)
	if n := utf8.RuneCountInString(r.st.fold.Summary); n > MaxSummaryRunes {
		t.Errorf("the summary kept %d characters (limit %d)", n, MaxSummaryRunes)
	}
	for _, req := range r.fake.Requests {
		var asked bool
		for _, msg := range req.Conversation {
			for _, b := range msg.Blocks {
				asked = asked || strings.Contains(b.Text, "two or three sentences")
			}
		}
		if !asked {
			t.Errorf("the summary request did not carry the short prompt: %+v", req)
		}
	}
}

func TestThePullRequestBodyIsTheSameShortText(t *testing.T) {
	r := newFoldRig(t, true)
	addOrigin(t, r)
	argsFile, _ := fakeGH(t, 0, "")
	r.ship(t)
	shown := r.st.fold.Summary
	r.press(t, "y")
	body, _ := os.ReadFile(argsFile + ".body")
	if string(body) != shown {
		t.Errorf("the PR body is not the summary the pane showed (%q):\n%s", shown, body)
	}
}

func TestSummariesUseTheSmallModelAndItIsOffWhenAskedTo(t *testing.T) {
	var built []string
	r := newFoldRig(t, true)
	r.st.Factory = func(_, model, _ string) (llm.Provider, error) { built = append(built, model); return r.fake, nil }
	r.h.model, r.h.small = "big-model", "haiku"
	r.ship(t)
	if len(built) == 0 || built[len(built)-1] != "haiku" {
		t.Errorf("the ship summary was built on %v, want haiku", built)
	}
	r2 := newFoldRig(t, true)
	built = nil
	r2.st.Factory = func(_, model, _ string) (llm.Provider, error) { built = append(built, model); return r2.fake, nil }
	r2.h.model, r2.h.small = "big-model", ""
	r2.ship(t)
	if len(built) == 0 || built[len(built)-1] == "haiku" {
		t.Errorf("with the setting off the summary was built on %v", built)
	}
}
