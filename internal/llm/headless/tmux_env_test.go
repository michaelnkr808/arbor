package headless

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/llm"
)

func hasTmux(env []string) bool {
	for _, kv := range env {
		if strings.HasPrefix(kv, "TMUX=") || strings.HasPrefix(kv, "TMUX_PANE=") {
			return true
		}
	}
	return false
}

func TestAJobDoesNotGetArborsTmuxPane(t *testing.T) {
	t.Setenv("TMUX", "/tmp/tmux-501/default,1,0")
	t.Setenv("TMUX_PANE", "%3")
	for _, req := range []llm.Request{{}, {ChildEnv: true}} {
		env := envFor(req)
		if hasTmux(env) {
			t.Errorf("child env %v keeps TMUX or TMUX_PANE", req.ChildEnv)
		}
		if len(env) == 0 {
			t.Error("the environment is empty")
		}
	}
}
