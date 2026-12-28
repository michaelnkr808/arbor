package agentsview

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/mcprun"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file finds the running Claude agents that keep an old list of Arbor's
// MCP servers (docs/reference/mcp.md, "Agents with an old list").
//
// The idea in plain words: a Claude agent gets Arbor's servers when it
// starts, and keeps them until it is restarted. Every start records on the
// agent's tmux pane which list it got (a fingerprint, tmuxdesk.MCPOption).
// Each poll reads those records and works out what each agent would get if
// it were started now; an agent whose two differ is out of date. Its row gets
// a dim mark, the MCP tab names it and offers to restart it, and the status
// bar says so once when new ones appear. Arbor never restarts one by itself.
// An agent with no record (started before Arbor kept them, or a Codex agent,
// which never gets Arbor's servers) is never called out of date.

// mcpRecord is what a start recorded on the agent's pane about the MCP list
// it handed it (tmuxdesk.MCPOption).
type mcpRecord = tmuxdesk.MCPRecord

// mcpLook is what a poll worked out about the agents' MCP lists, by Claude
// session id: the project each one's servers are chosen for, and the
// fingerprint it would get if it were started now. Unknown is a list that
// could not be read: then nobody is out of date, and nobody counts as told
// or untold either (the agents named before it broke are not named again
// once it is mended).
type mcpLook struct {
	Project map[string]string
	Now     map[string]string
	Unknown bool
	// Recorded are the records of the agents Claude Code does not list
	// (Codex, OpenCode, Muse Code), by mcpPaneKey.
	Recorded map[string]mcpRecord
	// Tools is, by the same keys as the records (the Claude session id or
	// mcpPaneKey), "1" or "0" when the start recorded whether it handed the
	// agent Arbor's own tools.
	Tools map[string]string
	// Lists are the servers of each fingerprint the agents were handed, by
	// fingerprint; Runs the launcher's last word on each (fingerprint, name).
	Lists map[string]mcpListInfo
	Runs  map[[2]string]mcprun.Record
	// SignIn is what the sign-in notice saved, read by the poll.
	SignIn mcpview.SignIn
}

// mcpOldState is what this file keeps between polls.
type mcpOldState struct {
	look mcpLook
	// gen counts the looks worked out here between polls (RefreshMCPOld,
	// after a change on the MCP tab). A poll carries the count it started
	// with: one that started before such a look read the list before the
	// change, and its own answer is not taken over the newer one.
	gen int
	// told are the row keys of the out-of-date agents the status bar (or the
	// MCP tab) last named, so each new set is said once.
	told []string
	// said is what the status bar was last given about them (tellMCPOld), to
	// change or clear it only while it still shows.
	said string
	// signIn is the sign-in notice (mcp_signin.go).
	signIn mcpSignInState
}

// lookMCPNow works out, for every agent with a recorded list (tm.MCP), what
// it would be handed if started now. The project is the one its start was
// made for (recorded with the list), else the one of its folder: the same
// choice MCPHook makes for a start. It runs inside the poll command, and reads
// mcp.json and the projects once.
func lookMCPNow(ws *workspace.Workspace, sessions []claudecode.Session, tm tmuxResult) mcpLook {
	l := mcpLook{Project: map[string]string{}, Now: map[string]string{}}
	if ws == nil || (len(tm.MCP) == 0 && len(tm.PaneMCP) == 0) {
		return l
	}
	cwd := map[string]string{}
	for _, s := range sessions {
		cwd[s.ID] = s.Cwd
	}
	var dirs []string
	for id, rec := range tm.MCP {
		if rec.Project == "" && cwd[id] != "" {
			dirs = append(dirs, cwd[id])
		}
	}
	l.Recorded = map[string]mcpRecord{}
	l.Tools = map[string]string{}
	for id, v := range tm.MCPTools {
		l.Tools[id] = v
	}
	for name, p := range tm.PaneMCP {
		l.Recorded[mcpPaneKey(name)] = p.Rec
		if p.Tools != "" {
			l.Tools[mcpPaneKey(name)] = p.Tools
		}
		if p.Rec.Project == "" && p.Dir != "" {
			dirs = append(dirs, p.Dir)
		}
	}
	byDir := projectsOfDirs(ws, dirs)
	for id, rec := range tm.MCP {
		project := rec.Project
		if project == "" {
			project = byDir[cwd[id]]
		}
		l.Project[id] = project
	}
	for name, p := range tm.PaneMCP {
		project := p.Rec.Project
		if project == "" {
			project = byDir[p.Dir]
		}
		l.Project[mcpPaneKey(name)] = project
	}
	l.readStatus(ws, tm)
	return l.refresh(ws.ReadMCP())
}

