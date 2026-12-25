package agentsview

import (
	"slices"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const codexUnknownOwn = "Arbor doesn't know which Codex conversation is this agent's, so it won't guess. "

func codexUnknownWhy(records []codexRecord, p CodexPane) string {
	if p.resumedByHand(records) {
		if p.resumed == "" {
			return codexUnknownOwn + "It was started with codex resume and Arbor could not read a conversation id on its command line; one started with codex resume ID can be told"
		}
		return codexUnknownOwn + "Its command line resumes " + p.resumed + ", but Codex keeps no such conversation in its folder, or another one began there since it started"
	}
	if slices.ContainsFunc(records, func(r codexRecord) bool { return r.reportAs != "" }) {
		return codexUnknownOwn + "It learns it once the agent finishes a turn"
	}
	return codexUnknownOwn + "This agent doesn't report its conversation to Arbor, and its folder doesn't say which one it is"
}

type codexRecord struct {
	reportAs, conv string
	reported       bool
	since          time.Time
	prev           []string
	pid            int
}

func (m *State) codexRecords() map[string][]codexRecord {
	out := map[string][]codexRecord{}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range p.Tree.State().Nodes {
			if n.Type != tree.NodeAgent || n.Process.TmuxSession == "" || n.EndedByYou || n.Status == tree.StatusKilled || n.Status == tree.StatusFolded || n.Paused || n.StoppedByRestart || !programs.ByRuntime(n.AgentRuntime).IsCodex() {
				continue
			}
			since, _ := time.Parse(time.RFC3339Nano, n.ResumeSince)
			out[n.Process.TmuxSession] = append(out[n.Process.TmuxSession], codexRecord{reportAs: n.ReportAs, conv: n.ResumeID, reported: n.ResumeReported, since: since, prev: n.PrevResumeIDs, pid: n.Process.TmuxPID})
		}
	}
	return out
}

func codexConversations(ws *workspace.Workspace, home string, records map[string][]codexRecord, panes []CodexPane) map[string]string {
	out := map[string]string{}
	for _, p := range panes {
		if id := codexOwnID(ws, home, records[p.Name], p); id != "" {
			out[p.Name] = id
		}
	}
	return out
}

func codexOwnID(ws *workspace.Workspace, home string, records []codexRecord, p CodexPane) string {
	if p.resumedByHand(records) {
		return p.resumedID(home)
	}
	found := ""
	for i, r := range slices.DeleteFunc(slices.Clone(records), func(r codexRecord) bool {
		return r.pid > 1 && p.PanePID > 1 && r.pid != p.PanePID
	}) {
		id := r.conversation(ws, home, p.Path)
		if i > 0 && id != found {
			return ""
		}
		found = id
	}
	return found
}

func (m *State) codexOwnThread(p CodexPane) (id, path string) {
	home, records := codexHome(m.host.UserHome()), m.codexRecords()
	if id = codexOwnID(m.host.Workspace(), home, records[p.Name], p); id != "" {
		return id, codexcli.ThreadFile(home, id, p.Path)
	}
	if p.resumes {
		return "", ""
	}
	for _, r := range records[p.Name] {
		if r.reportAs != "" || r.conv != "" {
			return "", ""
		}
	}
	for _, other := range m.agents.CodexPanes {
		if other.Name != p.Name && other.Path != "" && realDir(other.Path) == realDir(p.Path) {
			return "", ""
		}
	}
	only := codexOnlyThread(home, p.Path, p.conversationSince())
	for _, held := range records {
		for _, r := range held {
			if r.conv == only.ID {
				return "", ""
			}
		}
	}
	return only.ID, only.Path
}

func (r codexRecord) conversation(ws *workspace.Workspace, home, dir string) string {
	var reported []codexcli.Reported
	if ws != nil && r.reportAs != "" {
		for _, t := range ws.TurnReportsOf(r.reportAs) {
			if codexcli.ThreadIDShaped(t.Thread) {
				reported = append(reported, codexcli.Reported{ID: t.Thread, At: t.At})
			}
		}
		if id := codexcli.AgentConversation(home, dir, reported); id != "" {
			return id
		}
	}
	switch {
	case r.conv == "":
	case r.reported && codexcli.Kept(home, r.conv, dir):
		return r.conv
	case len(reported) == 0 && codexcli.StandingOf(home, r.conv, dir, r.since, r.prev...) == codexcli.Alone:
		return r.conv
	}
	return ""
}

func codexOnlyThread(home, dir string, since time.Time) codexcli.Thread {
	if in := codexThreadsIn(home, dir, since); len(in) == 1 {
		return in[0]
	}
	return codexcli.Thread{}
}

func codexThreadsIn(home, dir string, since time.Time) []codexcli.Thread {
	var threads, in []codexcli.Thread
	if since.IsZero() {
		threads = codexcli.Newest(home)
	} else {
		threads = codexcli.BeganKept(home, since.Truncate(time.Second))
	}
	for _, t := range threads {
		if t.ID != "" && t.AgentIn(dir) {
			in = append(in, t)
		}
	}
	return in
}
