package app

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/llm/headless"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is ":usage": one tiny Haiku turn, run only when the owner asks,
// so Home can show a Claude figure when no agent has reported one lately.
//
// The idea in plain words: Claude Code only tells anyone how full its windows
// are while it does something. Agents Arbor started report it by themselves
// (usagehook); when none has run, ":usage" does the smallest possible turn and
// keeps the figure that comes with it, the same way any headless turn does. The
// turn is a headless `claude -p`, which strips the AI key variables like every
// child process (keys.StrippedEnv, see internal/llm/headless).

const usageProbeTimeout = 90 * time.Second

// usageProbeMsg is the answer of a :usage turn: what it reported and, when
// there is a home, what the file holds once that was saved (saveUsage).
type usageProbeMsg struct {
	windows []llm.UsageWindow
	err     error
	saved   map[string]workspace.UsageFigure
	saveErr error
}

// runUsageProbe is the turn itself. A variable so tests can replace it.
var runUsageProbe = func(ctx context.Context) ([]llm.UsageWindow, error) {
	p, err := headless.New("claude", "haiku", "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, usageProbeTimeout)
	defer cancel()
	req := llm.Request{
		System:       "Answer with the single word ok.",
		Conversation: llm.Conversation{}.AddUserText("ok?"),
		OneShot:      true,
	}
	var windows []llm.UsageWindow
	for ev := range p.Stream(ctx, req) {
		switch ev.Kind {
		case llm.EventUsage:
			windows = append(windows, ev.Window)
		case llm.EventError:
			return windows, ev.Err
		case llm.EventText, llm.EventToolUse, llm.EventDone, llm.EventThinking, llm.EventToolResult:
			// only the usage figure matters here
		}
	}
	return windows, nil
}

// commandUsage starts the turn from the palette.
func (m *Model) commandUsage() tea.Cmd {
	if m.usageProbing || m.usageAutoBusy {
		m.notice = "A usage turn is already running"
		return nil
	}
	m.usageProbing = true
	m.notice = "Asking Claude for the usage figure (one tiny Haiku turn)..."
	ws := m.ws
	return func() tea.Msg {
		w, err := runUsageProbe(context.Background())
		msg := usageProbeMsg{windows: stampUsage(w), err: err}
		if len(msg.windows) > 0 {
			msg.saved, msg.saveErr = saveUsage(ws, msg.windows)
		}
		return msg
	}
}

// handleUsageProbe keeps what the turn reported.
func (m *Model) handleUsageProbe(msg usageProbeMsg) {
	m.usageProbing = false
	for _, w := range msg.windows {
		m.recordUsage(w)
	}
	if msg.saved != nil {
		m.mergeUsage(msg.saved) // a newer figure an agent saved wins
	}
	switch {
	case msg.saveErr != nil:
		m.notice = "Could not save the usage figure: " + msg.saveErr.Error()
	case len(msg.windows) > 0:
		m.notice = "Claude usage updated"
	case msg.err != nil:
		m.notice = "Could not get the usage figure: " + msg.err.Error()
	default:
		m.notice = "Claude sent no usage figure this time"
	}
}