// projectsOfDirs is projectForDir for several folders, with the projects read
// once: a folder in one of Arbor's worktrees belongs to that worktree's
// project, any other to the project it is in.
func projectsOfDirs(ws *workspace.Workspace, dirs []string) map[string]string {
	out := map[string]string{}
	if len(dirs) == 0 {
		return out
	}
	byID := projectsByID(ws)
	root := filepath.Join(ws.Home(), "worktrees")
	var rest []string
	for _, dir := range dirs {
		id, inWorktrees := worktreeProject(root, dir)
		switch {
		case inWorktrees && byID[id].ID != "":
			out[dir] = id
		case inWorktrees: // a worktree of a project that is gone: none
		case gitwork.InMadeRoot(dir):
			if p, ok, err := madeProject(ws, dir); ok && err == nil {
				out[dir] = p.ID
			}
		default:
			rest = append(rest, dir)
		}
	}
	if found, err := ws.ProjectsForDirs(rest); err == nil {
		for dir, p := range found {
			out[dir] = p.ID
		}
	}
	return out
}

// worktreeProject is the project id of a folder inside Arbor's worktrees
// folder (root), as projectForDir reads it.
func worktreeProject(root, dir string) (string, bool) {
	for _, r := range []string{root, realOr(root)} {
		for _, d := range []string{dir, realOr(dir)} {
			if rel, err := filepath.Rel(r, d); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
				id, _, _ := strings.Cut(rel, string(filepath.Separator))
				return id, true
			}
		}
	}
	return "", false
}

// refresh works out each agent's fingerprint now with this list. A list that
// can't be read gives "" for everyone: nobody is said to have an old list.
func (l mcpLook) refresh(cfg workspace.MCPConfig) mcpLook {
	now := map[string]string{}
	byProject := map[string]string{}
	for id, project := range l.Project {
		print, ok := byProject[project]
		if !ok {
			print = cfg.PrintFor(project)
			byProject[project] = print
		}
		if print != "" {
			now[id] = print
		}
	}
	l.Now, l.Unknown = now, cfg.Refused != ""
	return l
}

// mcpHanded reports whether this Arbor hands its MCP servers to the agents
// it starts (the screen does; arbor list and report only read).
func mcpHanded() bool { return tmuxdesk.MCPConfigFor != nil }

// mcpOutdated reports whether the Claude agent of session id runs with
// another list of Arbor's servers than it would get now. An agent with no
// record, or none worked out, is not.
func (m *State) mcpOutdated(id string) bool {
	rec, now := m.mcpRecordOf(id).Print, m.mcpOld.look.Now[id]
	return rec != "" && now != "" && rec != now
}

// mcpRecordOf is what the start of the agent with this key recorded: a
// Claude session id (the Claude Code records) or an mcpPaneKey.
func (m *State) mcpRecordOf(key string) mcpRecord {
	if rec, ok := m.agents.MCPPrints[key]; ok {
		return rec
	}
	return m.mcpOld.look.Recorded[key]
}

// mcpPaneKey is the key of an agent Claude Code does not list, by the name
// of its tmux session.
func mcpPaneKey(tmuxName string) string { return "tmux:" + tmuxName }

// mcpHandedKind reports whether Arbor hands its servers to this program in
// its own form (Codex, OpenCode, Muse Code) rather than through Claude's
// file.
func mcpHandedKind(k programs.Kind) bool { return k.IsCodex() || k.IsOpenCode() || k.IsMuse() }

// mcpAgentKey is the key the records of a row are kept under: its Claude
// session id, or for a Codex, OpenCode or Muse Code agent its mcpPaneKey. ""
// for a row that has none.
func mcpAgentKey(k programs.Kind, sessionID, tmuxName string) string {
	switch {
	case k.IsClaudeCode():
		return sessionID
	case mcpHandedKind(k) && tmuxName != "":
		return mcpPaneKey(tmuxName)
	}
	return ""
}

// mcpRowKey is mcpAgentKey for an Agents row.
func mcpRowKey(r Row) string {
	id := ""
	if r.Session != nil {
		id = r.Session.ID
	}
	return mcpAgentKey(programs.ByRuntime(r.Runtime), id, r.TmuxName)
}

// MCPOutOfDate reports whether the row is a running Claude agent of this
// computer that keeps an old list of Arbor's MCP servers: its row gets the
// dim mark (ui.OldMCPMark).
func (m *State) MCPOutOfDate(r Row) bool {
	if r.Remote != nil || r.Worker {
		return false
	}
	key := mcpRowKey(r)
	if programs.ByRuntime(r.Runtime).IsClaudeCode() && r.Session == nil {
		return false
	}
	return key != "" && m.mcpOutdated(key)
}

// MCPOldAgent is a running Claude agent that keeps an old list of Arbor's
// MCP servers: its row key (what :restart NAME acts on), name and project.
type MCPOldAgent struct {
	Key, Name, Project string
	// Label is the program's name when it is not Claude Code.
	Label string
}

