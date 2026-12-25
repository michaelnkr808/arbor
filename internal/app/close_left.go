package app

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type closeLeftMsg struct {
	names map[string][]string
}

func closeWindowGone(token string) bool {
	word, _, ok := strings.Cut(token, "-")
	pid, err := strconv.Atoi(word)
	return ok && err == nil && pid > 1 && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

func (m *Model) closeLeftLook() tea.Cmd {
	if m.ws == nil {
		return nil
	}
	k, now := m.keeper(), m.oneNow()
	k.mu.Lock()
	due := k.leftAt.IsZero() || now.Sub(k.leftAt) >= closeCutEvery
	if due {
		k.leftAt = now
	}
	k.mu.Unlock()
	if !due {
		return nil
	}
	type open struct{ name, project, pane string }
	rows := map[string]open{}
	for _, r := range m.agents.RestartRows() {
		if !r.NodeRow && !r.Worker && r.Pane != "" {
			rows[workspace.CloseKey(r.ProjectID, agentSeriesName(r, m.askedNameOf(r)))] = open{common.CleanLine(r.Name, common.MaxTitleRunes), r.ProjectID, r.Pane}
		}
	}
	ws := m.ws
	return func() tea.Msg {
		journal, err := ws.CloseJournal()
		if err != nil {
			return nil
		}
		taken, err := ws.TakeCloseClaims(func(key string, c workspace.CloseClaim) bool {
			return rows[key].pane != "" && rows[key].pane == c.Pane && journal[key].Token != c.Token && closeWindowGone(c.Token)
		})
		if err != nil || len(taken) == 0 {
			return nil
		}
		names := map[string][]string{}
		for key := range taken {
			names[rows[key].project] = append(names[rows[key].project], rows[key].name)
		}
		return closeLeftMsg{names: names}
	}
}

func (m *Model) closeLeftTake(msg closeLeftMsg) {
	var texts []string
	for id, names := range msg.names {
		slices.Sort(names)
		project := m.nameOfProject(id)
		text := "Arbor was cut off during a close in " + common.CleanLine(project, 30) + "; not closed: " + strings.Join(names, ", ") + " (:close again)"
		_ = m.logEventIn(project, text)
		texts = append(texts, text)
	}
	slices.Sort(texts)
	m.AddNotice(strings.Join(texts, "; "))
}
