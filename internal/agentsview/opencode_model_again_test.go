package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const ocPicked = "opencode/grok-code"

func ocModelRig(t *testing.T) (*branchRig, func() []string) {
	t.Helper()
	dir := standIns(t, "opencode")
	r := newBranchRig(t, tree.RuntimeClaude)
	d, _ := fakeTmuxDesk(t, "")
	d.OpenCodeBin = filepath.Join(dir, "opencode")
	d.OpenCodeConfigDir = t.TempDir()
	r.s.agents.startFn = nil
	r.s.EnableDesk(d)
	n, err := r.h.tree.AddAgentNode(tree.RootID, "oc", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime, n.Process.TmuxSession, n.ResumeID = "oc", true, "opencode", "oc", ocNamed
	n.AgentModel = ocPicked
	r.s.syncRoles()
	made := func() []string {
		data, err := os.ReadFile(os.Getenv("FAKE_TMUX_LOG"))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if args := strings.Split(line, "\x1f"); args[0] == "new-session" {
				return args
			}
		}
		return nil
	}
	return r, made
}

func ocStartedWithModel(t *testing.T, path string, args []string) {
	t.Helper()
	i := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "OPENCODE_CONFIG=") })
	if i < 0 {
		t.Fatalf("%s: no model settings in the start: %q", path, args)
	}
	data, err := os.ReadFile(strings.TrimPrefix(args[i], "OPENCODE_CONFIG="))
	if err != nil || !strings.Contains(string(data), ocPicked) {
		t.Errorf("%s: OpenCode's settings %q %v", path, data, err)
	}
}

func TestEveryStartAgainOfAnOpenCodeAgentCarriesItsModel(t *testing.T) {
	r, made := ocModelRig(t)
	if _, err := r.s.ResumeAgent(context.Background(), "opencode", ocNamed, r.alpha.Path, "oc", false); err != nil {
		t.Fatal(err)
	}
	ocStartedWithModel(t, "w and :restart", made())

	r, made = ocModelRig(t)
	if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: "opencode", ID: ocNamed, Dir: r.alpha.Path, Name: "oc", Model: ocPicked}); err != nil {
		t.Fatal(err)
	}
	ocStartedWithModel(t, "R", made())

	r, made = ocModelRig(t)
	id, err := tmuxdesk.NewOpenCodeSessionID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.StartOpenCodeFresh(context.Background(), r.alpha.Path, "oc", id); err != nil {
		t.Fatal(err)
	}
	args := made()
	ocStartedWithModel(t, ":close", args)
	if !slices.Contains(args, id) {
		t.Errorf(":close: not in its new session: %q", args)
	}
}
