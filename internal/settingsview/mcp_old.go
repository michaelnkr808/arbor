package settingsview

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the MCP tab's part about agents that keep an old list
// (docs/reference/mcp.md, "Agents with an old list").
//
// The idea in plain words: a Claude agent gets Arbor's servers when it
// starts and keeps them until it is restarted. After a change, the tab's
// first line says how many running agents keep the old list, and which, and
// R offers to restart them: a y/n that names the ones :restart's plan would
// restart now and the ones it leaves alone with why (working, waiting for
// you, ...), drawn before it takes a key, like the tab's other questions. y
// restarts only the ones it named for a restart; one that can't be restarted
// any more is dropped and named with its reason, and none is ever added.
// Arbor never restarts one by itself.

// MCPAgent is a running Claude agent that keeps an old list of Arbor's MCP
// servers: its row key on the agent list, its name and its project.
type MCPAgent struct {
	Key, Name, Project string
	// Label is the program's name when it is not Claude Code.
	Label string
}

func mcpOldKind(old []MCPAgent) string {
	for _, a := range old {
		if a.Label != "" {
			return "running agent"
		}
	}
	return "running Claude agent"
}

// MCPLeft is an agent a restart would leave alone, with the reason.
type MCPLeft struct{ Name, Why string }

// MCPAgentsHost is what the MCP tab asks the shell about running agents.
// The real shell answers it; a host that does not (a test's) has no agents
// with an old list.
type MCPAgentsHost interface {
	// MCPOldAgents are the running Claude agents that keep an old list of
	// Arbor's servers. fresh works out again, now, what each would get if
	// started now (the list just changed); else the last poll's answer.
	MCPOldAgents(fresh bool) []MCPAgent
	// MCPRestartPlan is what :restart would do now with the agents of these
	// row keys: the ones it restarts (Project unused), and the ones it leaves
	// alone with why. refuse is why no restart can start now at all (another
	// pane is open): then the tab asks nothing.
	MCPRestartPlan(keys []string) (restart []MCPAgent, left []MCPLeft, refuse string)
	// MCPRestart restarts exactly these agents now (the ones a question
	// named), with :restart's steps, and shows its pane when it started.
	// gone are the ones the tab dropped, with why: the run's last line names
	// them with the ones it can't restart any more.
	MCPRestart(restart []MCPAgent, gone []MCPLeft) tea.Cmd
}

// refreshMCPOld asks the shell for the agents that keep an old list. Their
// row comes and goes at the top of the tab, so the cursor is kept on its
// row: a key pressed next acts on the row the owner sees selected.
func (s *State) refreshMCPOld(h Host, fresh bool) {
	tab := &s.page.mcp
	keep, had := s.mcpRowKey(), len(tab.old) > 0
	tab.old = nil
	if a, ok := h.(MCPAgentsHost); ok {
		tab.old = a.MCPOldAgents(fresh)
	}
	if had != (len(tab.old) > 0) {
		s.mcpCursorTo(keep)
	}
}

// mcpOldNames are the agents' names, cleaned for one line.
func mcpOldNames(old []MCPAgent) []string {
	names := make([]string, len(old))
	for i, a := range old {
		names[i] = mcpview.Visible(common.CleanLine(a.Name, 30))
	}
	return names
}

// mcpOldWords says how many running agents keep the old list, and which,
// for the status bar after a change.
func mcpOldWords(old []MCPAgent) string {
	names := strings.Join(mcpOldNames(old), ", ")
	kind := mcpOldKind(old)
	if len(old) == 1 {
		return "1 " + kind + " keeps the old list until it is restarted: " + names + " (R on this tab restarts it)."
	}
	return plural(len(old), kind, kind+"s") + " keep the old list until they are restarted: " + names + " (R on this tab restarts them)."
}

// mcpOldRow is the tab's first row while some agents keep an old list.
func (s *State) mcpOldRow() (mcpRow, bool) {
	old := s.page.mcp.old
	if len(old) == 0 {
		return mcpRow{}, false
	}
	text := plural(len(old), "agent has", "agents have") + " an old list: " + strings.Join(mcpOldNames(old), ", ")
	return mcpRow{kind: mcpRowOld, row: ui.SettingsRow{Text: text, Head: "Running agents", Tag: "R restarts"}}, true
}

// mcpOldDetail is the right pane for that row.
func (s *State) mcpOldDetail() ui.SettingsDetail {
	old := s.page.mcp.old
	d := ui.SettingsDetail{
		Title: "Agents with an old list",
		Value: plural(len(old), mcpOldKind(old), mcpOldKind(old)+"s"),
		Explain: "These agents (Claude Code, Codex, OpenCode or Muse Code) were started with another list of Arbor's MCP servers than they would get now, and keep it until they are restarted. " +
			"A restart keeps each one's conversation. Arbor never restarts one by itself.",
		Keys: "R restarts them (a y/n names them first)",
	}
	for _, a := range old {
		line := "  " + mcpview.Visible(common.CleanLine(a.Name, 40))
		if a.Project != "" {
			line += " (" + mcpview.Visible(common.CleanLine(a.Project, 30)) + ")"
		}
		d.Extra = append(d.Extra, line)
	}
	return d
}

