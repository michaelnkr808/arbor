package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// probeRig is a State whose desk's tmux prints the file screen for every
// capture: what the agent's pane shows now.
func probeRig(t *testing.T) (*State, string) {
	t.Helper()
	s, _, _, _ := newState(t)
	dir := t.TempDir()
	screen := filepath.Join(dir, "screen.txt")
	bin := filepath.Join(dir, "tmux")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat "+screen+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := tmuxdesk.New()
	d.TmuxBin = bin
	s.EnableDesk(d)
	s.agents.Ctx = context.Background()
	return s, screen
}

// runProbe sends the reads probeTrust starts and takes their answers in.
func runProbe(t *testing.T, s *State) int {
	t.Helper()
	cmd := s.probeTrust()
	if cmd == nil {
		return 0
	}
	n := 0
	var take func(msg tea.Msg)
	take = func(msg tea.Msg) {
		switch m := msg.(type) {
		case tea.BatchMsg:
			for _, c := range m {
				if c != nil {
					take(c())
				}
			}
		case TrustProbeMsg:
			n++
			s.handleTrustProbe(m)
		}
	}
	take(cmd())
	return n
}

// An agent whose first start showed the trust dialog is listed once it was
// trusted: its pane is read again until the dialog is gone, so the flag that
// makes :close (and :restart) refuse it as "waiting on a
// startup question" clears. While the dialog is still on screen it stays.
func TestTrustFlagClearsOnceTheDialogIsGoneEvenAfterTheAgentIsListed(t *testing.T) {
	s, screen := probeRig(t)
	if err := os.WriteFile(screen, []byte(trustScreen), 0o644); err != nil {
		t.Fatal(err)
	}
	s.agents.Started = map[string]StartedAgent{"ag1": {At: time.Now().Add(-time.Minute), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramClaude}}
	if got := runProbe(t, s); got != 1 || !s.OnStartupPrompt("ag1") {
		t.Fatalf("reads %d, flag %v: the unlisted agent on the trust dialog is not flagged", got, s.OnStartupPrompt("ag1"))
	}

	// Listed now (Claude Code may list it before the dialog is answered):
	// the dialog is still on screen, so the flag stays.
	s.agents.TmuxNames = map[string]string{"S1": "ag1"}
	st := s.agents.Started["ag1"]
	st.ProbedAt = time.Now().Add(-time.Minute)
	s.agents.Started["ag1"] = st
	if got := runProbe(t, s); got != 1 || !s.OnStartupPrompt("ag1") {
		t.Fatalf("reads %d, flag %v: a listed agent still on the dialog was not read again, or lost its flag", got, s.OnStartupPrompt("ag1"))
	}

	// Trusted, and talking: the next read clears it.
	if err := os.WriteFile(screen, []byte(idleClaudeScreen), 0o644); err != nil {
		t.Fatal(err)
	}
	st = s.agents.Started["ag1"]
	st.ProbedAt = time.Now().Add(-time.Minute)
	s.agents.Started["ag1"] = st
	if got := runProbe(t, s); got != 1 || s.OnStartupPrompt("ag1") {
		t.Fatalf("reads %d, flag %v: the flag did not clear once the dialog was gone", got, s.OnStartupPrompt("ag1"))
	}

	// A listed agent with no flag is not read again.
	st = s.agents.Started["ag1"]
	st.ProbedAt = time.Now().Add(-time.Minute)
	s.agents.Started["ag1"] = st
	if got := runProbe(t, s); got != 0 {
		t.Errorf("a listed agent with no startup question was read %d times", got)
	}
}

// An agent started with --add-dir sits on Claude's "Adding a new directory" question and is never
// listed: it is flagged like the trust dialog, so it keeps its record and A then 1 answers it.
func TestAnAgentOnTheAddDirQuestionIsFlaggedAsOnAStartupQuestion(t *testing.T) {
	s, screen := probeRig(t)
	if err := os.WriteFile(screen, []byte("\n Adding a new directory:\n /Users/me/data\n\n This session hasn't worked here before. Is this a directory you created or one you trust?\n Claude Code'll be able to read, edit, and execute files here.\n\n Security guide\n\n ❯ No, exit\n   Yes, add it\n\n Enter to confirm · Esc to cancel\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.agents.Started = map[string]StartedAgent{"ag1": {At: time.Now().Add(-time.Minute), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramClaude, Flags: "--add-dir /Users/me/data"}}
	if got := runProbe(t, s); got != 1 || !s.OnStartupPrompt("ag1") {
		t.Fatalf("reads %d, flag %v: the agent on the add-dir question is not flagged", got, s.OnStartupPrompt("ag1"))
	}
}
