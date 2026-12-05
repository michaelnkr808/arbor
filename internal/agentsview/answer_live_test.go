//go:build live

package agentsview

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The live test answers real agents. It runs only when ARBOR_LIVE_ANSWER is
// set to the throwaway folder to work in. It uses a private tmux server
// (-L arbor-live-answer, started with -f /dev/null, TMUX unset), starts the
// agents itself with the API keys stripped, and never touches any session it
// did not start. The caller kills the server and cleans up afterwards.
//
//	ARBOR_LIVE_ANSWER=<folder> ARBOR_LIVE_PROGRAM=claude|codex go test -tags live ./internal/agentsview -run Live -v

const liveSocket = "arbor-live-answer"

func liveEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case "TMUX", "TMUX_PANE", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "CODEX_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "OPENROUTER_API_KEY":
			continue
		}
		env = append(env, kv)
	}
	return env
}

func liveTmux(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("tmux", append([]string{"-L", liveSocket, "-f", "/dev/null"}, args...)...)
	cmd.Env = liveEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("tmux %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestLiveAnswer(t *testing.T) {
	dir := os.Getenv("ARBOR_LIVE_ANSWER")
	if dir == "" {
		t.Skip("set ARBOR_LIVE_ANSWER=<throwaway folder> to run the live answer test")
	}
	program := os.Getenv("ARBOR_LIVE_PROGRAM")
	var command, session, ask string
	switch program {
	case "claude":
		session = "ag"
		command = `env -u ANTHROPIC_API_KEY -u ANTHROPIC_AUTH_TOKEN -u OPENAI_API_KEY -u CODEX_API_KEY -u GEMINI_API_KEY -u GOOGLE_API_KEY -u OPENROUTER_API_KEY claude --model haiku --setting-sources "" --permission-mode manual 'Create a file named hello.txt containing hi using the Write tool, then say done.'`
	case "codex":
		session = "cx"
		command = `env -u ANTHROPIC_API_KEY -u ANTHROPIC_AUTH_TOKEN -u OPENAI_API_KEY -u CODEX_API_KEY -u GEMINI_API_KEY -u GOOGLE_API_KEY -u OPENROUTER_API_KEY codex -m gpt-6-luna -c model_reasoning_effort=low -a on-request -s read-only 'Create a file named cxfile1.txt containing hi in the current folder. The sandbox is read-only, so request escalated permissions for it.'`
	default:
		t.Fatal("ARBOR_LIVE_PROGRAM must be claude or codex")
	}
	ask = "Reply with only the word: pong"

	liveTmux(t, "new-session", "-d", "-s", session, "-x", "120", "-y", "40", "-c", dir, command)
	pane := strings.TrimSpace(liveTmux(t, "list-panes", "-t", "="+session+":", "-F", "#{pane_id}"))
	panePid, _ := strconv.Atoi(strings.TrimSpace(liveTmux(t, "list-panes", "-t", "="+session+":", "-F", "#{pane_pid}")))

	desk := tmuxdesk.New()
	desk.Socket = liveSocket
	desk.Getenv = func(string) string { return "" }
	ctx := context.Background()

	// A State exactly as the poll leaves it: the agent mapped to its pane by
	// following its process up to the pane (askTmux), or the Codex pane list.
	s, h, alpha, _ := newState(t)
	s.EnableDesk(desk)
	s.agents.Ctx = ctx
	s.agents.OwnSession = "arbor-not-here"
	s.agents.TmuxNames, s.agents.TmuxPanes = map[string]string{}, map[string]string{}
	if program == "claude" {
		sess := claudecode.Session{ID: "s1", Name: "s1", Kind: claudecode.KindInteractive, PID: panePid, State: claudecode.StateNeedsYou, Started: time.Now()}
		res := askTmux(ctx, desk, []claudecode.Session{sess}, "", nil)
		s.agents.TmuxNames, s.agents.TmuxPanes = res.Names, res.Panes
		t.Logf("pid ancestry put the agent in session %q pane %q", res.Names["s1"], res.Panes["s1"])
		if res.Names["s1"] != session || res.Panes["s1"] != pane {
			t.Fatalf("the agent was not identified: %+v", res)
		}
		place(s, map[string]workspace.Project{"s1": alpha}, sess)
	} else {
		s.agents.CodexPanes = AskCodex(ctx, desk, nil).Panes
		if len(s.agents.CodexPanes) != 1 || s.agents.CodexPanes[0].PaneID != pane {
			t.Fatalf("codex pane not found: %+v", s.agents.CodexPanes)
		}
		s.agents.Polled = true
	}
	for i, row := range s.AgentRows() {
		if row.Session != nil || row.Runtime == runtimeCodex {
			s.agents.Cursor, s.agents.CursorKey = i, row.Key
		}
	}

	refresh := func() {
		cmd := s.fetchPreview()
		if cmd != nil {
			s.Update(cmd())
		}
	}
	step := func(cmd tea.Cmd) {
		if cmd != nil {
			s.Update(cmd())
		}
	}
	deadline := time.Now().Add(150 * time.Second)
	handledFirstRun := false
	for {
		refresh()
		p := s.agents.Preview.Prompt
		if p.Kind == tmuxdesk.PromptRefused {
			t.Logf("FIRST-RUN SCREEN REFUSED, right pane says:\n%s", s.agentsDetail(100, 30))
			if _, used := s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")}); used {
				t.Fatal("a digit was used on a first-run screen")
			}
			if handledFirstRun {
				t.Fatal("first-run screen stuck")
			}
			handledFirstRun = true
			// The owner's part: answer it in the terminal.
			if program == "claude" {
				liveTmux(t, "send-keys", "-t", pane, "Down")
				time.Sleep(300 * time.Millisecond)
				liveTmux(t, "send-keys", "-t", pane, "Enter")
			} else {
				liveTmux(t, "send-keys", "-t", pane, "2")
			}
		}
		if p.Answerable() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no prompt appeared:\n%s", liveTmux(t, "capture-pane", "-p", "-t", pane))
		}
		time.Sleep(time.Second)
	}
	t.Logf("PROMPT FOUND, right pane:\n%s", s.agentsDetail(100, 30))

	s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")}) // answer mode
	cmd, used := s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")})
	if !used {
		t.Fatal("digit 1 not used")
	}
	step(cmd)
	t.Logf("after pressing 1: notice %q, log %q", h.notice, h.logs)
	if len(h.logs) != 1 || !strings.HasPrefix(h.logs[0], "answered ") {
		t.Fatalf("log = %q", h.logs)
	}
	t.Logf("SCREEN AFTER THE ANSWER:\n%s", waitScreen(t, pane, 90*time.Second, func(scr string) bool {
		ok, _ := tmuxdesk.ReplyReady(scr, program)
		return ok && !strings.Contains(scr, "Working") && !strings.Contains(scr, "esc to interrupt")
	}))

	// A typed reply.
	refresh()
	cmd, _ = s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	step(cmd)
	if !s.ReplyOpen() {
		t.Fatalf("the reply box did not open: %q", h.notice)
	}
	for _, ch := range ask {
		s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(string(ch))})
	}
	t.Logf("RIGHT PANE WITH THE BOX:\n%s", s.agentsDetail(100, 30))
	cmd, _ = s.HandleKey(tea.KeyMsg{Type: tea.KeyEnter})
	step(cmd)
	t.Logf("after the reply: notice %q, log %q", h.notice, h.logs)
	if len(h.logs) != 2 || h.logs[1] != "replied to "+session {
		t.Fatalf("log = %q", h.logs)
	}
	t.Logf("SCREEN AFTER THE REPLY:\n%s", waitScreen(t, pane, 90*time.Second, func(scr string) bool {
		return strings.Count(scr, "pong") >= 2
	}))
}

// waitScreen polls the pane until ok(screen) holds, and returns the screen.
func waitScreen(t *testing.T, pane string, within time.Duration, ok func(string) bool) string {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		scr := liveTmux(t, "capture-pane", "-p", "-t", pane, "-S", "-60")
		if ok(scr) {
			return scr
		}
		if time.Now().After(deadline) {
			t.Fatalf("the screen never looked right:\n%s", scr)
		}
		time.Sleep(time.Second)
	}
}
