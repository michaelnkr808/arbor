package agentsview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/ui"
)

const (
	longClaudeAsk = " Bash command\n Remove the old build\n╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌\n │ rm -rf build/one build/two build/three build/four build/five && echo removed the old build\n │ touch build/done\n╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌\n" +
		" Do you want to proceed?\n ❯ 1. Yes\n   2. Yes, and always allow access to /tmp/some/long/folder/of/the/project from this project\n   3. No\n Esc to cancel · Tab to amend\n"
	longCodexAsk = "  Would you like to run the following command?\n  Environment: local\n  $ rm -rf build/one build/two build/three build/four && touch build/done\n" +
		"› 1. Yes, proceed (y)\n  2. No, and tell Codex what to do differently (esc)\n  Press enter to confirm or esc to cancel\n"
)

func shortAskRigs(t *testing.T) map[string]func() *answerRig {
	return map[string]func() *answerRig{
		"claude": func() *answerRig {
			r := newAnswerRig(t, longClaudeAsk)
			r.seePrompt(longClaudeAsk)
			return r
		},
		"codex": func() *answerRig {
			r := newAnswerRig(t, longCodexAsk)
			t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
			codexRun(t, r, 777)
			r.selectFirst(t)
			r.seePrompt(longCodexAsk)
			return r
		},
		grokCard: func() *answerRig {
			r, _ := grokAnswerRig(t, grokCard)
			return r
		},
		"approval-edit-captured-130x42": func() *answerRig {
			r, _ := grokAnswerRig(t, "approval-edit-captured-130x42")
			return r
		},
	}
}

func TestAShortQuestionSaysWhatItHides(t *testing.T) {
	for name, rig := range shortAskRigs(t) {
		r := rig()
		p, _, ok := r.s.selectedPrompt()
		if !ok || !p.Answerable() {
			t.Fatalf("%s: no question: %+v", name, p)
		}
		for _, mode := range []bool{false, true} {
			if mode {
				r.key("A")
			}
			for _, width := range []int{38, 60, 109} {
				question := []string{}
				for _, l := range p.Above() {
					question = append(question, ui.WrapText(l, width)...)
				}
				full := r.s.WaitingPrompt(width, 200)
				for height := 1; height <= 40; height++ {
					where := fmt.Sprintf("%s A=%v %dx%d", name, mode, width, height)
					lines := r.s.WaitingPrompt(width, height)
					out := strings.Join(lines, "\n")
					if len(lines) > height {
						t.Errorf("%s: %d lines", where, len(lines))
					}
					for _, l := range lines {
						if ansi.StringWidth(l) > width {
							t.Errorf("%s: too wide: %q", where, l)
						}
					}
					if height >= len(full) {
						if out != strings.Join(full, "\n") {
							t.Errorf("%s: changed although it all fits:\n%s", where, out)
						}
						continue
					}
					if p.Subject() > 0 && r.s.agents.Answer.Unshown != "" {
						if !strings.HasPrefix(out, "No room") {
							t.Errorf("%s: does not say why a number is refused:\n%s", where, out)
						}
						continue
					}
					notices, hidden := 0, 0
					for _, l := range lines {
						if strings.HasPrefix(l, "… ") && strings.Contains(l, "hidden") {
							notices++
						}
					}
					for _, q := range question {
						if !strings.Contains("\n"+out+"\n", "\n"+q+"\n") {
							hidden++
						}
					}
					if notices > 1 || (notices == 1) != (hidden > 0) {
						t.Errorf("%s: %d lines hidden, %d notices:\n%s", where, hidden, notices, out)
					}
					if height > len(p.Options) {
						for _, o := range p.Options {
							if !strings.Contains(out, fmt.Sprintf(" %d  %s", o.Number, ansi.Truncate(o.Label, 20, ""))) {
								t.Errorf("%s: option %d is off the pane:\n%s", where, o.Number, out)
							}
						}
					}
				}
			}
		}
	}
}

func TestANumberAnswersAnyHeightButNotAGrokCardWithNoRoom(t *testing.T) {
	for name, rig := range shortAskRigs(t) {
		for _, height := range []int{3, 40} {
			r := rig()
			r.key("A")
			r.s.WaitingPrompt(60, height)
			hint := r.s.AnswerNotice(r.h.notice)
			cmd, _ := r.key("3")
			if name == "codex" {
				r.key("A")
				cmd, _ = r.key("2")
			}
			refused := height == 3 && r.s.agents.Preview.Prompt.Subject() > 0
			if (cmd == nil) != refused {
				t.Errorf("%s at %d rows: answered %v; notice %q", name, height, cmd != nil, r.h.notice)
			}
			if strings.HasPrefix(hint, "Press ") == refused {
				t.Errorf("%s at %d rows: the bottom line says %q", name, height, hint)
			}
		}
	}
}

func TestAShortDetailOfARealQuestionSaysWhatItHides(t *testing.T) {
	for name, rig := range shortAskRigs(t) {
		r := rig()
		p := r.s.agents.Preview.Prompt
		for _, width := range []int{38, 60, 109} {
			for height := 1; height <= 60; height++ {
				out := r.s.agentsDetail(width, height)
				hidden, notices := false, 0
				for _, l := range p.Above() {
					for _, q := range ui.WrapText(l, width) {
						hidden = hidden || !strings.Contains("\n"+out+"\n", "\n"+q+"\n")
					}
				}
				for _, l := range strings.Split(out, "\n") {
					if strings.HasPrefix(l, "… ") && strings.Contains(l, "hidden") {
						notices++
					}
				}
				if notices > 1 || (notices == 1) != hidden || strings.Count(out, "\n") >= height {
					t.Errorf("%s %dx%d: hidden %v, %d notices:\n%s", name, width, height, hidden, notices, out)
				}
			}
		}
	}
}