// mcpAskRestart is R: the y/n that names the agents that keep an old list,
// which of them a restart restarts now and which it leaves alone and why.
// When none can be restarted now, no question opens: the status bar says why.
func (s *State) mcpAskRestart(h Host) {
	tab := &s.page.mcp
	s.refreshMCPOld(h, false)
	a, ok := h.(MCPAgentsHost)
	if !ok || len(tab.old) == 0 {
		if why := h.Workspace().LoadMCP().Refused; why != "" {
			h.Notice("Arbor's list of MCP servers can't be read, so Arbor can't tell which agents keep an old list: " + mcpview.Visible(why))
			return
		}
		h.Notice("No running Claude agent keeps an old list of Arbor's MCP servers")
		return
	}
	keys := make([]string, len(tab.old))
	for i, ag := range tab.old {
		keys[i] = ag.Key
	}
	restart, left, refuse := a.MCPRestartPlan(keys)
	if refuse != "" {
		h.Notice(refuse)
		return
	}
	if len(restart) == 0 {
		h.Notice("None of them can be restarted now: " + mcpLeftWords(left))
		return
	}
	s.mcpOpenQuestion(mcpOpen{ask: askRestart, restart: restart, left: left})
}

// mcpLeftWords names the agents left alone, each with its reason.
func mcpLeftWords(left []MCPLeft) string {
	parts := make([]string, len(left))
	for i, l := range left {
		parts[i] = mcpview.Visible(common.CleanLine(l.Name, 30)) + ": " + mcpview.Visible(common.CleanLine(l.Why, 120))
	}
	return strings.Join(parts, "; ")
}

// mcpLeftLine names agents left alone the way a restart's last line does:
// "fixer (it no longer keeps an old list); busy (working right now)".
func mcpLeftLine(left []MCPLeft) string {
	parts := make([]string, len(left))
	for i, l := range left {
		parts[i] = mcpview.Visible(common.CleanLine(l.Name, 30)) + " (" + mcpview.Visible(common.CleanLine(l.Why, 120)) + ")"
	}
	return strings.Join(parts, "; ")
}

// mcpRestartParts are the restart question's title, body and question.
func (s *State) mcpRestartParts() (title string, body []string, question string) {
	o := s.page.mcp.open
	body = append(body, "These Claude agents run with an old list of Arbor's MCP servers. A restart gives each the list it would get now and keeps its conversation.")
	names := make([]string, len(o.restart))
	for i, a := range o.restart {
		names[i] = mcpview.Visible(common.CleanLine(a.Name, 30))
	}
	body = append(body, "Restarted now, one after another:")
	for _, n := range names {
		body = append(body, "  "+n)
	}
	if len(o.left) > 0 {
		body = append(body, "Left alone (they keep the old list):")
		for _, l := range o.left {
			body = append(body, "  "+mcpview.Visible(common.CleanLine(l.Name, 30))+": "+mcpview.Visible(common.CleanLine(l.Why, 120)))
		}
	}
	return "Agents with an old list", body, "Restart " + strings.Join(names, ", ") + "? y/n"
}

// mcpRestartYes is y to the restart question: it restarts only the agents
// the question named for a restart, with :restart's steps. One that no longer
// keeps an old list (restarted or ended meanwhile) is dropped, and the run's
// last line names it; an agent the question left alone is never added, even
// when it is free by now.
func (s *State) mcpRestartYes(h Host) tea.Cmd {
	tab := &s.page.mcp
	o := tab.open
	tab.mode, tab.open, tab.drawn = mcpBrowse, mcpOpen{}, false
	a, ok := h.(MCPAgentsHost)
	if !ok {
		h.Notice("Nothing was restarted")
		return nil
	}
	s.refreshMCPOld(h, false)
	still := map[string]bool{}
	for _, ag := range tab.old {
		still[ag.Key] = true
	}
	var restart []MCPAgent
	var gone []MCPLeft
	for _, ag := range o.restart {
		if still[ag.Key] {
			restart = append(restart, ag)
		} else {
			gone = append(gone, MCPLeft{Name: ag.Name, Why: "it no longer keeps an old list"})
		}
	}
	if len(restart) == 0 {
		h.Notice("Nothing was restarted: " + mcpLeftLine(gone))
		return nil
	}
	return a.MCPRestart(restart, gone)
}

// BeforeFrame runs once before each frame of the page is drawn: the MCP
// tab's row about agents with an old list comes and goes with the agent
// list's polls, so it is read here, once, and both sides of the frame (and
// the keys pressed until the next one) use the same rows.
func (s *State) BeforeFrame(h Host) {
	if s.page.tab == TabMCP {
		s.refreshMCPOld(h, false)
	}
}
