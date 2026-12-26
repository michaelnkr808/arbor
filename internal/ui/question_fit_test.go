package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func waitingDetails() map[string]ClaudeDetail {
	claude := []string{"Bash command", "Remove the old build", "│ rm -rf build/one build/two build/three build/four build/five && echo removed the old build", "│ touch build/done", "Do you want to proceed?",
		"", "Options (A answers):", "  1  Yes", "  2  Yes, and always allow access to /tmp/some/long/folder/of/the/project from this project", "  3  No"}
	codex := []string{"Would you like to run the following command?", "Environment: local", "Reason: the build folder is stale and must go before the next build can start", "$ rm -rf build/one build/two build/three build/four && touch build/done",
		"", "Options (A answers):", "  1  Yes, proceed", "  2  Yes, and don't ask again for commands that start with rm -rf build/one build/two", "  3  No, and tell Codex what to do differently"}
	out := map[string]ClaudeDetail{}
	for name, answer := range map[string][]string{"claude": claude, "codex": codex} {
		for _, slim := range []bool{false, true} {
			out[fmt.Sprintf("%s slim=%v", name, slim)] = ClaudeDetail{Name: "plucky-oak", Project: "proj", State: "needs you", Reason: "a permission", Started: "2 minutes ago",
				Worktree: "/some/path/to/the/worktree", Title: "a title", ExtraFlags: "--verbose", ActionNote: "a note", Hint: "A then 1-3", Last: "the last message", Slim: slim,
				Answer: answer, AnswerOptions: 4}
		}
	}
	return out
}

func TestAShortDetailSaysWhenTheQuestionIsCut(t *testing.T) {
	for name, d := range waitingDetails() {
		for _, width := range []int{38, 60, 109} {
			whole := strings.Split(RenderClaudeDetail(d, width, 200), "\n")
			question := wrapAll(d.Answer[:len(d.Answer)-5], width)
			fitted := 0
			for height := 1; height <= 60; height++ {
				where := fmt.Sprintf("%s %dx%d", name, width, height)
				out := RenderClaudeDetail(d, width, height)
				lines := strings.Split(out, "\n")
				if len(lines) > height {
					t.Errorf("%s: %d lines", where, len(lines))
				}
				shown, notices := 0, 0
				for _, l := range lines {
					if ansi.StringWidth(l) > width {
						t.Errorf("%s: too wide: %q", where, l)
					}
					if strings.HasPrefix(l, "… ") && strings.Contains(l, "hidden") {
						notices++
					}
				}
				for _, q := range question {
					if strings.Contains("\n"+out+"\n", "\n"+q+"\n") {
						shown++
					}
				}
				if want := shown < len(question); (notices == 1) != want || notices > 1 {
					t.Errorf("%s: %d of %d question lines, %d notices:\n%s", where, shown, len(question), notices, out)
				}
				if shown < fitted {
					t.Errorf("%s: a taller pane shows less of the question", where)
				}
				fitted = shown
				if shown < len(question) && width < 80 && strings.Contains(out, "from this project") {
					t.Errorf("%s: the question is cut before an option is:\n%s", where, out)
				}
				if height >= d.AnswerOptions {
					for _, o := range []string{"  1  Yes", "  2  Yes, and", "  3  No"} {
						if !strings.Contains(out, "\n"+o) {
							t.Errorf("%s: option %q is off the pane:\n%s", where, o, out)
						}
					}
				}
				if height >= len(whole) && out != strings.Join(whole, "\n") {
					t.Errorf("%s: changed although it all fits:\n%s", where, out)
				}
			}
			if fitted != len(question) {
				t.Errorf("%s %d: the question never fits", name, width)
			}
		}
	}
}

func TestAWaitingQuestionUsesTheWholePane(t *testing.T) {
	question := []string{"Bash command", "│ touch a", "Do you want to proceed?", "", "Options (A answers):", "  1  Yes", "  2  No"}
	s := OneScreen{Width: 100, Height: 14, ListWidth: 40, Title: "arbor", WaitingTitle: "asks · oak"}
	var asked, panel [2]int
	s.Waiting = func(width, height int) []string {
		asked = [2]int{width, height}
		return question
	}
	out := strings.Split(ansi.Strip(RenderOneScreen(s)), "\n")
	if !strings.Contains(out[2], "Bash command") || strings.Contains(out[1], "Bash command") {
		t.Errorf("no blank line above a question with room to spare:\n%s", strings.Join(out, "\n"))
	}
	s.Panel = func(width, height int) string {
		panel = [2]int{width - 1, height}
		return ""
	}
	RenderOneScreen(s)
	if asked != panel {
		t.Errorf("the preview fits the question in %v, the panel after A in %v", asked, panel)
	}
	s.Panel = nil
	s.Waiting = func(_, height int) []string {
		return append(make([]string, height-1), "the last line")
	}
	if got := ansi.Strip(RenderOneScreen(s)); !strings.Contains(got, "the last line") {
		t.Errorf("the last line of a full pane is cut:\n%s", got)
	}
}
