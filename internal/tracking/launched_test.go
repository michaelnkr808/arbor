package tracking

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestASessionsTextMadeOnlyOfHiddenFlagsIsNotTakenWithoutProof(t *testing.T) {
	const hidden = "--mcp-config '{\"a\":1}'"
	for name, c := range map[string]struct {
		lost, gone string
		whole      bool
	}{
		"nothing is known to be lost":   {"", "", false},
		"another flag is known as lost": {"--settings", "", false},
		"that flag is known as lost":    {"--mcp-config", "", true},
		"that flag was lost at a start": {"", "--mcp-config --tools", true},
	} {
		n := &tree.Node{LaunchLost: c.lost, LaunchGone: c.gone}
		if got := WholeAgain(n, hidden); got != c.whole || got != (n.AgentFlags == hidden) {
			t.Errorf("%s: taken %v, flags %q, lost %q, gone %q", name, got, n.AgentFlags, n.LaunchLost, n.LaunchGone)
		}
	}
}

func TestSkipPermissionsNeedsEveryLimitThatWasThere(t *testing.T) {
	for name, c := range map[string]struct {
		n    tree.Node
		want bool
	}{
		"nothing lost":                     {tree.Node{SkipPermissions: true, AgentFlags: "--chrome"}, true},
		"never had it":                     {tree.Node{AgentFlags: "--chrome"}, false},
		"deny rules lost":                  {tree.Node{SkipPermissions: true, LaunchLost: "--debug --disallowedTools"}, false},
		"deny rules lost at an old start":  {tree.Node{SkipPermissions: true, LaunchGone: "--disallowedTools"}, false},
		"only a debug filter lost":         {tree.Node{SkipPermissions: true, LaunchLost: "--debug"}, true},
		"its saved flags can't be used":    {tree.Node{SkipPermissions: true, AgentFlags: "--tools Bash --settings x.json"}, false},
		"nothing of its start can be read": {tree.Node{SkipPermissions: true, LaunchLost: LostAll}, false},
	} {
		if got := SkipAgain(&c.n); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestAHandStartReadInFullClearsWhatAnEarlierStartLost(t *testing.T) {
	for name, c := range map[string]struct {
		gone string
		read Launched
		want string
	}{
		"nothing was read before":    {LostAll, Launched{Flags: "--tools Bash"}, ""},
		"flags were lost before":     {"--tools --settings", Launched{Flags: "--chrome"}, ""},
		"it can't be read this time": {"--tools", Launched{Lost: LostAll}, "--tools"},
	} {
		n := &tree.Node{LaunchGone: c.gone}
		if KeepLaunched(n, c.read); n.LaunchGone != c.want {
			t.Errorf("%s: gone %q", name, n.LaunchGone)
		}
	}
}

func TestWhatIsSaidIsWhatTheStartIsGiven(t *testing.T) {
	const lost = ", without its --tools, which Arbor can't bring back"
	for name, c := range map[string]struct {
		n    tree.Node
		skip bool
		mode string
		want string
	}{
		"it skipped":                  {tree.Node{LaunchLost: "--tools"}, true, "", lost + ", so it asks for permissions"},
		"it had no mode":              {tree.Node{LaunchLost: "--tools"}, false, "", lost + ", so it asks for permissions"},
		"it was in another mode":      {tree.Node{LaunchLost: "--tools"}, false, "plan", lost},
		"an earlier start lost it":    {tree.Node{LaunchGone: "--tools"}, true, "", ", asking for permissions since an earlier start left out its --tools"},
		"an earlier start read none":  {tree.Node{LaunchGone: LostAll}, true, "", ", asking for permissions since Arbor could not read its settings at an earlier start"},
		"lost earlier, asks already":  {tree.Node{LaunchGone: "--tools"}, false, "default", ""},
		"nothing that limits is lost": {tree.Node{LaunchLost: "--debug"}, true, "", ", without its --debug, which Arbor can't bring back"},
	} {
		l := LeftOut(&c.n, "keen", Again{Mode: func(bool, string) (bool, string) { return c.skip, c.mode }})
		if l.Words() != c.want {
			t.Errorf("%s: %q", name, l.Words())
		}
	}
}

func TestALostIdentityCountsOnTheProgramsThatAreGivenItsPromptAtEveryStart(t *testing.T) {
	gone := func(string, programs.Kind) bool { return true }
	kept := func() bool { return true }
	for name, c := range map[string]struct {
		runtime string
		kept    func() bool
		want    string
	}{
		"Claude Code":                     {tree.RuntimeClaude, nil, ", without its Lead identity, which Arbor can't bring back, so it asks for permissions"},
		"Claude Code, its words are kept": {tree.RuntimeClaude, kept, ""},
		"OpenCode never asks":             {"opencode", nil, ", without its Lead identity, which Arbor can't bring back"},
		"OpenCode gets no kept words":     {"opencode", kept, ", without its Lead identity, which Arbor can't bring back"},
		"Codex has it in its talk":        {"codex", nil, ""},
	} {
		n := &tree.Node{AgentRuntime: c.runtime, AgentRole: "Lead", SkipPermissions: true}
		if l := LeftOut(n, "keen", Again{IdentityGone: gone, PromptKept: c.kept}); l.Words() != c.want || l.None() != (c.want == "") {
			t.Errorf("%s: %q", name, l.Words())
		}
	}
	one := LeftOut(&tree.Node{AgentRole: "Lead", LaunchLost: "--tools"}, "keen", Again{IdentityGone: gone})
	if got := LeftList([]Left{one}); !strings.Contains(got, "keen (--tools, so it asks") || !strings.Contains(got, "without an identity Arbor can't bring back: keen (Lead, so it asks for permissions)") {
		t.Errorf("list %q", got)
	}
}
