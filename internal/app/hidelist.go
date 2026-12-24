package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const hideListKey = "f"

var hideListTmux = func(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "tmux", args...).Output()
	return string(out), err
}

var hideListOwnPane = func() string { return os.Getenv("TMUX_PANE") }

const hideListNothing = "Nothing is shown beside Arbor, so f has nothing to fill the window with: Enter on an agent shows it first"

func (m *Model) hideList() {
	pane := m.agents.ShownPaneID()
	if !m.agents.IsShown() || pane == "" {
		m.notice = hideListNothing
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	zoom, err := zoomShown(ctx, hideListOwnPane(), pane, m.agents.FocusBackKey())
	if err != nil {
		m.notice = "Couldn't fill the window with the agent: " + err.Error()
		return
	}
	m.agents.ShownPaneResized()
	m.notice = zoom
}

func zoomShown(ctx context.Context, own, pane, back string) (string, error) {
	if own == "" {
		return "", errors.New("arbor is not running inside tmux")
	}
	out, err := hideListTmux(ctx,
		"display-message", "-p", "-t", own, "#{window_id}", ";",
		"display-message", "-p", "-t", pane, "#{window_id}", ";",
		"show-options", "-gv", "prefix", ";",
		"list-keys", "-T", "prefix")
	if err != nil {
		return "", errors.New("tmux did not answer")
	}
	lines := strings.Split(out, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) == "" || strings.TrimSpace(lines[0]) != strings.TrimSpace(lines[1]) {
		return "", errors.New("the agent is not in Arbor's window")
	}
	said := "The agent fills the window; " + back + " brings the list back"
	if key := zoomBindingIn(lines[3:]); key != "" {
		if prefix := tmuxdesk.DisplayKey(lines[2]); prefix != "" {
			said += " (or " + prefix + " " + tmuxdesk.DisplayKey(key) + ")"
		}
	}
	if _, err := hideListTmux(ctx, "resize-pane", "-Z", "-t", pane, ";",
		"display-message", "-d", "8000", "-t", pane, strings.ReplaceAll(said, "#", "##")); err != nil {
		return "", errors.New("tmux would not zoom it")
	}
	return said, nil
}

func zoomBindingIn(lines []string) string {
	for _, line := range lines {
		f := strings.Fields(line)
		i := 1
		for i < len(f) && f[i] != "-T" {
			i++
		}
		if len(f) == i+5 && f[0] == "bind-key" && f[i+1] == "prefix" && f[i+3] == "resize-pane" && f[i+4] == "-Z" {
			return f[i+2]
		}
	}
	return ""
}
