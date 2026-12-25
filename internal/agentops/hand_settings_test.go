package agentops

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var (
	handLaunch = RestartLaunch{Model: "opus", Permission: "acceptEdits", PromptFile: "/home/o/role.md",
		Args: []string{"--name", "Kit", "--effort", "high"}, Flags: []string{"A=1", "--add-dir", "/data", "--chrome"}}
	handKept = tracking.Launched{Model: "opus", Permission: "acceptEdits", PromptFile: "/home/o/role.md", Effort: "high",
		Flags: "A=1 --add-dir /data --chrome", Name: "Kit"}
)

func eachHandRoad(t *testing.T, run func(t *testing.T, r *handRig, stop func() tea.Cmd)) {
	t.Helper()
	for name, way := range map[string]func(r *handRig) tea.Cmd{
		":restart": func(r *handRig) tea.Cmd {
			it, why := r.st.restartItemFor(r.row)
			if why != "" {
				r.h.t.Fatal(why)
			}
			it.ProjectID = "p1"
			r.st.fold = &agentFold{Mode: modeRestartAll, Restart: &restartRun{Items: []restartItem{it}}}
			return r.st.restartStep(0)
		},
		":close": func(r *handRig) tea.Cmd { return r.st.StopToStartAgain(r.row.Key) },
		"p":      func(r *handRig) tea.Cmd { return r.st.StopLikeRestart(r.row.Key) },
		"w": func(r *handRig) tea.Cmd {
			drain(r.h.t, r.st, r.st.PauseOrResume())
			return r.st.StopKey(keyOf("y"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHandRig(t)
			r.h.launches = map[int]RestartLaunch{4242: handLaunch}
			run(t, r, func() tea.Cmd { return way(r) })
		})
	}
}

func (r *handRig) keptOnDisk(t *testing.T) *tree.Node {
	t.Helper()
	state, err := tree.Load(r.save.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range state.Nodes {
		if n.Type == tree.NodeAgent && n.ResumeID == "sid-1" {
			return n
		}
	}
	t.Fatalf("session.json has no record of it; notice %q", r.h.notice)
	return nil
}

func TestAPausedHandStartedAgentKeepsWhatItWasStartedWith(t *testing.T) {
	eachHandRoad(t, func(t *testing.T, r *handRig, stop func() tea.Cmd) {
		r.h.resumeErrByName = map[string]error{"proj": errors.New("tmux said no")}
		drain(t, r.st, stop())
		if n := r.keptOnDisk(t); !n.Paused || n.SkipPermissions || tracking.LaunchedOf(n) != handKept {
			t.Errorf("paused %v, skip %v, kept %+v, notice %q", n.Paused, n.SkipPermissions, tracking.LaunchedOf(n), r.h.notice)
		}
	})
}

func TestAHandStartedAgentWhoseStopWasCutOffKeepsWhatItWasStartedWith(t *testing.T) {
	eachHandRoad(t, func(t *testing.T, r *handRig, stop func() tea.Cmd) {
		_ = stop()
		delete(r.h.running, 4242)
		r.lists()
		r.openAgain(t)
		syncTimes(r.st, 3)
		if n := r.keptOnDisk(t); !n.Paused || n.SkipPermissions || tracking.LaunchedOf(n) != handKept || !strings.Contains(r.h.notice, "w brings it back") {
			t.Errorf("paused %v, skip %v, kept %+v, notice %q", n.Paused, n.SkipPermissions, tracking.LaunchedOf(n), r.h.notice)
		}
	})
}

func TestARestartedHandStartedAgentKeepsWhatItWasStartedWith(t *testing.T) {
	r := newHandRig(t)
	r.h.launches = map[int]RestartLaunch{4242: handLaunch}
	it, why := r.st.restartItemFor(r.row)
	if why != "" {
		t.Fatal(why)
	}
	it.ProjectID = "p1"
	r.st.fold = &agentFold{Mode: modeRestartAll, Restart: &restartRun{Items: []restartItem{it}}}
	drain(t, r.st, r.st.restartStep(0))
	n := r.keptOnDisk(t)
	if n.Paused || tracking.LaunchedOf(n) != handKept {
		t.Errorf("paused %v, kept %+v, notice %q", n.Paused, tracking.LaunchedOf(n), r.h.notice)
	}
	if len(r.h.notedSpecs) != 1 || r.h.notedSpecs[0].PromptFile != "/home/o/role.md" || r.h.notedSpecs[0].Effort != "high" {
		t.Errorf("told the Agents view %+v", r.h.notedSpecs)
	}
}

func TestWSaysWhatAHandStartedAgentComesBackWithout(t *testing.T) {
	for name, c := range map[string]struct{ why, lost, says string }{
		"a flag Arbor can't pass on": {"", "--settings --agent", "without its --settings and --agent, which Arbor can't bring back"},
		"nothing could be read":      {"can't read how it was started", tracking.LostAll, "without the settings it was started with, which Arbor could not read"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHandRig(t)
			r.h.launches = map[int]RestartLaunch{4242: {Model: "opus", Lost: []string{"--settings", "--agent"}}}
			r.h.launchWhy = map[int]string{4242: c.why}
			drain(t, r.st, r.st.PauseOrResume())
			drain(t, r.st, r.st.StopKey(keyOf("y")))
			n := r.records()[0]
			if n.LaunchLost != c.lost || !strings.Contains(r.h.notice, c.says) {
				t.Fatalf("lost %q, notice %q", n.LaunchLost, r.h.notice)
			}
			r.h.cursor = n.ID
			r.lists()
			drain(t, r.st, r.st.PauseOrResume())
			if len(r.h.resumes) != 1 || !strings.Contains(r.h.notice, "Resumed ") || !strings.Contains(r.h.notice, c.says) || n.LaunchLost != "" {
				t.Errorf("resumes %+v, lost %q, notice %q", r.h.resumes, n.LaunchLost, r.h.notice)
			}
		})
	}
}

func TestACutOffCloseOfAHandStartedAgentWhoseNewStartRunsIsNotCalledCutOff(t *testing.T) {
	r := newHandRig(t)
	drain(t, r.st, r.st.StopToStartAgain(r.row.Key))
	if !r.n.Paused || r.writers(t, 0, "") != 1 {
		t.Fatalf("paused %v, notice %q", r.n.Paused, r.h.notice)
	}
	start := workspace.StartNote{Token: "abc123", Project: "p1", Node: r.n.ID, Program: "claude", Name: "proj", Session: "proj", NewConv: "sid-new", Writer: 1, At: time.Now()}
	if err := r.h.ws.PutStartNote(start); err != nil {
		t.Fatal(err)
	}
	delete(r.h.running, 4242)
	r.lists()
	r.openAgain(t)
	syncTimes(r.st, 3)
	if said := r.h.notice + strings.Join(r.h.events, "\n"); strings.Contains(said, "cut off before it started it again") {
		t.Errorf("its new start already runs, and Arbor says %q", said)
	}
	if err := r.h.ws.DropStartNote(start.Token); err != nil {
		t.Fatal(err)
	}
	syncTimes(r.st, 1)
	if !strings.Contains(r.h.notice, "cut off before it started it again; w brings it back") {
		t.Errorf("its start is gone, and Arbor says %q", r.h.notice)
	}
}
