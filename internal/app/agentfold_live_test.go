//go:build live

package app

// A live check of folding an agent branch. It runs only when
// ARBOR_LIVE_FOLD=1. It makes its own throwaway repository and Arbor home in
// temp folders, uses a PRIVATE tmux server (its own socket, -f /dev/null, TMUX
// unset), and runs real Claude Code agents on haiku with the API keys
// stripped. It answers only the prompts of the agents it started itself (the
// trust question for the throwaway repo, a child's file-write permission). The
// server is killed at the end, which ends every agent it started.
//
//	ARBOR_LIVE_FOLD=1 go test ./internal/app -tags live -run AgentFoldLive -v -timeout 25m
//
// What it shows: a parent agent in its own worktree, a child branched from it
// with b that writes a file, the child folding clean (the parent's branch has
// the child's commit, the parent was told, the child was stopped and cleaned
// up), and a second child whose edit conflicts with the parent getting the
// ask-the-parent ending instead (no code changed).

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

func TestAgentFoldLive(t *testing.T) {
	if os.Getenv("ARBOR_LIVE_FOLD") != "1" {
		t.Skip("set ARBOR_LIVE_FOLD=1 to run the live fold check")
	}
	// TestMain says claude is missing for the ordinary tests; this one uses it.
	oldAvail := common.ClaudeAvailable
	common.ClaudeAvailable = func() bool { _, err := exec.LookPath("claude"); return err == nil }
	t.Cleanup(func() { common.ClaudeAvailable = oldAvail })
	socket := fmt.Sprintf("arbor-live-fold-%d", os.Getpid())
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

	// The throwaway repository.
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

	// Arbor: a temp home with this one project, Claude Code on haiku.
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

	// pump runs a command and everything it leads to, leaving out the timers.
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
	paneOf := func(session string) string {
		return strings.TrimSpace(tmuxRun("list-panes", "-t", "="+session+":", "-F", "#{pane_id}"))
	}
	screen := func(pane string) string { return tmuxRun("capture-pane", "-p", "-t", pane, "-S", "-60") }
	nodeTitled := func(prefix string) *tree.Node {
		for _, n := range m.tree.State().Nodes {
			if n.Type == tree.NodeAgent && strings.HasPrefix(n.Title, prefix) {
				return n
			}
		}
		return nil
	}
	// settle answers the prompts of the agents this test started (trust for
	// the throwaway repo, a file write) and polls until done says yes.
	settle := func(what string, panes func() []string, done func() bool) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Minute)
		for time.Now().Before(deadline) {
			time.Sleep(2 * time.Second)
			for _, p := range panes() {
				s := screen(p)
				switch {
				case strings.Contains(s, "trust") && strings.Contains(s, "Enter to confirm"):
					tmuxRun("send-keys", "-t", p, "Down")
					tmuxRun("send-keys", "-t", p, "Enter")
				case strings.Contains(s, "Do you want to") && strings.Contains(s, "1. Yes"):
					tmuxRun("send-keys", "-t", p, "Enter") // "Yes" is the default
				}
			}
			poll()
			if done() {
				return
			}
		}
		t.Fatalf("timed out waiting for %s", what)
	}
	ctx := context.Background()

	// ---- the parent: an agent in its own worktree, started like Arbor does ----
	g, err := gitwork.New(ws.Home())
	if err != nil {
		t.Fatal(err)
	}
	mainSHA := gitIn(repo, "rev-parse", "main")
	pwt, pbranch, err := g.CreateWorktree(ctx, repo, proj.ID, "parent", mainSHA)
	if err != nil {
		t.Fatal(err)
	}
	task := "Create a file named parent.txt containing the word parent, using the Write tool. Do nothing else. Then reply done."
	out := tmuxRun("new-session", "-d", "-P", "-F", "#{pane_id}\t#{pane_pid}", "-s", "parent", "-x", "120", "-y", "40", "-c", pwt, "--",
		"/usr/bin/env", "-u", "ANTHROPIC_API_KEY", "-u", "ANTHROPIC_AUTH_TOKEN", "-u", "CLAUDECODE",
		"claude", "--model", "haiku", "--permission-mode", "acceptEdits", task)
	ppane, ppidText, _ := strings.Cut(strings.TrimSpace(out), "\t")
	ppid, _ := strconv.Atoi(ppidText)
	pump(func() tea.Msg {
		return agentsview.AgentStartedMsg{Name: "parent", ProjectID: proj.ID, Runtime: tree.RuntimeClaude,
			Wt: &agentsview.WorktreeMade{Path: pwt, Branch: pbranch, Base: "main", ForkPoint: mainSHA, Title: "parent", Pane: ppane, PID: ppid}}
	})
	parent := nodeTitled("parent")
	if parent == nil {
		t.Fatal("no parent node")
	}
	settle("the parent to write parent.txt and go idle", func() []string { return []string{ppane} }, func() bool {
		_, err := os.Stat(filepath.Join(pwt, "parent.txt"))
		return err == nil && !strings.HasPrefix(parent.ClaudeID, "tmux:") && (parent.ClaudeState == "idle" || parent.ClaudeState == "done")
	})
	t.Logf("parent %s is idle in %s", parent.ClaudeID, pwt)
	// The parent's own work is committed, so its worktree is clean (a fold
	// into a dirty worktree takes the ask-the-parent path instead; that is
	// checked with the second child).
	gitIn(pwt, "add", "-A")
	gitIn(pwt, "commit", "-q", "-m", "parent's work")

	// branch makes a child of the parent through the b flow (agent branch).
	branch := func(instr, prefix string) *tree.Node {
		t.Helper()
		pump(m.agents.BeginAgentBranch(m.project, parent))
		pump(m.agents.AcceptBranchInstruction(instr))
		pump(m.agents.AnswerQuestion("y"))
		child := nodeTitled(prefix)
		if child == nil {
			t.Fatalf("no child node; notice %q", m.notice)
		}
		info, _ := child.BranchInfo()
		t.Logf("child %q in %s on %s, tmux %s %s %d", child.Title, info.Worktree, info.Branch, info.Session, info.Pane, info.PID)
		if info.Pane == "" || info.PID == 0 {
			t.Fatal("the start was not recorded")
		}
		return child
	}
	fold := func(child *tree.Node) string {
		t.Helper()
		m.agents.SetCursorKey(liveRowKey(m, child))
		m.View()
		cmd := pressCmd(m, "u")
		t.Logf("after u: pane open %v, notice %q, view %v prompt %v cursor %s/%s", m.tv.ConfirmOpen(), m.notice,
			m.view, m.claudePromptOpen(), liveRowKey(m, child), liveRowKey(m, child))
		pump(cmd)
		if !m.tv.ConfirmOpen() {
			t.Fatalf("no fold pane; notice %q", m.notice)
		}
		pane := m.tv.AgentFoldView()
		t.Logf("=== fold pane ===\n%s\n=== status: %s", pane, m.claudePromptView())
		return pane
	}

	// ---- child 1: a new file, folds clean ----
	child := branch("Create a file named child.txt containing the word child, using the Write tool. Then reply done.", "branch: Create a file")
	cinfo, _ := child.BranchInfo()
	settle("child 1 to write child.txt", func() []string { return []string{paneOf(cinfo.Session)} }, func() bool {
		_, err := os.Stat(filepath.Join(cinfo.Worktree, "child.txt"))
		return err == nil && !strings.HasPrefix(child.ClaudeID, "tmux:") && (child.ClaudeState == "idle" || child.ClaudeState == "done")
	})
	view := fold(child)
	if !strings.Contains(view, "clean") || !strings.Contains(view, "child.txt") {
		t.Fatalf("pane does not show a clean merge with child.txt")
	}
	m.View()                           // a panel takes keys once it has been drawn...
	time.Sleep(300 * time.Millisecond) // ...and has been on screen a moment
	pump(pressCmd(m, "y"))
	t.Logf("notice after y: %q", m.notice)
	if got := gitIn(pwt, "show", "HEAD:child.txt"); got != "child" {
		t.Errorf("the parent's branch has child.txt = %q", got)
	}
	t.Logf("parent branch log:\n%s", gitIn(pwt, "log", "--oneline", "-4"))
	time.Sleep(3 * time.Second)
	ps := screen(ppane)
	if !strings.Contains(ps, "Folded from") {
		t.Errorf("the parent was not told; its screen:\n%s", ps)
	}
	if _, err := os.Stat(cinfo.Worktree); err == nil {
		t.Error("child 1's worktree is still there")
	}
	if gitIn(repo, "branch", "--list", cinfo.Branch) != "" {
		t.Error("child 1's branch is still there")
	}
	if strings.Contains(tmuxRun("list-panes", "-a", "-F", "#{pane_id}"), cinfo.Pane+"\n") {
		t.Error("child 1's pane is still running")
	}
	if child.Status != tree.StatusFolded {
		t.Errorf("child 1 node status %s", child.Status)
	}
	t.Logf("=== parent's screen after the fold ===\n%s", ps)
	settle("the parent to be idle again", func() []string { return []string{ppane} }, func() bool {
		return parent.ClaudeState == "idle" || parent.ClaudeState == "done"
	})

	// ---- child 2: an edit that conflicts with the parent's own ----
	child2 := branch("Overwrite a.txt so that its whole content is the single word child2, using the Write tool. Then reply done.", "branch: Overwrite a.txt")
	c2, _ := child2.BranchInfo()
	settle("child 2 to edit a.txt", func() []string { return []string{paneOf(c2.Session)} }, func() bool {
		data, _ := os.ReadFile(filepath.Join(c2.Worktree, "a.txt"))
		return strings.Contains(string(data), "child2") && !strings.HasPrefix(child2.ClaudeID, "tmux:") &&
			(child2.ClaudeState == "idle" || child2.ClaudeState == "done")
	})
	// The parent's branch moves on with its own edit of the same line.
	writeFile(t, filepath.Join(pwt, "a.txt"), "parent edit\n")
	gitIn(pwt, "commit", "-q", "-am", "parent's own edit")
	before := gitIn(pwt, "rev-parse", "HEAD")
	view = fold(child2)
	if !strings.Contains(view, "would conflict in a.txt") || !strings.Contains(view, "y changes no code") {
		t.Fatalf("pane does not offer the merge request")
	}
	m.View()                           // a panel takes keys once it has been drawn...
	time.Sleep(300 * time.Millisecond) // ...and has been on screen a moment
	pump(pressCmd(m, "y"))
	t.Logf("notice after y: %q", m.notice)
	time.Sleep(3 * time.Second)
	if gitIn(pwt, "rev-parse", "HEAD") != before {
		t.Error("the parent's branch moved")
	}
	ps = screen(ppane)
	if !strings.Contains(ps, "Please merge branch "+c2.Branch) {
		t.Errorf("the parent was not asked to merge; its screen:\n%s", ps)
	}
	if _, err := os.Stat(c2.Worktree); err != nil || gitIn(repo, "branch", "--list", c2.Branch) == "" {
		t.Error("child 2 was cleaned up without a merge")
	}
	if !strings.Contains(tmuxRun("list-panes", "-a", "-F", "#{pane_id}"), c2.Pane) {
		t.Error("child 2 was stopped without a merge")
	}
	t.Logf("=== parent's screen after the request ===\n%s", ps)
	t.Logf("=== tree ===\n%s", m.View())
}

// liveRowKey is the key of an agent's row on the agents list: a running agent
// is listed through its session, a paused or restart-stopped one by its node.
func liveRowKey(m *Model, n *tree.Node) string {
	if n.Paused || n.StoppedByRestart {
		return agentsview.NodeRowKey(m.project.ID, n.ID)
	}
	return "claude:" + n.ClaudeID
}
