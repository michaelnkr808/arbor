package opencodep

import (
	"context"
	"strings"
	"testing"
)

func TestAnOpenCodeJobDoesNotGetArborsTmuxPane(t *testing.T) {
	f := newFake(t, "", stepFinish)
	t.Setenv("TMUX", "/tmp/tmux-501/default,1,0")
	t.Setenv("TMUX_PANE", "%3")
	collect(t, f.p.Stream(context.Background(), one("x")))
	env := "\n" + f.read("env")
	if strings.Contains(env, "\nTMUX=") || strings.Contains(env, "\nTMUX_PANE=") || !strings.Contains(env, "\nPATH=") {
		t.Errorf("env %s", env)
	}
}
