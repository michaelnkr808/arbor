package agentsview

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the preview of a tmux agent: the last lines of its terminal,
// shown under the details in the Agents view.
//
// The idea in plain words: when you select an agent that lives in a tmux
// session, Arbor looks over its shoulder. Once per poll it asks tmux "what is
// on that pane's screen?", keeps the answer in memory, and draws the bottom of
// it. The text is only ever on screen. It is not logged, not saved in the
// session or in tasks, and not sent to any model.

// previewLines is how many lines back from the bottom of the pane are read.
// It is also the most lines kept in memory; the right pane draws only the
// newest ones that fit its height.
const previewLines = 60

// ScreenPreview is the text last read from the selected agent's pane.
type ScreenPreview struct {
	Name string // the tmux session the text belongs to; "" when there is none
	Text string // already cleaned (see cleanScreen); never written anywhere
	Busy bool   // a capture is in flight (never more than one)
	// Pane is the tmux pane the text was read from, "" when it was read from
	// the session's active pane (an agent Arbor may not answer).
	Pane string
	// Prompt is the permission prompt on the pane Arbor identified as this
	// agent's, when it shows one Arbor knows (answer.go).
	Prompt   tmuxdesk.Prompt
	Question tmuxdesk.Question
}

// PreviewMsg is the answer to one capture.
type PreviewMsg struct {
	Name string
	Text string
	Err  error
	Pane string // the pane the text came from (see ScreenPreview.Pane)
	// Prompt is what the identified pane showed (answer.go).
	Prompt tmuxdesk.Prompt
	// Gen is the answer generation when the read began (answer.go); a read
	// that began before an answer was sent is dropped.
	Gen int

	question tmuxdesk.Question
	asked    bool
	keySeq   int
}

// selectedTmuxName is the tmux session of the selected row in the Agents view,
// or "" when another view is open, nothing is selected, or the row is not a
// tmux agent. Only this row is ever captured.
func (m *State) selectedTmuxName() string {
	if !m.rowsViewActive() {
		return ""
	}
	row, ok := m.previewRow()
	if !ok {
		return ""
	}
	return row.TmuxName
}

// dropStalePreview forgets the text when the selection is no longer the agent
// it was read from. It runs when the cursor moves and after every poll.
func (m *State) dropStalePreview() {
	p := &m.agents.Preview
	if p.Name != "" && (p.Name != m.selectedTmuxName() || p.Pane != m.probeTarget().PaneID) {
		p.Name, p.Text, p.Pane, p.Prompt, p.Question = "", "", "", tmuxdesk.Prompt{}, tmuxdesk.Question{}
	}
}

// fetchPreview returns the command that captures the selected agent's pane,
// or nil when there is nothing to do. When the reason is anything but "a
// capture is already running" (no desk, tmux gone, the selected row is not a
// tmux agent) the stored screen is cleared too, so a stale one never stays.
// handlePoll calls it once per poll, which sets the refresh rate;
// fetchPreviewIfNew adds one read when the selection changes.
func (m *State) fetchPreview() tea.Cmd {
	a := &m.agents
	m.dropStalePreview()
	name := m.selectedTmuxName()
	if a.Preview.Busy {
		return nil
	}
	if name == "" || m.desk == nil || !m.desk.Available() || a.Stopped {
		a.Preview.Name, a.Preview.Text = "", ""
		return nil
	}
	a.Preview.Busy = true
	// Copy what the goroutine needs; it must not read the model.
	desk, ctx := m.desk, a.Ctx
	target, program := m.probeAgent()
	pane := target.PaneID // "" when the agent is not one Arbor may answer
	gen := a.Answer.Gen   // an answer sent meanwhile makes this read stale
	return func() tea.Msg {
		if pane == "" {
			text, err := desk.CapturePane(ctx, name, previewLines)
			return PreviewMsg{Name: name, Text: cleanScreen(text), Err: err, Gen: gen}
		}
		// One capture of the identified pane serves the screen shown and the
		// prompt read from it, so they can never be about two different panes.
		text, err := desk.CapturePaneByID(ctx, pane, previewLines)
		var prompt tmuxdesk.Prompt
		var question tmuxdesk.Question
		if err == nil {
			prompt = tmuxdesk.ParsePromptFor(program, text)
			prompt.PaneID = pane
			question = ScreenQuestion(program, text)
		}
		return PreviewMsg{Name: name, Pane: pane, Text: cleanScreen(text), Err: err, Prompt: prompt, question: question, Gen: gen}
	}
}

// fetchPreviewIfNew reads the screen right away when the selected agent is not
// the one the stored screen belongs to (the cursor moved, or the Agents view
// was just shown), so the owner does not wait for the next poll. When the
// screen is already for the selected agent it does nothing, which keeps keys
// from causing reads: only the poll refreshes.
func (m *State) fetchPreviewIfNew() tea.Cmd {
	// Two rows can share a session name (two panes), so the pane counts too.
	if name := m.selectedTmuxName(); name != "" && name == m.agents.Preview.Name && m.probeTarget().PaneID == m.agents.Preview.Pane {
		return nil
	}
	return m.fetchPreview()
}

// handlePreview keeps a capture only if its agent is still the selected one.
// A failed capture clears the preview, so the pane falls back to the plain
// details.
func (m *State) handlePreview(msg PreviewMsg) tea.Cmd {
	m.takePreview(msg)
	return m.afterPreview(msg)
}

func (m *State) takePreview(msg PreviewMsg) {
	p := &m.agents.Preview
	p.Busy = false
	defer func() { // answer mode ends when what it was opened for is gone
		mode := m.agents.Answer.Mode
		if mode.On && !m.modeValid() {
			m.agents.Answer.Mode = answerMode{}
			// Said out loud, so the digit that follows is not a silent key.
			if mode.View == m.host.View() && m.probeTarget().PaneID == mode.Pane {
				m.host.SetNotice("Its question changed or went away; nothing was pressed (A to look again)")
			}
		}
	}()
	if msg.Gen != m.agents.Answer.Gen {
		return // an answer went out after this read began: its screen is old
	}
	if msg.Err != nil || msg.Name != m.selectedTmuxName() || msg.Pane != m.probeTarget().PaneID {
		p.Name, p.Text, p.Pane, p.Prompt, p.Question = "", "", "", tmuxdesk.Prompt{}, tmuxdesk.Question{}
		return
	}
	p.Name, p.Text, p.Pane, p.Prompt, p.Question = msg.Name, msg.Text, msg.Pane, msg.Prompt, msg.question
}

// cleanScreen makes captured text safe to draw: control characters and
// bidirectional overrides are removed (so a program in the pane cannot send
// escape sequences through Arbor), tabs become spaces, a line's trailing
// spaces go, and the blank lines at the bottom (the empty part of the screen)
// are dropped.
func cleanScreen(raw string) string {
	lines := strings.Split(ui.SafeText(strings.ReplaceAll(raw, "\r", "")), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(strings.ReplaceAll(l, "\t", "    "), " ")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > previewLines {
		lines = lines[len(lines)-previewLines:]
	}
	return strings.Join(lines, "\n")
}
