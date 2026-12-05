//go:build live

package app

// A live capture of the agents list with a real agent. It runs only
// when ARBOR_LIVE_TREE is set to a throwaway git repository. It uses a PRIVATE
// tmux server (-L arbor-live-agenttree, started with -f /dev/null, TMUX
// unset), starts the Claude Code lead itself with the API keys stripped, and
// never touches a session it did not start. The caller kills the server and
// cleans up afterwards.
//
//	ARBOR_LIVE_TREE=<folder> go test ./internal/app -tags live -run AgentTreeLive -v -timeout 15m

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const treeLiveSocket = "arbor-live-agenttree"

func treeLiveTmux(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("tmux", append([]string{"-L", treeLiveSocket, "-f", "/dev/null"}, args...)...)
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

func TestAgentTreeLive(t *testing.T) {
	dir := os.Getenv("ARBOR_LIVE_TREE")
	if dir == "" {
		t.Skip("set ARBOR_LIVE_TREE=<throwaway git repo> to run the live Tree capture")
	}
	t.Setenv("TMUX", "")
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", treeLiveSocket, "kill-server").Run() })

	// Arbor's own home: a temporary config folder with this one project.
	ws := workspace.Open(t.TempDir())
	proj, err := ws.AddProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	manager, err := OpenTree(ws.SessionPath(proj.ID))
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	m := New(manager, ws.SessionPath(proj.ID), Home{Workspace: ws, Project: proj, UserHome: home},
		keys.DefaultSettings(), filepath.Join(ws.Home(), "settings.json"))
	send(m, tea.WindowSizeMsg{Width: 80, Height: 24})

	client := claudecode.New()
	m.EnableClaude(client)
	defer m.StopClaude()
	desk := tmuxdesk.New()
	desk.Socket = treeLiveSocket
	desk.Getenv = func(string) string { return "" }
	m.EnableDesk(desk)
	m.agents.Inner().PollEvery = time.Second
	goView(m, common.ViewAgents)

	task := "Use the Agent tool exactly once, in the foreground, with the description make-hello-file, to start one subagent whose whole job is to create a file named hello.txt containing the word hi with the Write tool. Wait for it, then say done."
	command := `env -u ANTHROPIC_API_KEY -u ANTHROPIC_AUTH_TOKEN -u OPENAI_API_KEY -u CODEX_API_KEY -u GEMINI_API_KEY -u GOOGLE_API_KEY -u OPENROUTER_API_KEY claude --model haiku --setting-sources "" --permission-mode manual '` + task + `'`
	treeLiveTmux(t, "new-session", "-d", "-s", "arbor-live-lead", "-x", "120", "-y", "40", "-c", dir, command)
	pane := strings.TrimSpace(treeLiveTmux(t, "list-panes", "-t", "=arbor-live-lead:", "-F", "#{pane_id}"))

	poll := func() {
		cmd := m.agents.PollNow()
		if cmd == nil {
			return
		}
		for _, msg := range messages(cmd) {
			if _, ok := msg.(agentsview.ClaudeTickMsg); ok {
				continue
			}
			_, next := m.Update(msg)
			for _, n := range messages(next) {
				if _, ok := n.(agentsview.ClaudeTickMsg); !ok {
					m.Update(n)
				}
			}
		}
		feed(m, m.agentsAfterKey())
	}
	screen := func() string { return treeLiveTmux(t, "capture-pane", "-p", "-t", pane, "-S", "-40") }
	shown := func() string { return ansi.Strip(m.View()) }
	leadNode := func() *tree.Node {
		for _, n := range m.tree.State().Nodes {
			if n.Type == tree.NodeAgent && n.Title == "arbor-live-lead" {
				return n
			}
		}
		return nil
	}

	deadline := time.Now().Add(6 * time.Minute)
	trusted := false
	var captured, answered bool
	var asked string // what the prompt on the lead's screen said, to tell it is gone
	for time.Now().Before(deadline) && !answered {
		time.Sleep(2 * time.Second)
		s := screen()
		if !trusted && strings.Contains(s, "trust") && strings.Contains(s, "Enter to confirm") {
			// My own session: choose "Yes, I trust this folder" (the default is "No, exit").
			treeLiveTmux(t, "send-keys", "-t", pane, "Down")
			treeLiveTmux(t, "send-keys", "-t", pane, "Enter")
			trusted = true
			continue
		}
		poll()
		lead := leadNode()
		if lead == nil {
			continue
		}
		m.agents.SetCursorKey(liveRowKey(m, lead))
		feed(m, m.agentsAfterKey())
		view := shown()
		// The lead's own screen holds a permission prompt, and the agents list shows the lead.
		if !captured && strings.Contains(s, "Do you want") && strings.Contains(view, "arbor-live-lead") {
			asked = treeLivePromptSignature(s)
			// A only starts an answer once the view has read the prompt off the lead's
			// pane, which takes a poll or two. Until then, look again.
			press(m, "A")
			if !m.agents.AnswerModeOn() {
				continue
			}
			t.Logf("=== Agents list at 80x24: the lead, a prompt waiting ===\n%s", view)
			captured = true
			// Bubbletea draws after every update, and a digit is held until the answer
			// panel has been on screen a moment, so draw it and wait as a person would.
			m.View()
			time.Sleep(2 * oneSeenFor)
			m.View()
			for _, next := range feed(m, pressCmd(m, "1")) { // A then 1: answered through the Agents view's code
				feed(m, next) // what a refused or finished answer asks for: a new poll and a new read of the screen
			}
			t.Logf("right after A then 1: notice %q", m.notice)
			// The view refuses a digit when the screen moved since it read the prompt
			// ("look again"). A person would just try again, so the test does too.
			if !strings.HasPrefix(m.notice, "Answered ") {
				t.Logf("not answered yet, trying again: notice %q", m.notice)
				captured = false
				continue
			}
			answered = true
		}
	}
	if !captured {
		t.Fatalf("never saw the lead with a prompt waiting. Agents list:\n%s\nLead screen:\n%s", shown(), screen())
	}
	// The answer must have reached the agent: the prompt that was waiting is gone
	// from its pane, and the agent moved on (the file it was asked to make exists,
	// or a different prompt for its next step is waiting).
	moved := ""
	waitUntil := time.Now().Add(90 * time.Second)
	for time.Now().Before(waitUntil) {
		time.Sleep(2 * time.Second)
		s := screen()
		if strings.Contains(treeLiveSquash(s), asked) {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "hello.txt")); err == nil {
			moved = "hello.txt was written"
			break
		}
		if strings.Contains(s, "Do you want") {
			moved = "a new prompt for the next step is waiting"
			break
		}
	}
	poll()
	t.Logf("=== Agents list after A then 1 (notice %q) ===\n%s", m.notice, shown())
	t.Logf("=== The lead's own screen after the answer ===\n%s", screen())
	if moved == "" {
		t.Fatalf("the answer did not reach the agent: the prompt %q was still waiting or nothing followed it", asked)
	}
	t.Logf("the answer reached the agent: %s", moved)
}

// treeLivePromptSignature picks the permission prompt out of a screen: its
// question line ("Do you want to create hello.txt?"), so a later prompt for
// something else does not look like the same one.
func treeLivePromptSignature(screen string) string {
	lines := strings.Split(treeLiveSquash(screen), "\n")
	last := -1
	for i, l := range lines {
		if strings.Contains(l, "Do you want") {
			last = i
		}
	}
	if last < 0 {
		return ""
	}
	return lines[last]
}

// treeLiveSquash trims every line of a screen and drops the empty ones, so a
// prompt can be found again whatever its indent or the blank lines around it.
func treeLiveSquash(screen string) string {
	var out []string
	for _, l := range strings.Split(screen, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
