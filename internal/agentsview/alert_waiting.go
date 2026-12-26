package agentsview

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type seenWait struct {
	snap common.AgentSnap
	who  workspace.Alerted
}

func (m *State) alertWaiting(events []common.AgentEvent) {
	n := &m.notify
	if n.Notifier == nil || n.Now().Sub(n.StartedAt) < notifyQuiet {
		return
	}
	if n.alerted == nil {
		n.alerted = map[string]workspace.Alerted{}
		if kept, err := m.host.Workspace().Alerted(); err == nil {
			maps.Copy(n.alerted, kept)
		}
	}
	said := map[string]bool{}
	for _, ev := range events {
		if ev.Kind == common.EventNeedsYou {
			said[ev.Key] = true
		}
	}
	waits, over := m.waitsNow()
	before := n.waited
	n.waited = map[string]workspace.Alerted{}
	known := map[string]bool{}
	var fresh, ended []string
	for key, w := range waits {
		was, seen := before[key]
		for _, known := range []workspace.Alerted{was, n.alerted[key]} {
			if w.who.PID == 0 && known.Pane == w.who.Pane {
				w.who.PID = known.PID
				waits[key] = w
			}
		}
		n.waited[key] = w.who
		a, told := n.alerted[key]
		known[key] = told && a.Same(w.who)
		if known[key] && (a.PID > 0 || w.who.PID == 0) {
			continue
		}
		if known[key] || said[key] || seen && was.Same(w.who) {
			fresh = append(fresh, key)
		}
	}
	for _, key := range over {
		if _, told := n.alerted[key]; told {
			ended = append(ended, key)
		}
	}
	if len(fresh)+len(ended) == 0 {
		return
	}
	slices.Sort(fresh)
	elsewhere := map[string]bool{}
	err := m.host.Workspace().UpdateAlerted(n.Now(), func(kept map[string]workspace.Alerted) {
		for _, key := range ended {
			delete(kept, key)
		}
		for _, key := range fresh {
			a, told := kept[key]
			who := waits[key].who
			elsewhere[key] = told && a.Told(who)
			who.At = n.Now()
			kept[key] = who
		}
	})
	if errors.Is(err, workspace.ErrAlertedBusy) {
		return
	}
	for _, key := range ended {
		delete(n.alerted, key)
	}
	var late []common.AgentEvent
	for _, key := range fresh {
		w := waits[key]
		n.alerted[key] = w.who
		if !said[key] && !known[key] && !elsewhere[key] {
			late = append(late, common.AgentEvent{Kind: common.EventNeedsYou, Text: w.snap.Name + " needs you", Name: w.snap.Name, Tmux: w.snap.Tmux, Key: key})
		}
	}
	m.queueTogether(late)
}

func (m *State) queueTogether(late []common.AgentEvent) {
	n := &m.notify
	before := len(n.Pending)
	m.queue(late)
	told := n.Pending[before:]
	if len(told) < 2 {
		return
	}
	names := make([]string, len(told))
	for i, ev := range told {
		names[i] = ev.Name
	}
	list := strings.Join(names, ", ")
	if len(names) > 3 {
		list = strings.Join(names[:2], ", ") + " and " + strconv.Itoa(len(names)-2) + " more"
	}
	n.Pending = append(n.Pending[:before], common.AgentEvent{Kind: common.EventNeedsYou, Text: strconv.Itoa(len(names)) + " agents need you: " + list})
}

func (m *State) waitsNow() (waits map[string]seenWait, over []string) {
	waits = map[string]seenWait{}
	who := map[string]workspace.Alerted{}
	for _, p := range slices.Concat(m.agents.CodexPanes, m.agents.OpenCodePanes, m.agents.BasicPanes) {
		who[programs.ByRuntime(p.Runtime).RowKey(p.Name)] = workspace.Alerted{Began: p.Created.Unix(), Pane: p.PaneID, PID: p.proc}
	}
	all := maps.Clone(m.notify.CodexPrev)
	if all == nil {
		all = common.AgentSet{}
	}
	sessions, _ := m.agentsSeen()
	maps.Copy(all, sessions)
	for id, a := range all {
		key := rowKeyOf(id)
		switch a.State {
		case claudecode.StateNeedsYou:
			w := seenWait{snap: a}
			if a.Codex {
				w.who = who[key]
			}
			waits[key] = w
		case stateStarting, claudecode.StateUnknown:
		default:
			over = append(over, key)
		}
	}
	return waits, over
}
