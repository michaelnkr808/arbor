package app

import (
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the ":" command palette.
//
// The idea in plain words: Arbor used to give a single key to every action,
// about 75 of them, and nobody can keep that in their head. Only the keys a
// core flow uses stay single keys (c r b u P w W ? and Enter). Every other
// action is a word in the palette: press ":", type a few letters ("rev" finds
// "review"), and Enter runs the best match. The matches are listed above the
// line as you type. The old key for each action still says so in a notice
// ("x is now :review"), so nobody is left guessing.

// paletteCmd is one word of the palette.
type paletteCmd struct {
	name string
	also []string // other exact words that run it (":q" for quit)
	args string   // the argument, as the list shows it ("<name>"); "" for none
	help string
	// views the command works in; nil means every view.
	views []common.ViewKind
	// listed is where the "?" list shows it as a row of its own: in the views
	// it is specific to (views), plus these. nil adds nothing.
	listed []common.ViewKind
	// was is the single key (or keys, space separated) the command replaced,
	// per view name (ui.KeyTree and so on, ui.KeyAll for every view). It feeds
	// the "moved" notice.
	was map[string]string
	run func(m *Model, arg string) tea.Cmd
}

var agentsOnly = []common.ViewKind{common.ViewAgents}

// homeRowWords are the palette words that act on the agent under the list's
// cursor: typed on Home or a page, where that row is hidden, they are refused
// with the reason (the owner checks the row on the list first).
var homeRowWords = map[string]bool{"close": true, "autopilot": true, "adopt": true, "lead": true, "specialist": true, "mute": true, "review": true}

// paletteCmds is every palette word, in the order they are listed.
var paletteCmds = []paletteCmd{
	// The pages and panels: each opens over the window or the right side and Esc closes it.
	{name: "home", help: "Home, Arbor's menu: agents, inbox, projects, guide, settings, identities, usage (also ~)", listed: agentsOnly, run: openOverlayCmd(ovHome)},
	{name: "guide", help: "a short guide to Arbor, in plain words (also on Home)", listed: agentsOnly, run: func(m *Model, _ string) tea.Cmd { return m.openGuide(false) }},
	{name: "identities", help: "open the Identities page (who does which job)", run: openOverlayCmd(ovIdentities)},
	{name: "usage", args: "[refresh]", help: "usage details (refresh asks Claude for a fresh figure)", run: func(m *Model, arg string) tea.Cmd {
		if arg == "refresh" {
			return m.commandUsage()
		}
		return m.openOverlay(ovUsage)
	}},
	{name: "brief", help: "show this project's brief over the right side (e edits it)", run: openOverlayCmd(ovBrief)},
	{name: "team", args: "[refresh [NAME]]", help: "show who works in this project and what each agent is for, the file every agent here is told about (e edits a line; refresh asks the model again)",
		run: func(m *Model, arg string) tea.Cmd { return m.teamCommand(arg) }},
	{name: "sweep", help: "empty tmux sessions Arbor does not close by itself (y closes them, n or Esc leaves them) and what the automatic sweep closed lately",
		run: func(m *Model, _ string) tea.Cmd {
			if m.openOverlay(ovSweep); m.one.overlay != ovSweep {
				return nil
			}
			return m.sweepOpen()
		}},
	{name: "autopilot", args: "[TIME] [GOAL] | off", help: "hand the selected Claude agent (or the project's lead) the work while you are away: it decides by itself and logs each decision, Arbor nudges it when it sits idle, and it stops at TIME (8am, 23:00), at the weekly usage hard stop or on :autopilot off; with one running it shows how it goes",
		run: func(m *Model, arg string) tea.Cmd { return m.autopilotCommand(arg) }},
	{name: "project", args: "[NAME | add PATH]", help: "the Projects page: Enter goes to a project on the list, c starts an agent in it, a adds a folder, r renames, d removes (NAME goes straight to that project on the list; add PATH adds a folder as a project)",
		listed: agentsOnly,
		was:    map[string]string{ui.KeyAll: "o"},
		run: func(m *Model, arg string) tea.Cmd {
			if arg == "" {
				m.openSwitcher()
				return nil
			}
			m.commandProject(arg)
			return nil
		}},
	{name: "worktrees", help: "list leftover worker worktrees (branch, changed files; read only)", listed: agentsOnly,
		run: func(m *Model, _ string) tea.Cmd { return m.agents.ToggleWorktrees() }},
	{name: "machines", help: "the other computers whose agents the list shows, and how each is doing", run: openOverlayCmd(ovMachines)},
	{name: "machine", args: "add NAME DEST [ARBOR-PATH] | remove NAME", help: "save another computer (DEST is what you would type after ssh) or remove one", run: func(m *Model, arg string) tea.Cmd { m.commandMachine(arg); return nil }},
	{name: "quit", also: []string{"q"}, help: "quit Arbor", run: func(m *Model, _ string) tea.Cmd { _, cmd := m.quit(); return cmd }},

	{name: "close", args: "[NAME | off]", help: "end a stretch of work on the agent under the cursor (or the agent named NAME, in any project): Arbor types /close, waits until it is done and idle, then stops it as :restart does and starts it as a new conversation (same name, identity and folder; the old conversation stays on disk; a lead is told to read its brief); off cancels while it waits",
		run: func(m *Model, arg string) tea.Cmd { return m.closeCommand(arg) }},

	{name: "restart", args: "[NAME]", help: "restart every idle agent (or only the agent named NAME, in any project) so it picks up new Claude Code settings; each keeps its conversation (asks first)", run: func(m *Model, arg string) tea.Cmd {
		if arg = strings.TrimSpace(arg); arg != "" {
			key, why := m.agentNamed(arg, "restart")
			if why != "" {
				m.notice = why
				return nil
			}
			return m.tv.BeginRestartOne(key)
		}
		return m.tv.BeginRestartAll()
	}},

	// Agents actions on the row under the cursor.
	{name: "adopt", views: agentsOnly, help: "add an Other agent's folder as a project (also the a key)", run: agentsActionCmd("adopt")},
	{name: "lead", views: agentsOnly, help: "make the agent under the cursor this project's lead (on the lead itself: asks y/n, then takes the lead off, the brief file stays): it keeps the project brief, and agents started from now on read it (a project has one lead: with another already, asks y/n to make the old one a specialist)", run: func(m *Model, _ string) tea.Cmd {
		m.notice = m.agents.SetProjectLead()
		return nil
	}},
	{name: "specialist", views: agentsOnly, help: "mark the agent under the cursor a specialist of its project (on a specialist: take it back): it sits under the lead, runs its own workers for its craft and reports to the lead (the project needs a lead first)", run: func(m *Model, _ string) tea.Cmd {
		m.notice = m.agents.SetProjectSpecialist()
		return nil
	}},
	{name: "mute", views: agentsOnly, help: "mute or unmute the agent", run: agentsActionCmd("mute")},
	{name: "review", views: agentsOnly, help: "review a branch", was: map[string]string{ui.KeyAgents: "R"}, run: agentsActionCmd("review")},
}

func openOverlayCmd(ov oneOverlayKind) func(*Model, string) tea.Cmd {
	return func(m *Model, _ string) tea.Cmd { return m.openOverlay(ov) }
}

func agentsActionCmd(name string) func(*Model, string) tea.Cmd {
	return func(m *Model, _ string) tea.Cmd {
		cmd, _ := m.agents.RunAction(name)
		return cmd
	}
}

// applies reports whether the command works in this view.
func (c paletteCmd) applies(v common.ViewKind) bool {
	if len(c.views) == 0 {
		return true
	}
	for _, w := range c.views {
		if w == v {
			return true
		}
	}
	return false
}

// listedIn reports whether the "?" list shows the command as a row in a view:
// where it is specific to, or where it asks to be listed.
func (c paletteCmd) listedIn(v common.ViewKind) bool {
	for _, w := range c.listed {
		if w == v {
			return true
		}
	}
	return len(c.views) > 0
}

// viewKeyName is the key table's name for a view.
func viewKeyName(v common.ViewKind) string {
	switch v {
	case common.ViewAgents:
		return ui.KeyAgents
	case common.ViewSettings:
		return "settings"
	default:
		// no other view has a key table of its own
	}
	return ""
}

// fuzzyScore says how well a typed word matches a command name: 0 exact, 1
// prefix, 2 contains, 3 the letters in order ("rvw" for "review"), -1 no match.
func fuzzyScore(query, name string) int {
	switch {
	case query == name:
		return 0
	case strings.HasPrefix(name, query):
		return 1
	case strings.Contains(name, query):
		return 2
	}
	rest := []rune(query)
	for _, r := range name {
		if len(rest) > 0 && r == rest[0] {
			rest = rest[1:]
		}
	}
	if len(rest) == 0 {
		return 3
	}
	return -1
}

// paletteMatches are the commands that fit what is typed, best first, only
// those that work in this view.
func (m *Model) paletteMatches(word string) []paletteCmd {
	word = strings.ToLower(word)
	type scored struct {
		cmd   paletteCmd
		score int
		order int
	}
	var found []scored
	for i, c := range paletteCmds {
		if !c.applies(m.view) {
			continue
		}
		best := -1
		for _, name := range append([]string{c.name}, c.also...) {
			if s := fuzzyScore(word, name); s >= 0 && (best < 0 || s < best) {
				best = s
			}
		}
		if word == "" {
			best = 1
		}
		if best >= 0 {
			found = append(found, scored{c, best, i})
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].score != found[j].score {
			return found[i].score < found[j].score
		}
		return found[i].order < found[j].order
	})
	out := make([]paletteCmd, len(found))
	for i, f := range found {
		out[i] = f.cmd
	}
	return out
}

