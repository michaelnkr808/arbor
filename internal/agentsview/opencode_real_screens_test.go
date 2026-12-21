package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// The screens in testdata/opencode are what a real OpenCode 2.4.6 drew in a
// tmux pane, read the way Arbor reads a pane (capture-pane -p -S -20), at 44,
// 60, 80, 120 and 200 columns: the start screen before any session (home,
// home-nongit), sessions working on a prompt (working: the first prompt of a
// session, a shell command running, the command palette or the Find key
// pressed meanwhile, the answer being written), and idle sessions after an
// answer (idle: one in a folder outside git, one with a draft typed in the
// prompt, one taken right as the first answer ended). A file's name starts
// with what its screen shows.
func TestRealOpenCodeScreensReadAsTheyLook(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "opencode", "*.txt"))
	if err != nil || len(files) < 40 {
		t.Fatalf("%d screens: %v", len(files), err)
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(file)
		want := CodexStarting
		switch {
		case name == "working2-44.txt":
		case strings.HasPrefix(name, "working"):
			want = CodexWorking
		case strings.HasPrefix(name, "idle"), strings.HasPrefix(name, "home"):
			want = CodexIdle
		}
		if got, _ := OpenCodeScreen(string(b)); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// At 60 columns and wider the real spinner is eight cells of "■" and "⬝"
// right before "esc interrupt"; at 44 columns OpenCode cuts its words to
// "esc...upt" against the spinner, so that screen reads running.
func TestTheRealSpinnerIsTheMarkArborLooksFor(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "opencode", "working*.txt"))
	for _, file := range files {
		b, _ := os.ReadFile(file)
		lines := nonBlankTail(string(b), codexTailLines)
		words := strings.Fields(lines[len(lines)-1])
		if filepath.Base(file) == "working2-44.txt" {
			if strings.Contains(lines[len(lines)-1], openCodeInterrupt) {
				t.Errorf("%s: the narrow screen has the whole mark", file)
			}
			continue
		}
		if len(words) < 3 || !openCodeSpinner(words[0]) || utf8.RuneCountInString(words[0]) != 8 || words[1]+" "+words[2] != openCodeInterrupt {
			t.Errorf("%s: status row %q", file, lines[len(lines)-1])
		}
	}
}
