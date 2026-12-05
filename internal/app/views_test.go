package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestQuitAndSwitcherWorkFromAnyView(t *testing.T) {
	env := newProjectEnv(t)
	goView(env.m, common.ViewSettings)
	command(env.m, "project")
	if !env.m.switcherOpen() {
		t.Error("o should open the switcher from any view")
	}
	press(env.m, "esc")
	env.m.View() // the panel is drawn before a key counts
	press(env.m, "q")
	if env.m.SaveErr() != nil {
		t.Fatal(env.m.SaveErr())
	}
	if _, err := tree.Load(env.m.savePath); err != nil {
		t.Errorf("q should quit and save from any view: %v", err)
	}
}
