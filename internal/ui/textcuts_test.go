package ui

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A description is cut at a word, never through one.
func TestWordCutStopsAtAWord(t *testing.T) {
	got := WordCut("show the agent beside Arbor (a project: jump to its agent)", 30)
	if got != "show the agent beside Arbor (a…" && got != "show the agent beside Arbor…" {
		t.Errorf("got %q", got)
	}
	if strings.HasSuffix(got, "(a…") {
		t.Errorf("cut inside a word: %q", got)
	}
	if w := ansi.StringWidth(got); w > 30 {
		t.Errorf("%q is %d wide", got, w)
	}
	if WordCut("short", 30) != "short" {
		t.Error("a text that fits was changed")
	}
}

func TestPathCutKeepsTheLastFolder(t *testing.T) {
	p := "/private/tmp/claude-501/s/694928181647/t38-webapp"
	for w := 12; w <= len(p); w++ {
		got := PathCut(p, w)
		if ansi.StringWidth(got) > w {
			t.Fatalf("width %d: %q is %d wide", w, got, ansi.StringWidth(got))
		}
		if !strings.HasSuffix(got, "t38-webapp") {
			t.Fatalf("width %d: last folder lost: %q", w, got)
		}
	}
	if got := PathCut(p, 20); !strings.HasPrefix(got, "…/") {
		t.Errorf("got %q", got)
	}
	if got := PathCut("/a/b/c", 20); got != "/a/b/c" {
		t.Errorf("a path that fits was changed: %q", got)
	}
	if got := PathCut("/a/very-long-folder-name", 8); ansi.StringWidth(got) > 8 || !strings.HasSuffix(got, "name") {
		t.Errorf("got %q", got)
	}
}

// A branch name is cut after a whole segment, keeping its start and its end.
func TestSegmentCutKeepsWholeSegments(t *testing.T) {
	name := "add-a-file-child-txt-containing-hello"
	for w := 12; w < len(name); w++ {
		got := SegmentCut(name, w)
		if ansi.StringWidth(got) > w {
			t.Fatalf("width %d: %q is wider", w, got)
		}
		head, tail, ok := strings.Cut(got, "…")
		if !ok {
			t.Fatalf("width %d: %q has no …", w, got)
		}
		if !strings.HasPrefix(name, head) || !strings.HasSuffix(name, tail) {
			t.Fatalf("width %d: %q is not the name's start and end", w, got)
		}
		if next := name[len(head)]; next != '-' {
			t.Errorf("width %d: %q cuts the word that goes on with %q", w, got, name[len(head):])
		}
		if !strings.HasPrefix(tail, "-") {
			t.Errorf("width %d: %q starts its end inside a word", w, got)
		}
	}
	if SegmentCut(name, 80) != name {
		t.Error("a name that fits was cut")
	}
}

// A notice wraps onto more rows so its point shows; only a very long one is cut,
// at a word.
func TestWrapNoteKeepsThePoint(t *testing.T) {
	msg := "Couldn't show it beside Arbor: that pane is already shown by another Arbor window"
	lines := WrapNote(msg, 40, 3)
	if joined := strings.Join(lines, " "); joined != msg {
		t.Errorf("the notice changed or was cut: %q", lines)
	}
	if len(lines) < 2 {
		t.Errorf("a notice twice the width stayed on one line: %q", lines)
	}
	long := WrapNote(strings.Repeat("word ", 60), 30, 3)
	if len(long) != 3 || !strings.HasSuffix(long[2], "…") {
		t.Errorf("a too-long notice: %q", long)
	}
	for _, l := range long {
		if ansi.StringWidth(l) > 28 {
			t.Errorf("line %q is too wide", l)
		}
	}
}

