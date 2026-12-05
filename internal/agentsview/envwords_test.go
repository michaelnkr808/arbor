package agentsview

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// The owner's environment settings (NAME=value words at the start of the
// Command line): accepted by the picker, shown before "claude",
// saved with the flags and given again at every start of the agent.

const envText = "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 --chrome"

func TestThePickerTakesEnvWordsAndShowsThemBeforeClaude(t *testing.T) {
	s, h := pickerRig(t)
	p := s.agents.Picker
	onCommandLine(t, s)
	typeInto(s, envText)
	press(s, "enter")
	if p.Menu != nil {
		t.Fatalf("the owner's text was refused: %q", p.Menu.note)
	}
	if p.Flags != envText {
		t.Errorf("kept text = %q", p.Flags)
	}
	var row string
	for _, c := range s.pickerView().Choices {
		if c.Name == "Command" {
			row = c.Pre + " | " + c.Detail + " | " + c.Tail
		}
	}
	if !strings.HasPrefix(row, "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 | claude") || !strings.HasSuffix(row, "| --chrome") {
		t.Errorf("the Command line reads %q, want the setting before claude and the flag after it", row)
	}
	opts, problem := s.AgentOptions(p.Choices[0], "n1")
	if problem != "" || !slices.Equal(opts.ExtraFlags, []string{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0", "--chrome"}) {
		t.Fatalf("options = %q (%q)", opts.ExtraFlags, problem)
	}
	if got := (AgentStartedMsg{}).withRole("", opts).Flags; got != envText {
		t.Errorf("the record gets %q", got)
	}
	_ = h

	// A secret is refused in the box, with the reason.
	onCommandLine(t, s)
	press(s, "ctrl+u")
	typeInto(s, "GITHUB_TOKEN=abc --chrome")
	press(s, "enter")
	if p.Menu == nil || !strings.Contains(p.Menu.note, "GITHUB_TOKEN") || !strings.Contains(p.Menu.note, "secret") {
		t.Fatalf("a secret was not refused: %+v", p.Menu)
	}
}

func TestEveryStartAgainGivesTheSavedEnvWords(t *testing.T) {
	want := []string{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0", "--chrome"}
	for way, start := range map[string]func(r *roleRig) tmuxdesk.StartOptions{
		"resume (w, :restart)": func(r *roleRig) tmuxdesk.StartOptions { return r.resume(t, "boss") },
		"close": func(r *roleRig) tmuxdesk.StartOptions {
			if _, err := r.s.StartFresh(context.Background(), r.alpha.Path, "boss", false); err != nil {
				t.Fatal(err)
			}
			return r.opts[len(r.opts)-1]
		},
		"restore (R)": func(r *roleRig) tmuxdesk.StartOptions {
			if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: r.alpha.Path, Name: "boss", Flags: envText}); err != nil {
				t.Fatal(err)
			}
			return r.restored[len(r.restored)-1]
		},
	} {
		r := newRoleRig(t)
		r.recordNode(t, "boss", "", "", "")
		for _, n := range r.h.tree.State().Nodes {
			if n.Process.TmuxSession == "boss" {
				n.AgentFlags = envText
			}
		}
		r.s.syncRoles()
		if o := start(r); !slices.Equal(o.ExtraFlags, want) {
			t.Errorf("%s: words = %q, want %q", way, o.ExtraFlags, want)
		}
	}
}

// Arbor's own launch check looks for the owner's flags on claude's command
// line; the settings never reach it (env takes them), so only the flags are
// looked for. Before, "--chrome" was left in and refused.
func TestParseLaunchWithoutLooksOnlyForTheFlags(t *testing.T) {
	argv := []string{"claude", "--model", "opus", "--settings", `{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"0"}}`, "--chrome", "--resume", "conv"}
	l, why := ParseLaunchWithout(argv, envText)
	if why != "" || l.Model != "opus" {
		t.Errorf("a process started with settings and flags: %+v %q", l, why)
	}
	if _, why := ParseLaunchWithout(argv, "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0"); why == "" {
		t.Error("--chrome was taken out though the saved text names no flags")
	}
}

// After a restart of Arbor the agent is recognised by its marks: the
// session's @arbor-flags option holds the settings too, and the record keeps them.
func TestARecognisedAgentKeepsItsEnvWords(t *testing.T) {
	words, err := tmuxdesk.ParseExtraFlags(envText, "")
	if err != nil {
		t.Fatal(err)
	}
	_, flags := tmuxdesk.SplitEnvWords(words)
	r := newPollRig(t)
	r.specialist(t, func(a *pollAgent) {
		a.args = append(slices.Clone(a.args), flags...)
		a.flags = tmuxdesk.EncodeFlagsOption("api-reviewer", words)
	})
	r.poll(t)
	rec, ok := r.s.agents.Recognised["term-r"]
	if !ok || rec.Flags != envText {
		t.Fatalf("recognised = %+v (ok %v)", rec, ok)
	}
}
