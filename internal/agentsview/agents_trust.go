package agentsview

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// This file is the one-time look at an agent that is slow to appear.
//
// The idea in plain words: the first time an agent runs in a new folder,
// Claude Code (or Codex) stops on a "do you trust this folder?" question and
// waits for a person. Until it is answered the agent never shows up in the
// list, so it looks stuck for no reason. When an agent Arbor started is still
// not listed after a few seconds, Arbor reads its pane once, read-only. If it
// is that question, the row says so and Enter shows the pane beside Arbor so
// the person can answer it, or A and 1 answers it from the list (1 trusts the
// folder, 2 exits; tmuxdesk's PromptClaudeTrust). Arbor never picks an answer
// by itself and never writes trust into any settings file.

// trustProbeAfter is how long a started agent may stay unlisted before its
// pane is read. A pane that showed a startup question is read again every
// trustReprobe (so the row clears once it is answered, and a second question
// that follows the first is seen); one that showed nothing is read again the
// same way until trustProbeUntil after the start.
const (
	trustProbeAfter = 5 * time.Second
	trustReprobe    = 3 * time.Second
	trustProbeUntil = 90 * time.Second
)

// TrustProbeMsg is the answer to one such read.
type TrustProbeMsg struct {
	Name    string
	Trust   bool // the pane showed the folder trust dialog
	Startup bool // the pane showed Claude's Code Mode question
	Failed  bool // the pane could not be read; what was known stays
}

// probeTrust sends the read for each started agent that is due one. It runs
// after each poll, never in Update itself. Only an agent whose pane Arbor
// recorded when it started it is read: while it is unlisted, and after that
// only while the last read still showed a startup question, so the flag clears
// once the question is gone (Claude Code may list the agent before the read
// that sees the question answered; a flag left set would make :close and :restart
// refuse it as "waiting on a startup question" for good).
func (m *State) probeTrust() tea.Cmd {
	if m.desk == nil || !m.desk.Available() {
		return nil
	}
	mapped := m.codexNames()
	for _, name := range m.agents.TmuxNames {
		mapped[name] = true
	}
	var cmds []tea.Cmd
	for _, name := range m.agents.startedNames() {
		st := m.agents.Started[name]
		flagged := st.Trust || st.Startup
		if st.Pane == "" || st.Ended || programs.ByProgram(st.Program).IsOpenCode() || programs.ByProgram(st.Program).Limited() || (mapped[name] && !flagged && !m.codexAsksAtStart(name)) || time.Since(st.At) < trustProbeAfter || time.Since(st.ProbedAt) < trustReprobe {
			continue
		}
		if !flagged && !st.ProbedAt.IsZero() && time.Since(st.At) > trustProbeUntil {
			continue
		}
		st.ProbedAt = time.Now()
		m.agents.Started[name] = st
		desk, ctx, pane, name := m.desk, m.agents.Ctx, st.Pane, name
		cmds = append(cmds, func() tea.Msg {
			text, err := desk.CapturePaneByID(ctx, pane, previewLines)
			if err != nil {
				return TrustProbeMsg{Name: name, Failed: true}
			}
			p := tmuxdesk.ParsePrompt(text)
			return TrustProbeMsg{Name: name,
				Trust:   p.Kind == tmuxdesk.PromptClaudeTrust || p.Kind == tmuxdesk.PromptRefused && (p.Refusal == tmuxdesk.RefusalTrust || p.Refusal == tmuxdesk.RefusalClaudeTrust),
				Startup: p.Kind == tmuxdesk.PromptClaudeStartup}
		})
	}
	return tea.Batch(cmds...)
}

func (m *State) codexAsksAtStart(name string) bool {
	return slices.ContainsFunc(m.agents.CodexPanes, func(p CodexPane) bool { return p.Name == name && p.Asks != "" })
}

