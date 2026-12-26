package tracking

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestOnlyAProgramWhoseDefaultModeAsksIsSaidToAsk(t *testing.T) {
	grok := programs.ByID(programs.IDGrok).Runtime
	for name, c := range map[string]struct {
		n    tree.Node
		want string
	}{
		"Grok Build lost a limit now":     {tree.Node{AgentRuntime: grok, LaunchLost: "--tools", SkipPermissions: true}, ", without its --tools, which Arbor can't bring back, so Arbor starts it without skip"},
		"Grok Build lost one earlier":     {tree.Node{AgentRuntime: grok, LaunchGone: "--tools", SkipPermissions: true}, ", started without Arbor's skip since an earlier start left out its --tools"},
		"Grok Build's settings, not read": {tree.Node{AgentRuntime: grok, LaunchGone: LostAll, SkipPermissions: true}, ", started without Arbor's skip since Arbor could not read its settings at an earlier start"},
		"Claude Code lost a limit now":    {tree.Node{AgentRuntime: tree.RuntimeClaude, LaunchLost: "--tools", SkipPermissions: true}, ", without its --tools, which Arbor can't bring back, so it asks for permissions"},
	} {
		l := LeftOut(&c.n, "keen", Again{})
		if l.Words() != c.want {
			t.Errorf("%s: %q", name, l.Words())
		}
		if list := LeftList([]Left{l}); strings.Contains(list, "permissions") != strings.Contains(c.want, "permissions") {
			t.Errorf("%s: the list says %q", name, list)
		}
	}
}
