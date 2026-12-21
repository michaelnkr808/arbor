package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func fakeTmuxDesk(t *testing.T, sessions string) (*tmuxdesk.Desk, func() string) {
	t.Helper()
	tmuxBin, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux.sh")
	if err != nil {
		t.Fatal(err)
	}
	claudeBin, err := filepath.Abs("../tmuxdesk/testdata/fake-claude.sh")
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "tmux.log")
	t.Setenv("FAKE_TMUX_LOG", log)
	t.Setenv("FAKE_TMUX_SESSIONS", sessions)
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin = tmuxBin, claudeBin
	d.Timeout, d.StartTimeout = 5*time.Second, 5*time.Second
	d.Getenv = func(string) string { return "" }
	made := func() string {
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			args := strings.Split(line, "\x1f")
			if args[0] != "new-session" {
				continue
			}
			for i, a := range args {
				if a == "-s" && i+1 < len(args) {
					return args[i+1]
				}
			}
		}
		return ""
	}
	return d, made
}

func keepsName(t *testing.T, r *branchRig, session string, paused bool) *tree.Node {
	t.Helper()
	n, err := r.h.tree.AddAgentNode(tree.RootID, session, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Process.TmuxSession, n.Paused = "term-"+session, session, paused
	r.s.syncRoles()
	r.s.RefreshNameClaims()
	return n
}

func TestANewAgentNeverEndsUnderAPausedRecordsName(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	d, made := fakeTmuxDesk(t, "exp exp-2")
	r.s.agents.startFn = nil
	r.s.EnableDesk(d)
	keepsName(t, r, "exp", false)
	keepsName(t, r, "exp-3", true)
	r.run(t, r.s.startAgentWith(tmuxdesk.StartOptions{Name: "exp", Dir: r.alpha.Path}, r.alpha.ID, "", false, ""))
	if got := made(); got != "exp-4" {
		t.Errorf("the new agent started as %q, want exp-4 (exp live, exp-2 a session no record has, exp-3 kept by a paused record)", got)
	}
}

func TestAnAgentComingBackTakesTheNameItsOwnRecordKeeps(t *testing.T) {
	r, _ := resumeRig(t)
	d, made := fakeTmuxDesk(t, "exp exp-2")
	r.s.SetRestoreStart(func(ctx context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		st, err := d.StartRecorded(ctx, o)
		return st, false, err
	})
	keepsName(t, r, "exp", false)
	keepsName(t, r, "exp-3", true)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "exp-3", false); err != nil {
		t.Logf("start answer: %v", err)
	}
	if got := made(); got != "exp-3" {
		t.Errorf("the paused agent came back as %q, want its own name exp-3", got)
	}
}

func TestANewAgentAskedATypedNumberKeepsItAndGetsDashTwo(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	d, made := fakeTmuxDesk(t, "arb-97")
	r.s.agents.startFn = nil
	r.s.EnableDesk(d)
	r.run(t, r.s.startAgentWith(tmuxdesk.StartOptions{Name: "arb-97", Dir: r.alpha.Path}, r.alpha.ID, "", false, ""))
	if got := made(); got != "arb-97-2" {
		t.Errorf("a typed arb-97 with a session of that name started as %q, want arb-97-2", got)
	}
}

func TestANewAgentAskedATypedNumberThatARecordKeepsContinuesFromIt(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	d, made := fakeTmuxDesk(t, "pr-99-2")
	r.s.agents.startFn = nil
	r.s.EnableDesk(d)
	keepsName(t, r, "pr-99", true)
	r.run(t, r.s.startAgentWith(tmuxdesk.StartOptions{Name: "pr-99", Dir: r.alpha.Path}, r.alpha.ID, "", false, ""))
	if got := made(); got != "pr-99-3" {
		t.Errorf("a typed pr-99 that a paused record keeps started as %q, want pr-99-3", got)
	}
}