// MCPOldAgents are the running Claude agents that keep an old list of
// Arbor's MCP servers, as the restart rows name them (crew workers, which
// live in their lead's process, and Codex agents are never among them).
func (m *State) MCPOldAgents() []MCPOldAgent {
	if len(m.agents.MCPPrints) == 0 && len(m.mcpOld.look.Recorded) == 0 {
		return nil
	}
	var out []MCPOldAgent
	for _, r := range m.RestartRows() {
		k := programs.ByRuntime(r.Runtime)
		if r.ListID == "" || r.Worker || r.NodeRow || !(k.IsClaudeCode() || mcpHandedKind(k)) {
			continue
		}
		key := mcpAgentKey(k, r.ListID, r.TmuxName)
		if key == "" || !m.mcpOutdated(key) {
			continue
		}
		a := MCPOldAgent{Key: r.Key, Name: r.Name, Project: r.Project}
		if !k.IsClaudeCode() {
			a.Label = k.Name
		}
		out = append(out, a)
	}
	return out
}

// RefreshMCPOld works out again, now, what each running agent would get if
// started now (the list just changed), and returns the agents that keep an
// old list. They count as told: the caller says it.
func (m *State) RefreshMCPOld() []MCPOldAgent {
	if ws := m.host.Workspace(); ws != nil && mcpHanded() && len(m.mcpOld.look.Project) > 0 {
		m.mcpOld.look = m.mcpOld.look.refresh(ws.ReadMCP())
		m.mcpOld.gen++ // a poll under way read the list before this
	}
	old := m.MCPOldAgents()
	if !m.mcpOld.look.Unknown {
		m.mcpOld.told = mcpOldKeys(old)
	}
	return old
}

// mcpOldKeys are the agents' row keys, sorted.
func mcpOldKeys(old []MCPOldAgent) []string {
	keys := make([]string, 0, len(old))
	for _, a := range old {
		keys = append(keys, a.Key)
	}
	slices.Sort(keys)
	return keys
}

// MCPOldWords says how many running agents keep an old list, and which:
// "2 running Claude agents keep the old list of MCP servers until they are
// restarted: a, b". "" for none.
func MCPOldWords(old []MCPOldAgent) string {
	if len(old) == 0 {
		return ""
	}
	names := make([]string, len(old))
	for i, a := range old {
		names[i] = common.CleanLine(a.Name, 30)
	}
	list := strings.Join(names, ", ")
	if len(names) > 6 {
		list = strings.Join(names[:6], ", ") + " and " + common.Plural(len(names)-6, "more")
	}
	kind := "Claude agent"
	for _, a := range old {
		if a.Label != "" {
			kind = "agent"
		}
	}
	if len(old) == 1 {
		return "1 running " + kind + " keeps the old list of MCP servers until it is restarted: " + list
	}
	return common.Plural(len(old), "running "+kind) + " keep the old list of MCP servers until they are restarted: " + list
}

// takeMCPLook takes a poll's look (what each agent would get now). A poll
// that started before a newer look was worked out here (gen) read the list
// before a change: its agents and projects are kept, and what they would get
// is worked out again from the list as it is now.
func (m *State) takeMCPLook(look mcpLook, gen int) {
	if gen != m.mcpOld.gen && mcpHanded() {
		if ws := m.host.Workspace(); ws != nil {
			look = look.refresh(ws.ReadMCP())
		}
	}
	m.mcpOld.look = look
}

// tellMCPOld says in the status bar, once, when agents newly keep an old
// list (the list was changed by arbor mcp, say). An agent that was named
// before is not said again; the MCP tab says its own changes itself. While
// the status bar still shows what it said, it follows the agents: fewer of
// them, it says so; none, it goes. While the list can't be read it says
// nothing and keeps what it told.
func (m *State) tellMCPOld() {
	defer m.tellMCPSignIn()
	if !mcpHanded() || m.mcpOld.look.Unknown {
		return
	}
	old := m.MCPOldAgents()
	keys := mcpOldKeys(old)
	news := false
	for _, k := range keys {
		if !slices.Contains(m.mcpOld.told, k) {
			news = true
		}
	}
	changed := !slices.Equal(keys, m.mcpOld.told)
	m.mcpOld.told = keys
	ours := m.mcpOld.said != "" && m.host.Notice() == m.mcpOld.said
	switch {
	case news || (changed && ours && len(old) > 0):
		m.mcpOld.said = mcpOldNotice(old)
		m.host.SetNotice(m.mcpOld.said)
	case changed && ours: // none left
		m.mcpOld.said = ""
		m.host.SetNotice("")
	}
}

// mcpOldNotice is the status bar's words about the agents with an old list.
func mcpOldNotice(old []MCPOldAgent) string {
	if len(old) == 1 {
		return MCPOldWords(old) + " (:mcp offers to restart it)"
	}
	return MCPOldWords(old) + " (:mcp offers to restart them)"
}
