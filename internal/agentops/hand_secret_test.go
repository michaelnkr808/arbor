package agentops

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tree"
)

const secretFlag = "{\"mcpServers\":{\"gh\":{\"env\":{\"GITHUB_TOKEN\":\"hunter2\"}}}}"

func (r *handRig) tells(t *testing.T, when string) {
	t.Helper()
	if said := r.h.notice + strings.Join(r.h.events, "\n"); strings.Contains(said, "hunter2") {
		t.Errorf("%s Arbor says %q", when, said)
	}
	for _, root := range []string{r.h.ws.Home(), filepath.Dir(r.save.path)} {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if data, _ := os.ReadFile(path); strings.Contains(string(data), "hunter2") {
				t.Errorf("%s %s holds %s", when, filepath.Base(path), data)
			}
			return nil
		})
	}
}

func eachSecretRoad(t *testing.T, run func(t *testing.T, r *handRig, stop func() tea.Cmd)) {
	eachHandRoad(t, func(t *testing.T, r *handRig, stop func() tea.Cmd) {
		r.h.launches = map[int]RestartLaunch{4242: {Model: "opus", Flags: []string{"MINE_TOKEN=hunter2", "--mcp-config", secretFlag, "--chrome"}}}
		run(t, r, stop)
	})
}

func TestASecretOnTheCommandLineOfAPausedAgentStaysInThisWindow(t *testing.T) {
	eachSecretRoad(t, func(t *testing.T, r *handRig, stop func() tea.Cmd) {
		r.h.resumeErrByName = map[string]error{"proj": errors.New("tmux said no")}
		cmd := stop()
		r.tells(t, "while it stops")
		drain(t, r.st, cmd)
		r.tells(t, "once it stopped")
		if n := r.records()[0]; !n.Paused || !strings.Contains(n.AgentFlags, "hunter2") || n.LaunchLost != "" {
			t.Errorf("this window holds %q, lost %q, notice %q", n.AgentFlags, n.LaunchLost, r.h.notice)
		}
		nextWindow()
		if n := r.keptOnDisk(t); n.AgentFlags != "--chrome" || n.LaunchLost != "MINE_TOKEN --mcp-config" || n.AgentModel != "opus" {
			t.Errorf("the next window reads %q, lost %q", n.AgentFlags, n.LaunchLost)
		}
	})
}

func TestASecretOnTheCommandLineOfAnAgentWhoseStopWasCutOffIsNamedAsLost(t *testing.T) {
	eachSecretRoad(t, func(t *testing.T, r *handRig, stop func() tea.Cmd) {
		_ = stop()
		delete(r.h.running, 4242)
		r.lists()
		nextWindow()
		r.openAgain(t)
		syncTimes(r.st, 3)
		r.tells(t, "after the cut-off")
		if n := r.keptOnDisk(t); !n.Paused || n.AgentFlags != "--chrome" || n.LaunchLost != "MINE_TOKEN --mcp-config" || !strings.Contains(r.h.notice, "without its MINE_TOKEN and --mcp-config, which Arbor can't bring back") {
			t.Errorf("paused %v, flags %q, lost %q, notice %q", n.Paused, n.AgentFlags, n.LaunchLost, r.h.notice)
		}
	})
}

func TestARunningAgentGetsItsWholeFlagsBackFromItsTmuxSession(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := ownAgent(t, h, "keen", "id-keen", t.TempDir())
	n.AgentRuntime, n.AgentFlags, n.LaunchLost = tree.RuntimeClaude, "--chrome", "--mcp-config"
	n.Process.TmuxSession = "keen"
	e := AgentEntry{Key: agentKey(n), Runtime: tree.RuntimeClaude, ID: "id-keen", Name: "keen", State: "idle", TmuxName: "keen", SessionID: n.ResumeID}
	whole := "--chrome --mcp-config '" + secretFlag + "'"
	for _, c := range []struct{ session, flags, lost string }{
		{"--ide --mcp-config '" + secretFlag + "'", "--chrome", "--mcp-config"},
		{whole, whole, ""},
	} {
		e.SessionFlags = c.session
		h.polled, h.entries = true, []AgentEntry{e}
		syncTimes(st, 1)
		if n.AgentFlags != c.flags || n.LaunchLost != c.lost {
			t.Errorf("its session holds %q: flags %q, lost %q", c.session, n.AgentFlags, n.LaunchLost)
		}
	}
}

func TestAStartReadBackFromItsNoteNamesTheFlagTheNoteCouldNotKeep(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	e := listedOwn("keen", "a", "S1", "/p")
	e.StartedHere, e.StartedPane, e.StartedPID, e.StartedFlags, e.StartedLost = true, "%1", 100, "--chrome", "--mcp-config"
	whole := "--chrome --mcp-config '" + secretFlag + "'"
	for _, c := range []struct{ session, flags, lost string }{{"", "--chrome", "--mcp-config"}, {whole, whole, ""}, {whole, whole, ""}} {
		e.SessionFlags = c.session
		polled(h, e)
		syncTimes(st, 1)
		if n := nodeWithKey(t, h, e.Key); n.AgentFlags != c.flags || n.LaunchLost != c.lost {
			t.Errorf("its session holds %q: flags %q, lost %q", c.session, n.AgentFlags, n.LaunchLost)
		}
	}
}