// maxPaletteRows is how many matches the list above the line shows. The panels
// are words of the palette too, and the list of them must fit.
const maxPaletteRows = 9

// paletteRows is the faint list above the ":" line: the commands that fit what
// is typed so far, the best one first (Enter runs it). Once there is a space
// the word is settled and only its usage shows.
func (m *Model) paletteRows(text string) []string {
	word, _, hasArg := strings.Cut(strings.TrimLeft(text, " "), " ")
	matches := m.paletteMatches(word)
	if hasArg && len(matches) > 1 {
		matches = matches[:1]
	}
	var rows []string
	for i, c := range matches {
		if i == maxPaletteRows {
			break
		}
		name := c.name
		if c.args != "" {
			name += " " + c.args
		}
		rows = append(rows, name+"  "+c.help)
	}
	// The best match comes last so it sits next to the line it will run from.
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows
}

// runPalette runs the best match for the typed word. The bool is false when
// nothing fits.
func (m *Model) runPalette(word, arg string) (tea.Cmd, bool) {
	matches := m.paletteMatches(word)
	if word == "" || len(matches) == 0 {
		return nil, false
	}
	onPage := m.pageOpen() // Home or a page: the list's cursor row is hidden (page.go)
	if onPage && homeRowWords[matches[0].name] {
		m.notice = ":" + matches[0].name + " works on the agent under the list's cursor, which this page hides: Esc goes back to the list; check the row there, then type it"
		return nil, true
	}
	// On another machine's row no word runs (remote_guard.go); on a page no
	// row is in sight and the words left act on none (the brief and team
	// name their project on Home's menu).
	if !onPage && m.refuseOnRemote(":"+matches[0].name) {
		return nil, true
	}
	if m.hold.elsewhere && !heldWords[matches[0].name] && !m.closeElsewhere(matches[0].name) { // the open project is held elsewhere (projectlock.go)
		m.heldRefuse(":" + matches[0].name)
		return nil, true
	}
	return matches[0].run(m, arg), true
}

// movedKeyNotice says where an action's old single key went. It returns true
// when the key was one of them, so nothing else tries it.
func (m *Model) movedKeyNotice(key string) bool {
	name := viewKeyName(m.view)
	for _, c := range paletteCmds {
		for view, was := range c.was {
			if view != ui.KeyAll && view != name || !c.applies(m.view) {
				continue
			}
			for _, k := range strings.Fields(was) {
				if k == key {
					m.notice = key + " is now :" + c.name + " (press : and type it)"
					return true
				}
			}
		}
	}
	return false
}
