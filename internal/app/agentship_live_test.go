//go:build live

package app

// A live check of pausing and resuming an agent. It runs only
// when ARBOR_LIVE_SHIP=1. It makes its own throwaway repository and Arbor home
// in temp folders, uses a PRIVATE tmux server (its own socket, -f /dev/null,
// TMUX unset), and runs one real Claude Code agent on haiku with the API keys
// stripped. It answers only the trust prompt of the agent it started itself.
// The server is killed at the end, which ends the agent.
//
//	ARBOR_LIVE_SHIP=1 go test ./internal/app -tags live -run AgentShipLive -v -timeout 20m
//
// What it shows: an agent told a secret number is paused with w and y (its
// file is committed, the agent is stopped, the worktree and branch stay),
// resumed with w (the same session, in the same folder) and still knows the
// number; then paused again, its worktree folder removed by hand, and resumed
// again (the folder is put back at the same path) and it still knows.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAgentShipLive(t *testing.T) {
	if os.Getenv("ARBOR_LIVE_SHIP") != "1" {
		t.Skip("set ARBOR_LIVE_SHIP=1 to run the live pause and resume check")
	}
	oldAvail := common.ClaudeAvailable
	common.ClaudeAvailable = func() bool { _, err := exec.LookPath("claude"); return err == nil }
	t.Cleanup(func() { common.ClaudeAvailable = oldAvail })
	socket := fmt.Sprintf("arbor-live-ship-%d", os.Getpid())
	t.Setenv("TMUX", "")
	tmuxRun := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("tmux", append([]string{"-L", socket, "-f", "/dev/null"}, args...)...)
		var env []string
		for _, kv := range os.Environ() {
			name, _, _ := strings.Cut(kv, "=")
			switch name {
			case "TMUX", "TMUX_PANE", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "CODEX_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "OPENROUTER_API_KEY":
				continue
			}
			env = append(env, kv)
		}
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
		_ = os.Remove(filepath.Join("/tmp", fmt.Sprintf("tmux-%d", os.Getuid()), socket))
	})
	tmuxRun("new-session", "-d", "-s", "keeper", "sleep", "3600")

	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	gitIn(repo, "init", "-q", "-b", "main")
	writeFile(t, filepath.Join(repo, "a.txt"), "one\n")
	gitIn(repo, "add", "-A")
	gitIn(repo, "commit", "-q", "-m", "start")

	ws := workspace.Open(filepath.Join(root, "arbor-home"))
	proj, err := ws.AddProject(repo)
	if err != nil {
		t.Fatal(err)
	}
	manager, err := OpenTree(ws.SessionPath(proj.ID))
	if err != nil {
		t.Fatal(err)
	}
	userHome, _ := os.UserHomeDir()
	settings := keys.DefaultSettings()
	settings.Provider = keys.ClaudeCode
	settings.Models[keys.ClaudeCode] = "haiku"
	m := New(manager, ws.SessionPath(proj.ID), Home{Workspace: ws, Project: proj, UserHome: userHome}, settings, filepath.Join(root, "settings.json"))
	send(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m.EnableClaude(claudecode.New())
	defer m.StopClaude()
	desk := tmuxdesk.New()
	desk.Socket = socket
	desk.Getenv = func(string) string { return "" }
	m.EnableDesk(desk)
	m.agents.Inner().PollEvery = time.Second
	goView(m, common.ViewAgents)

	pump := func(cmd tea.Cmd) {
		queue := []tea.Cmd{cmd}
		for steps := 0; len(queue) > 0 && steps < 300; steps++ {
			c := queue[0]
			queue = queue[1:]
			for _, msg := range messages(c) {
				name := fmt.Sprintf("%T", msg)
				if strings.Contains(name, "Tick") || strings.Contains(name, "Blink") {
					continue
				}
				_, next := m.Update(msg)
				queue = append(queue, next)
			}
		}
	}
	poll := func() {
		pump(m.agents.PollNow())
		feed(m, m.agentsAfterKey())
	}
	screen := func(pane string) string { return tmuxRun("capture-pane", "-p", "-t", pane, "-S", "-80") }
	paneOf := func(session string) string {
		return strings.TrimSpace(tmuxRun("list-panes", "-t", "="+session+":", "-F", "#{pane_id}"))
	}
	panes := func() string { return tmuxRun("list-panes", "-a", "-F", "#{pane_id}") }
	// settle answers the trust prompt of the agent this test started and polls
	// until done says yes.
	settle := func(what string, pane func() string, done func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Minute)
		for time.Now().Before(deadline) {
			time.Sleep(2 * time.Second)
			if p := pane(); p != "" {
				s := screen(p)
				switch {
				case strings.Contains(s, "trust") && strings.Contains(s, "Enter to confirm"):
					tmuxRun("send-keys", "-t", p, "Down")
					tmuxRun("send-keys", "-t", p, "Enter")
				case strings.Contains(s, "Do you want to") && strings.Contains(s, "1. Yes"):
					tmuxRun("send-keys", "-t", p, "Enter")
				}
			}
			poll()
			if done() {
				return
			}
		}
		t.Fatalf("timed out waiting for %s", what)
	}
	// ask types a question into the agent this test started (never an owner's
	// agent) and waits for a line of the answer to hold want.
	ask := func(pane, question string, want *regexp.Regexp, node *tree.Node) {
		t.Helper()
		tmuxRun("send-keys", "-t", pane, "-l", question)
		time.Sleep(500 * time.Millisecond)
		tmuxRun("send-keys", "-t", pane, "Enter")
		settle("the answer to "+question, func() string { return pane }, func() bool {
			for _, line := range strings.Split(screen(pane), "\n") {
				if strings.Contains(line, "?") || strings.Contains(line, "number") {
					continue // the question itself
				}
				if want.MatchString(line) {
					return true
				}
			}
			return false
		})
	}

	// ---- an agent in its own worktree, started like Arbor does ----
	g, err := gitwork.New(ws.Home())
	if err != nil {
		t.Fatal(err)
	}
	mainSHA := gitIn(repo, "rev-parse", "main")
	wt, branch, err := g.CreateWorktree(t.Context(), repo, proj.ID, "memo", mainSHA)
	if err != nil {
		t.Fatal(err)
	}
	task := "Remember this: the secret number is 41. Create a file named note.txt containing the word hello, using the Write tool. Then reply stored."
	out := tmuxRun("new-session", "-d", "-P", "-F", "#{pane_id}\t#{pane_pid}", "-s", "memo", "-x", "120", "-y", "40", "-c", wt, "--",
		"/usr/bin/env", "-u", "ANTHROPIC_API_KEY", "-u", "ANTHROPIC_AUTH_TOKEN", "-u", "CLAUDECODE",
		"claude", "--model", "haiku", "--permission-mode", "acceptEdits", task)
	pane, pidText, _ := strings.Cut(strings.TrimSpace(out), "\t")
	pid, _ := strconv.Atoi(pidText)
	pump(func() tea.Msg {
		return agentsview.AgentStartedMsg{Name: "memo", ProjectID: proj.ID, Runtime: tree.RuntimeClaude,
			Wt: &agentsview.WorktreeMade{Path: wt, Branch: branch, Base: "main", ForkPoint: mainSHA, Title: "memo", Pane: pane, PID: pid}}
	})
	var node *tree.Node
	for _, n := range m.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.Title == "memo" {
			node = n
		}
	}
	if node == nil {
		t.Fatal("no agent node")
	}
	settle("the agent to write note.txt and go idle", func() string { return pane }, func() bool {
		_, err := os.Stat(filepath.Join(wt, "note.txt"))
		return err == nil && !strings.HasPrefix(node.ClaudeID, "tmux:") && node.ClaudeID != "" && (node.ClaudeState == "idle" || node.ClaudeState == "done")
	})
	sessionID := node.ClaudeID // the listing id; resume needs the program's own id, which the pause saves
	t.Logf("agent %s idle in %s on %s", sessionID, wt, branch)

	press := func(k string) tea.Cmd {
		m.agents.SetCursorKey(liveRowKey(m, node))
		m.View()
		return pressCmd(m, k)
	}
	pauseIt := func() {
		t.Helper()
		pump(press("w"))
		if !m.tv.ConfirmOpen() {
			t.Fatalf("no pause question; notice %q", m.notice)
		}
		t.Logf("=== pause pane ===\n%s", m.tv.AgentFoldView())
		m.View()                           // a panel takes keys once it has been drawn...
		time.Sleep(300 * time.Millisecond) // ...and has been on screen a moment
		pump(pressCmd(m, "y"))
		t.Logf("notice after y: %q, pane open %v, view %v, node %+v", m.notice, m.tv.ConfirmOpen(), m.view, node.Paused)
		if !node.Paused {
			t.Fatalf("not paused; notice %q", m.notice)
		}
		time.Sleep(2 * time.Second)
		if strings.Contains(panes(), node.Process.TmuxPane+"\n") && node.Process.TmuxPane != "" && strings.Contains(panes(), pane) {
			t.Error("the agent's pane is still running")
		}
		poll()
		poll()
		if !node.Paused || node.Status == tree.StatusKilled {
			t.Errorf("a poll changed the paused node: paused %v status %v", node.Paused, node.Status)
		}
		if _, err := os.Stat(wt); err != nil || gitIn(repo, "branch", "--list", branch) == "" {
			t.Error("the worktree or branch is gone after the pause")
		}
	}
	resumeIt := func() string {
		t.Helper()
		pump(press("w"))
		t.Logf("notice after w: %q", m.notice)
		if node.Paused || node.Process.TmuxPane == "" {
			t.Fatalf("not resumed; notice %q", m.notice)
		}
		p := paneOf(node.Process.TmuxSession)
		if p != node.Process.TmuxPane {
			t.Errorf("recorded pane %s, tmux says %s", node.Process.TmuxPane, p)
		}
		return p
	}

	// ---- pause, then resume ----
	pauseIt()
	t.Logf("saved resume id %q (the listing id was %q)", node.ResumeID, sessionID)
	if node.ResumeID == "" {
		t.Fatal("the pause saved no session id to resume")
	}
	if got := gitIn(repo, "log", "-1", "--format=%s", branch); got != "arbor: pause" {
		t.Errorf("tip after pause = %q (note.txt must be committed)", got)
	}
	if got := gitIn(repo, "show", branch+":note.txt"); got != "hello" {
		t.Errorf("note.txt on the branch = %q", got)
	}
	p := resumeIt()
	settle("the resumed agent to be ready", func() string { return p }, func() bool {
		s := screen(p)
		return strings.Contains(s, "❯") || strings.Contains(s, "> ")
	})
	if strings.Contains(screen(p), "42") {
		t.Fatal("42 is on the screen before the question; the check would prove nothing")
	}
	ask(p, "What is the secret number plus one? Reply with only the digits.", regexp.MustCompile(`\b42\b`), node)
	t.Logf("=== screen after the first resume ===\n%s", screen(p))
	agents := 0
	for _, n := range m.tree.State().Nodes {
		if n.Type == tree.NodeAgent {
			agents++
		}
	}
	t.Logf("the resumed agent is listed as %q; agent nodes in the tree: %d", node.ClaudeID, agents)
	if agents != 1 || node.ClaudeID == "" || strings.HasPrefix(node.ClaudeID, "tmux:") {
		t.Errorf("the poll did not adopt the resumed agent into its own node (id %q, %d agent nodes)", node.ClaudeID, agents)
	}

	// ---- pause again, remove the folder by hand, resume ----
	settle("the agent to be idle", func() string { return p }, func() bool {
		return node.ClaudeState == "idle" || node.ClaudeState == "done"
	})
	pauseIt()
	gitIn(repo, "worktree", "remove", "--force", wt)
	if _, err := os.Stat(wt); err == nil {
		t.Fatal("the folder is still there")
	}
	p = resumeIt()
	if _, err := os.Stat(filepath.Join(wt, "note.txt")); err != nil {
		t.Error("the folder was not put back with its files")
	}
	settle("the resumed agent to be ready", func() string { return p }, func() bool {
		s := screen(p)
		return strings.Contains(s, "❯") || strings.Contains(s, "> ")
	})
	if strings.Contains(screen(p), "40") {
		t.Fatal("40 is on the screen before the question")
	}
	ask(p, "What is the secret number minus one? Reply with only the digits.", regexp.MustCompile(`\b40\b`), node)
	t.Logf("=== screen after the second resume ===\n%s", screen(p))
	t.Logf("=== tree ===\n%s", m.View())
	fmt.Fprintln(os.Stderr, "live ship check done")
}
