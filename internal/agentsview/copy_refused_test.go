package agentsview

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const quitChildEnv = "ARBOR_TEST_QUIT_CHILD"

type quitChild struct {
	Home, Socket string
	Delay        time.Duration
	Project      workspace.Project
}

func (g *gkLive) begin(t *testing.T) (done chan AgentStartedMsg) {
	t.Helper()
	g.ask(t)
	cmd := g.s.AcceptBranchInstruction("try it")
	for step := 0; cmd != nil && step < 2; step++ {
		cmd, _ = g.s.Update(cmd())
	}
	if cmd == nil {
		t.Fatalf("no start: %q", g.h.notice)
	}
	done = make(chan AgentStartedMsg, 1)
	go func() { done <- cmd().(AgentStartedMsg) }()
	return done
}

func (g *gkLive) copyFolder() string {
	return filepath.Join(g.home, "worktrees", "of-"+filepath.Base(g.alpha.Path), "try-it")
}

func TestQuitDuringACopyChild(t *testing.T) {
	at := os.Getenv(quitChildEnv)
	if at == "" {
		t.Skip("run by TestQuittingWhileACopyIsMadeSaysWhatMayBeLeft")
	}
	raw, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	var c quitChild
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	g := newGKLive(t, "never-listed")
	copyWait = time.Minute
	c.Home, c.Socket, c.Project = g.h.ws.Home(), g.socket, g.alpha
	if raw, err = json.Marshal(c); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.s.agents.Ctx, g.s.agents.Cancel = ctx, cancel
	g.begin(t)
	g.waitFor(t, "the worktree", func() bool { _, err := os.Stat(filepath.Join(g.copyFolder(), "a.txt")); return err == nil })
	g.s.StopClaude()
	time.Sleep(c.Delay)
	os.Exit(0)
}

func TestQuittingWhileACopyIsMadeSaysWhatMayBeLeft(t *testing.T) {
	bin, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal(err)
	}
	for _, delay := range []time.Duration{0, 20, 60, 120, 250, 500, 1000, 2000} {
		c := quitChild{Delay: delay * time.Millisecond}
		t.Run(c.Delay.String(), func(t *testing.T) {
			at := filepath.Join(t.TempDir(), "child.json")
			raw, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(at, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TMUX", "")
			t.Setenv("TMUX_PANE", "")
			temp := t.TempDir()
			t.Setenv("TMPDIR", temp)
			t.Cleanup(func() { gkAllGone(t, temp) })
			t.Setenv(quitChildEnv, at)
			child := exec.Command(os.Args[0], "-test.run=^TestQuitDuringACopyChild$")
			out, runErr := child.CombinedOutput()
			if raw, err = os.ReadFile(at); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &c); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				names, _ := exec.Command(bin, "-L", c.Socket, "list-sessions", "-F", "#{session_name}").Output()
				for _, s := range strings.Fields(string(names)) {
					_ = exec.Command(bin, "-L", c.Socket, "kill-session", "-t", "="+s).Run()
				}
			})
			if runErr != nil || c.Socket == "" {
				t.Fatalf("%v\n%s", runErr, out)
			}
			h := &fakeHost{ws: workspace.Open(c.Home), project: c.Project, tree: tree.NewManager("root")}
			desk := tmuxdesk.New()
			desk.Socket = c.Socket
			s := &State{}
			s.Start(h)
			s.EnableDesk(desk)
			s.agents.Ctx = context.Background()
			for deadline := time.Now().Add(20 * time.Second); h.notice == "" && time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
				if look := lookAtStarts(context.Background(), desk, h.ws, claudecode.PSStart); look.read {
					s.takeCutStarts(look)
				}
				if !h.ws.HasStartJournal() {
					break
				}
			}
			log := strings.Join(h.logs, "\n")
			for what, text := range map[string]string{"notice": h.notice, "log": log} {
				if !strings.Contains(text, "named try-it") || !strings.Contains(text, "grok worktree rm try-it takes it away") {
					t.Errorf("the %s says nothing of the worktree: %q", what, text)
				}
			}
			if !strings.Contains(log, "the message it did not get: try it") {
				t.Errorf("the message is lost: %q", log)
			}
		})
	}
}