// A long folder path in a notice is written short: ~ for the home folder, the
// last two parts otherwise.
func TestShortPathsShortensLongPaths(t *testing.T) {
	long := "/private/tmp/claude-501/-Users-someone-Desktop-Arbor/dc58d51d/arbor-home/worktrees/proj/wm"
	got := ShortPaths("Merged into arbor/wm in " + long + ", told the parent")
	if strings.Contains(got, "/private/tmp") || !strings.Contains(got, "…/proj/wm") {
		t.Errorf("got %q", got)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "/" {
		if got := ShortPaths("opened " + home + "/a/b"); got != "opened ~/a/b" {
			t.Errorf("home: got %q", got)
		}
	}
	for _, same := range []string{"see https://github.com/owner/name/pull/3", "in /a/b", "the /tmp/x/y folder"} {
		if got := ShortPaths(same); got != same {
			t.Errorf("%q changed to %q", same, got)
		}
	}
}

// At every width the key list shows every description whole (wrapped under
// itself where one is long), and the key column stays narrow.
func TestHelpShowsEveryDescriptionAtEveryWidth(t *testing.T) {
	v := HelpView{Title: "the one screen", Keys: HelpKeysForOne(true)}
	for _, w := range []int{80, 100, 120, 160, 200} {
		screen := ansi.Strip(RenderHelp(v, w, 300))
		if strings.Contains(screen, "…") {
			t.Errorf("width %d: a description is cut:\n%s", w, screen)
		}
		flat := strings.Join(strings.Fields(strings.NewReplacer("│", " ").Replace(screen)), " ")
		for _, k := range v.Keys {
			words := strings.Fields(k.Does)
			if !strings.Contains(flat, words[len(words)-1]) {
				t.Errorf("width %d: the end of %q is missing", w, k.Does)
			}
		}
		for _, l := range strings.Split(screen, "\n") {
			if strings.Contains(l, "show the agent beside Arbor") {
				if i := strings.Index(l, "show the"); i > 20 {
					t.Errorf("width %d: the key column is too wide (descriptions start at column %d): %q", w, i, l)
				}
			}
		}
	}
}

// A list longer than the window scrolls, and says so.
func TestHelpScrolls(t *testing.T) {
	v := HelpView{Title: "x", Keys: HelpKeysForOne(true)}
	if HelpMaxScroll(v, 120, 20) == 0 {
		t.Fatal("expected the list to be longer than a 20-row window")
	}
	first := ansi.Strip(RenderHelp(v, 120, 20))
	v.Scroll = HelpMaxScroll(v, 120, 20)
	last := ansi.Strip(RenderHelp(v, 120, 20))
	if first == last || !strings.Contains(first, "j/k scroll") || !strings.Contains(last, "quit") {
		t.Errorf("first:\n%s\nlast:\n%s", first, last)
	}
}

// The welcome names c only where c works.
func TestWelcomeInTheInboxHasNoStartKey(t *testing.T) {
	list := ansi.Strip(strings.Join(RenderOneWelcome(60, 12, false), "\n"))
	inbox := ansi.Strip(strings.Join(RenderOneWelcome(60, 12, true), "\n"))
	if !strings.Contains(list, "start a new agent") || strings.Contains(inbox, "start a new agent") {
		t.Errorf("list:\n%s\ninbox:\n%s", list, inbox)
	}
}

// A question wraps at 60 columns with its y/n kept, and a folder path written short.
func TestWrapPromptKeepsTheYN(t *testing.T) {
	q := "Merge arbor/refactor-the-queue-worker-retry-logic into main? y/n (in /private/tmp/claude-501/-Users-someone/0081ca35/scratchpad/eppobkh; p opens a pull request instead, e edits)"
	for _, w := range []int{40, 60, 80} {
		for _, rows := range []int{2, 3} {
			lines := WrapPrompt(q, w, rows)
			joined := strings.Join(lines, " ")
			if len(lines) > rows || !strings.Contains(joined, "y/n") || strings.Contains(joined, "/private/tmp") {
				t.Errorf("width %d rows %d: %q", w, rows, lines)
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > w-2 {
					t.Errorf("width %d: %q is too wide", w, l)
				}
			}
		}
	}
	long := "Arbor has no record of starting refactor-the-queue-worker-retry-logic-now. End it and take it off the list? Its conversation stays saved. y/n (only its Claude process ends; its worktree and branch are kept)"
	if lines := WrapPrompt(long, 60, 3); !strings.Contains(strings.Join(lines, " "), "y/n") || len(lines) > 3 {
		t.Errorf("%q", lines)
	}
}

// A path under another project is shortened too.
func TestShortPathsShortensAPathUnderAnotherProject(t *testing.T) {
	got := ShortPaths("origin pushes to /Users/someone/code/other-project/internal/deep/folder, which is not ours")
	if !strings.Contains(got, "…/deep/folder,") || strings.Contains(got, "other-project") {
		t.Errorf("got %q", got)
	}
}

// A panel title is cut at a segment break, not mid-word.
func TestBoxTitleCutsAtASegment(t *testing.T) {
	got := ansi.Strip(ThemeBox([]string{""}, 30, "Fold refactor-the-queue-worker-retry-logic-now", false))
	top := strings.Split(got, "\n")[0]
	if !strings.Contains(top, "Fold refactor…-") || !strings.Contains(top, "-now ") || strings.Contains(top, "logic-no…") {
		t.Errorf("title: %q", top)
	}
}

// No word of a key is split across lines, at any width.
func TestHelpKeyColumnNeverSplitsAWord(t *testing.T) {
	v := HelpView{Title: "x", Keys: []HelpKey{
		{Keys: ":identities :specialist :lead", Does: "open the lists of things"},
		{Keys: "a e d h x < > g", Does: "panel keys"},
		{Keys: "j/k", Does: "move"},
	}}
	for _, w := range []int{40, 80, 120} {
		flat := strings.Fields(strings.ReplaceAll(ansi.Strip(RenderHelp(v, w, 40)), "│", " "))
		for _, want := range []string{":identities", ":specialist", ":lead"} {
			if !slices.Contains(flat, want) {
				t.Errorf("width %d: %q is split or missing: %v", w, want, flat)
			}
		}
	}
}
