package app

import (
	"context"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/notify"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (m *Model) EnableNotify(n *notify.Notifier) {
	m.agents.EnableNotify(n)
	m.remoteNotifier, m.remoteWatch, m.remoteCfg = n, notify.NewRemoteWatch(), workspace.DefaultNotifyConfig()
}

func remoteAgentsOf(st machines.Status) []notify.RemoteAgent {
	if st.Snap == nil {
		return nil
	}
	var out []notify.RemoteAgent
	for _, w := range st.Snap.Rows {
		if w.Heading || w.Header || w.Dim || !remoteRowNeedsYou(w) {
			continue
		}
		id := w.Ident
		if id == "" {
			id = w.ID
		}
		out = append(out, notify.RemoteAgent{ID: id, Name: common.CleanLine(w.Name, common.MaxTitleRunes), NeedsYou: true})
	}
	return out
}

func remoteRowNeedsYou(w machines.Row) bool {
	if w.Warn {
		return true
	}
	f := strings.Fields(w.State)
	return len(f) > 0 && f[0] == "needs"
}

func (m *Model) inboxOnRemote() bool {
	if !m.inboxShowing() {
		return false
	}
	it, ok := m.inbox.Selected(m.inboxItems())
	return ok && it.Kind == inboxview.KindNeeds && it.Machine != ""
}

func (m *Model) remoteNotifyCmd() tea.Cmd {
	read := m.remoteStatuses
	if read == nil && m.fleet != nil {
		read = m.fleet.Statuses
	}
	if m.remoteNotifier == nil || m.remoteWatch == nil || read == nil {
		return nil
	}
	keep := map[string]bool{}
	var events []notify.RemoteEvent
	for _, st := range read() {
		keep[st.Machine.Name] = true
		live := st.Phase == machines.Connected && st.Snap != nil
		events = append(events, m.remoteWatch.Observe(st.Machine.Name, live, remoteAgentsOf(st))...)
	}
	m.remoteWatch.Forget(keep)
	if len(events) == 0 {
		return nil
	}
	if cfg, err := m.ws.LoadNotify(); err == nil {
		m.remoteCfg = cfg
	}
	if !m.remoteCfg.Enabled {
		return nil
	}
	var cmds []tea.Cmd
	for _, ev := range events {
		if m.remoteCfg.IsMuted(ev.Name) {
			continue
		}
		n, text := m.remoteNotifier, ev.Text()
		cmds = append(cmds, func() tea.Msg {
			_ = n.Alert(context.Background(), "Arbor", text)
			return nil
		})
	}
	return tea.Batch(cmds...)
}

func (m *Model) inboxRemoteNeed(r agentsview.Row) inboxview.Item {
	ref := r.Remote
	var parts []string
	if why := strings.Trim(strings.TrimSpace(strings.TrimPrefix(r.State, "needs you")), " ()"); why != "" {
		parts = append(parts, why)
	}
	if last := inboxview.LastLine(ref.Last, 200); last != "" {
		parts = append(parts, last)
	}
	return inboxview.Item{
		Kind: inboxview.KindNeeds, ID: "agent:" + r.Key, RowKey: r.Key,
		Project: ref.Project, Title: r.Name, Machine: ref.Machine,
		Letter: m.agents.LabelOf(r.Key),
		Line:   strings.Join(parts, " · "), When: m.inbox.NeedsSince(r.Key),
	}
}
