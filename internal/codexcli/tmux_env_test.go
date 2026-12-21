package codexcli

import (
	"strings"
	"testing"
)

func hasTmux(env []string) bool {
	for _, kv := range env {
		if strings.HasPrefix(kv, "TMUX=") || strings.HasPrefix(kv, "TMUX_PANE=") {
			return true
		}
	}
	return false
}

func TestCodexRunByArborDoesNotGetArborsTmuxPane(t *testing.T) {
	t.Setenv("TMUX", "/tmp/tmux-501/default,1,0")
	t.Setenv("TMUX_PANE", "%3")
	if env := cleanEnv(); hasTmux(env) || len(env) == 0 {
		t.Errorf("env keeps TMUX or TMUX_PANE (%d entries)", len(env))
	}
}
