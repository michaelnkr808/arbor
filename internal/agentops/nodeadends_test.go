package agentops

import (
	"github.com/michaelnkr808/arbor/internal/ui"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The reason a merge was refused is in the first lines of the pane, not after
// the summary.
func TestFoldPaneStatesWhyItCannotMergeInItsFirstLines(t *testing.T) {
	r := newFoldRig(t, false)
	write(t, filepath.Join(r.pwt, "wip.txt"), "x\n")
	r.open(t)
	lines := strings.Split(r.st.AgentFoldView(), "\n")
	head := strings.Join(lines[:min(5, len(lines))], "\n")
	if !strings.Contains(head, "Can't merge now: parent's worktree has uncommitted changes") {
		t.Errorf("the first five lines lack the reason:\n%s", head)
	}
}

// The fold pane scrolls (Shift+arrows): a short pane shows a hint with the
// number of lines left, scrolling moves the text, and the end says so.
func TestFoldPaneScrolls(t *testing.T) {
	r := newFoldRig(t, false)
	r.open(t)
	const w, h = 50, 8
	top := r.st.RightPane(w, h)
	if !strings.Contains(top, "more lines: Shift+Down scrolls") || !strings.HasPrefix(top, "Fold ") {
		t.Fatalf("top of the pane:\n%s", top)
	}
	if !r.st.ScrollPane(3) {
		t.Fatal("an open fold pane did not take the scroll")
	}
	moved := r.st.RightPane(w, h)
	if moved == top || strings.HasPrefix(moved, "Fold ") {
		t.Errorf("scrolling did not move the text:\n%s", moved)
	}
	for i := 0; i < 20; i++ {
		r.st.ScrollPane(3)
		r.st.RightPane(w, h)
	}
	end := r.st.RightPane(w, h)
	if !strings.Contains(end, "n cancels") || !strings.Contains(end, "end (Shift+Up scrolls back)") {
		t.Errorf("the end of the pane:\n%s", end)
	}
	r.st.ScrollPane(-100)
	if back := r.st.RightPane(w, h); back != top {
		t.Errorf("scrolling back up did not return to the top:\n%s", back)
	}
	r.press(t, "n")
	if r.st.ScrollPane(3) {
		t.Error("the scroll was taken with no pane open")
	}
}

// No dead ends. Every y/n question puts the verb first and the y/n on the
// first line of the bar at 80 columns; the rest follows (on a second line).
func TestEveryConfirmPutsTheVerbAndYNOnTheFirstLineAt80Columns(t *testing.T) {
	const width = 80
	cases := []struct {
		kind string
		open func(t *testing.T) *foldRig
		verb string
		keys string // what the first line must carry besides the verb
	}{
		{"fold into a parent", func(t *testing.T) *foldRig { r := newFoldRig(t, false); r.open(t); return r }, "Merge ", "y/n"},
		{"fold into the project folder", func(t *testing.T) *foldRig { r := newFoldRig(t, true); r.open(t); return r }, "Merge ", "y/n"},
		{"fold that asks the parent", func(t *testing.T) *foldRig {
			r := newFoldRig(t, false)
			write(t, filepath.Join(r.pwt, "wip.txt"), "x\n")
			r.open(t)
			return r
		}, "Ask ", "y/n"},
		{"finish", func(t *testing.T) *foldRig { r := askedRig(t); openFinish(t, r); return r }, "Stop ", "y/n"},
		{"ship", func(t *testing.T) *foldRig { r := newFoldRig(t, true); r.ship(t); return r }, "Ship ", "y/n"},
		{"pause", func(t *testing.T) *foldRig { r := newFoldRig(t, true); r.pause(t); return r }, "Pause ", "y/n"},
	}
	for _, c := range cases {
		r := c.open(t)
		hint := r.st.ConfirmHint()
		first, rest := ui.SplitPrompt(hint, width)
		if !strings.HasPrefix(first, c.verb) {
			t.Errorf("%s: the question does not start with %q: %q", c.kind, c.verb, hint)
		}
		if !strings.Contains(first, c.keys) {
			t.Errorf("%s: the first line lacks %q: %q", c.kind, c.keys, first)
		}
		if w := ansi.StringWidth(" " + first); w > width {
			t.Errorf("%s: the first line is %d wide: %q", c.kind, w, first)
		}
		if rest == "" && ansi.StringWidth(" "+hint) > width {
			t.Errorf("%s: a wide question was not split: %q", c.kind, hint)
		}
	}
}