// handleTrustProbe keeps what the read found.
func (m *State) handleTrustProbe(msg TrustProbeMsg) tea.Cmd {
	if st, ok := m.agents.Started[msg.Name]; ok && !msg.Failed && !st.Ended {
		if msg.Trust && !st.Trust && startedIsClaude(st) {
			m.trustReplacesStartNotice(msg.Name)
		}
		st.Trust, st.Startup = msg.Trust, msg.Startup
		m.agents.Started[msg.Name] = st
	}
	return nil
}

func startedIsClaude(st StartedAgent) bool {
	program := st.Program
	if program == "" {
		program = tmuxdesk.ProgramClaude
	}
	return programs.ByProgram(program).IsClaudeCode()
}

func (m *State) trustReplacesStartNotice(name string) {
	const stuck = "stuck? Enter shows it"
	shown := common.CleanLine(name, noticeNameRunes)
	n := m.host.Notice()
	rest, ok := strings.CutPrefix(n, "Started "+shown)
	if !ok || !strings.HasPrefix(rest, ";") && !strings.HasPrefix(rest, " ") {
		return
	}
	_, tail, found := strings.Cut(rest, stuck)
	if !found {
		return
	}
	m.host.SetNotice(shown + " is " + trustWaiting + tail)
}

// trustTarget is the pane to show for an unlisted agent whose pane showed the
// trust dialog (Enter shows it; answering goes through answerTargetFor).
func (m *State) trustTarget(row Row) (answerTarget, bool) {
	if row.Session != nil || row.TmuxName == "" {
		return answerTarget{}, false
	}
	st, ok := m.agents.Started[row.TmuxName]
	if !ok || !st.Trust || st.Ended || st.Pane == "" {
		return answerTarget{}, false
	}
	program := st.Program
	if program == "" {
		program = tmuxdesk.ProgramClaude
	}
	t, why := m.checkedTarget(answerTarget{Name: row.TmuxName, Program: program, Pane: tmuxdesk.Target{PaneID: st.Pane, Session: row.TmuxName, PID: st.PID}})
	return t, why == ""
}

// ---- Arbor's own throwaway sessions ----

// ownPID is Arbor's process id (a test replaces it).
var ownPID = os.Getpid

// ownChildren names the sessions that are Arbor's own throwaway runs: the
// copy of an agent's conversation that writes a fold, finish or ship summary
// is a headless "claude -p" that Arbor runs as a child process and that ends
// when the summary is done. Both must hold for a session to be named: its
// process descends from Arbor, and its command line has the print flag (-p or
// --print). Every real agent fails one of them: tmux agents are children of
// tmux and are not started with -p. The poll drops the named ones, so they show in neither the
// Tree nor the Agents view.
func ownChildren(ctx context.Context, desk *tmuxdesk.Desk, parents map[int]int, sessions []claudecode.Session) map[string]bool {
	me := map[int]bool{ownPID(): true}
	var pids []int
	for _, s := range sessions {
		if s.PID > 1 && tmuxdesk.HasAncestor(parents, s.PID, me) {
			pids = append(pids, s.PID)
		}
	}
	if len(pids) == 0 {
		return nil
	}
	args, err := desk.ProcessArgs(ctx, pids)
	if err != nil {
		return nil
	}
	var out map[string]bool
	for _, s := range sessions {
		if !slices.Contains(pids, s.PID) || !printRun(args[s.PID]) {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		out[s.ID] = true
	}
	return out
}

// printRun reports whether a command line is a headless print run.
func printRun(cmdline string) bool {
	for _, f := range strings.Fields(cmdline) {
		if f == "-p" || f == "--print" {
			return true
		}
	}
	return false
}

// withoutOwnChildren is the sessions of a poll less Arbor's own throwaway ones.
func withoutOwnChildren(sessions []claudecode.Session, drop map[string]bool) []claudecode.Session {
	if len(drop) == 0 {
		return sessions
	}
	kept := make([]claudecode.Session, 0, len(sessions))
	for _, s := range sessions {
		if !drop[s.ID] {
			kept = append(kept, s)
		}
	}
	return kept
}
