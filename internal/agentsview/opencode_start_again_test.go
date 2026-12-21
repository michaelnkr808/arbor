package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAStartAgainOfAnOpenCodeAgentIsRefusedWhenTheOwnerSetsBothSettingsVariables(t *testing.T) {
	for name, c := range map[string]struct {
		both                 bool
		runtime, model, role string
		want                 string
	}{
		"both set, a model":         {both: true, runtime: "opencode", model: "opencode/big-pickle", want: "sets both OPENCODE_CONFIG and OPENCODE_CONFIG_CONTENT"},
		"both set, an identity":     {both: true, runtime: "opencode", role: "Ox", want: "sets both OPENCODE_CONFIG and OPENCODE_CONFIG_CONTENT"},
		"both set, nothing to give": {both: true, runtime: "opencode"},
		"both set, a Codex agent":   {both: true, runtime: tree.RuntimeCodex, model: "gpt-x", role: "Cx"},
		"only the owner's file":     {runtime: "opencode", model: "opencode/big-pickle", role: "Ox"},
	} {
		s, _, _, _ := newState(t)
		d, _ := fakeTmuxDesk(t, "")
		wrap := filepath.Join(t.TempDir(), "tmux")
		script := "#!/bin/sh\n\"$OWNERS_TMUX_REAL\" \"$@\"\nrc=$?\nfor a in \"$@\"; do last=\"$a\"; done\n" +
			"case \" $* \" in *\" show-environment \"*)\n" +
			"  case \"$last\" in\n" +
			"    OPENCODE_CONFIG) echo \"OPENCODE_CONFIG=/owner/opencode.json\" ;;\n" +
			"    OPENCODE_CONFIG_CONTENT) if [ -n \"$OWNERS_TMUX_BOTH\" ]; then echo 'OPENCODE_CONFIG_CONTENT={}'; else echo \"unknown variable: $last\" >&2; exit 1; fi ;;\n" +
			"  esac ;;\n" +
			"esac\nexit $rc\n"
		if err := os.WriteFile(wrap, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("OWNERS_TMUX_REAL", d.TmuxBin)
		both := ""
		if c.both {
			both = "1"
		}
		t.Setenv("OWNERS_TMUX_BOTH", both)
		d.TmuxBin = wrap
		s.EnableDesk(d)
		n := &tree.Node{AgentRuntime: c.runtime, AgentModel: c.model, AgentRole: c.role}
		if got := s.StartAgainRefusal(n); c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
