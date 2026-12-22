package app

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	usageAutoEvery        = autopilot.FreshFor
	usageAutoCheckEvery   = time.Minute
	usageAutoBackoff      = 30 * time.Minute
	usageAutoSignedOutFor = 6 * time.Hour
	usageOldAfter         = time.Hour
)

type usageAutoMsg struct {
	saved   map[string]workspace.UsageFigure
	windows []llm.UsageWindow
	probed  bool
	err     error
}

var usageAuto = true

var usageClaudeOnPath = func() bool {
	_, err := exec.LookPath("claude")
	return err == nil
}

func usageStale(figures map[string]workspace.UsageFigure, now time.Time, needBoth bool) bool {
	if len(figures) == 0 {
		return true
	}
	for _, key := range []string{windowFiveHour, windowWeek} {
		f, ok := figures[key]
		if !ok {
			if needBoth {
				return true
			}
			continue
		}
		if !autopilot.FigureFresh(f, now) {
			return true
		}
	}
	return false
}

func (m *Model) usageNeedsBoth(now time.Time) bool {
	return m.usageAutoOK.IsZero() || now.Sub(m.usageAutoOK) >= usageAutoEvery
}

func usageBackoffFor(err error) time.Duration {
	if usageSignedOut(err) {
		return usageAutoSignedOutFor
	}
	return usageAutoBackoff
}

func (m *Model) usageFigures() map[string]workspace.UsageFigure {
	out := make(map[string]workspace.UsageFigure, len(m.usage))
	for key, w := range m.usage {
		out[key] = workspace.UsageFigure{Label: w.Label, Used: w.Used, ResetsAt: w.ResetsAt, SeenAt: w.SeenAt}
	}
	return out
}

func usageSignedOut(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, w := range []string{"not logged in", "/login", "not signed in", "sign in", "log in", "authentication"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func (m *Model) usageAutoCmd() tea.Cmd {
	if !usageAuto || m.usageAutoBusy || m.usageProbing || m.ws == nil || !m.keys.Settings.AutoUsage() {
		return nil
	}
	now := m.oneNow()
	needBoth := m.usageNeedsBoth(now)
	if now.Before(m.usageAutoNext) || !usageStale(m.usageFigures(), now, needBoth) {
		return nil
	}
	m.usageAutoNext = now.Add(usageAutoCheckEvery)
	if !usageClaudeOnPath() {
		return nil
	}
	m.usageAutoBusy = true
	ws := m.ws
	return func() tea.Msg {
		msg := usageAutoMsg{}
		if saved, err := ws.ClaudeUsage(); err == nil {
			msg.saved = saved
			if !usageStale(saved, now, needBoth) {
				return msg
			}
		}
		due, _, err := ws.ClaimUsageRefresh(now, usageAutoEvery)
		if err != nil || !due {
			return msg
		}
		msg.probed = true
		w, err := runUsageProbe(context.Background())
		msg.windows = stampUsage(w)
		msg.err = err
		if len(msg.windows) == 0 {
			_ = ws.BackOffUsageRefresh(now.Add(usageBackoffFor(err)))
		}
		if len(msg.windows) > 0 {
			saved, saveErr := saveUsage(ws, msg.windows)
			if saveErr == nil {
				msg.saved = saved
			}
		}
		return msg
	}
}

func (m *Model) handleUsageAuto(msg usageAutoMsg) {
	m.usageAutoBusy = false
	for _, w := range msg.windows {
		m.recordUsage(w)
	}
	if msg.saved != nil {
		m.mergeUsage(msg.saved)
	}
	now := m.oneNow()
	m.usageAutoNext = now.Add(usageAutoCheckEvery)
	if !msg.probed {
		return
	}
	if len(msg.windows) > 0 {
		m.usageAutoOK = now
		return
	}
	m.usageAutoNext = now.Add(usageBackoffFor(msg.err))
}

func usageAge(d time.Duration) string {
	switch {
	case d >= usageOldAfter:
		return "old"
	case d < time.Minute:
		return "just now"
	}
	return fmt.Sprintf("%d min ago", int(d.Minutes()))
}