func TestARefusedCopyThatCannotBeStoppedIsToldOnce(t *testing.T) {
	g := newGKLive(t, "parents-folder")
	done := g.begin(t)
	g.waitFor(t, "the copy", func() bool { return len(g.open(t)) == 2 })
	g.run("rename-session", "-t", "=try-it", "elsewhere")
	msg := <-done
	if msg.Err == nil || tmuxdesk.StartedNothing(msg.Err) {
		t.Fatalf("%v", msg.Err)
	}
	g.h.logs = nil
	g.s.Update(msg)
	first := g.h.notice
	if !strings.HasPrefix(first, "try-it runs without its message: its folder was refused") || !strings.Contains(first, "end it yourself") || strings.Contains(first, "tmux") {
		t.Errorf("notice %q", first)
	}
	oldLate := lateAnswerWait
	lateAnswerWait = 0
	t.Cleanup(func() { lateAnswerWait = oldLate })
	g.waitFor(t, "the note's end", func() bool {
		g.s.takeCutStarts(lookAtStarts(context.Background(), g.s.desk, g.h.ws, claudecode.PSStart))
		return !g.h.ws.HasStartJournal()
	})
	log := strings.Join(g.h.logs, "\n")
	if g.h.notice != first || strings.Contains(log, "in time") || len(g.s.starts.owed) != 0 {
		t.Errorf("then notice %q, owed %v, log\n%s", g.h.notice, g.s.starts.owed, log)
	}
	for _, want := range []string{"grok worktree rm try-it takes it away", "still runs in tmux session", "the message it did not get: try it"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}
	g.parentUntouched(t)
}

func TestACopySteadilyListedInAWrongFolderIsRefusedSoon(t *testing.T) {
	g := newGKLive(t, "parents-folder")
	oldSteady := copySteady
	copyWait, copySteady = 5*time.Minute, time.Second
	t.Cleanup(func() { copySteady = oldSteady })
	began := time.Now()
	msg := g.start(t, "try it")
	if msg.Err == nil || !strings.Contains(msg.Err.Error(), "which Arbor does not accept") || time.Since(began) > time.Minute {
		t.Errorf("%v after %s", msg.Err, time.Since(began))
	}
}

func TestALiveRecordOfAMadeWorktreeWinsOverEndedOnes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GROK_HOME", home)
	at := filepath.Join(home, "worktrees", "part", "try-it")
	if err := os.MkdirAll(at, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, status := range []tree.NodeStatus{tree.StatusKilled, tree.StatusFolded} {
		_, h, alpha, beta := newState(t)
		record := func(p workspace.Project, status tree.NodeStatus, paused bool) {
			m := tree.NewManager("root")
			n, err := m.AddAgentNode(tree.RootID, "try-it", tree.NodeAgent, "")
			if err != nil {
				t.Fatal(err)
			}
			n.Kept, n.AgentRuntime, n.ClaudeID, n.WorktreePath, n.Status, n.Paused = true, programs.ByID(programs.IDGrok).Runtime, "try-it", at, status, paused
			if err := os.MkdirAll(filepath.Dir(h.ws.SessionPath(p.ID)), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := tree.Save(h.ws.SessionPath(p.ID), m.State()); err != nil {
				t.Fatal(err)
			}
		}
		record(alpha, status, false)
		if p, ok, err := madeProject(h.ws, at); !ok || err != nil || p.ID != alpha.ID {
			t.Errorf("%s alone: %+v %v %v", status, p, ok, err)
		}
		for _, paused := range []bool{false, true} {
			record(beta, tree.StatusIdle, paused)
			if p, ok, err := madeProject(h.ws, at); !ok || err != nil || p.ID != beta.ID {
				t.Errorf("%s beside a live one (paused %v): %+v %v %v", status, paused, p, ok, err)
			}
		}
		record(alpha, tree.StatusIdle, false)
		if _, ok, err := madeProject(h.ws, at); ok || err == nil {
			t.Error("two live records were settled by a guess")
		}
	}
}
