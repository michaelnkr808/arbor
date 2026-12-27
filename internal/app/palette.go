package app

import (
	"github.com/michaelnkr808/arbor/internal/programs"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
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
	// own is set on one of the person's own commands (owncmds.go): it is
	// listed after Arbor's own words and runs through runOwn.
	own *workspace.OwnCommand
	// prefixFrom, when set, means the word is found only by its first
	// prefixFrom letters or more: a word added after people learned the
	// short letters of the others takes none of those letters from them (nor
	// from a person's own command).
	prefixFrom int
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
	{name: "mcp", help: "open Settings on the MCP tab: Arbor's MCP servers (turn one off or on, choose where it goes, remove it) and Claude Code's own, read only (t takes one over)",
		run: func(m *Model, _ string) tea.Cmd {
			cmd := m.openOverlay(ovSettings)
			if m.one.overlay == ovSettings {
				m.keys.ShowMCP(m.settingsHost())
			}
			return cmd
		}},
	{name: "usage", args: "[refresh | pin NAME | unpin NAME]", help: "usage details, where p pins a program's usage to the top of the list (refresh asks Claude for a fresh figure; pin NAME and unpin NAME do it by the program's name)", run: func(m *Model, arg string) tea.Cmd {
		return m.usageCommand(arg)
	}},
	{name: "brief", help: "show this project's brief over the right side (e edits it)", run: openOverlayCmd(ovBrief)},
	{name: "team", args: "[refresh [NAME]]", help: "show who works in this project and what each is for: the file " + programs.With(programs.PlainStart) + " agents here are told about (e edits a line; refresh asks the model again)",
		run: func(m *Model, arg string) tea.Cmd { return m.teamCommand(arg) }},
	{name: "sweep", help: "empty tmux sessions Arbor does not close by itself (y closes them, n or Esc leaves them) and what the automatic sweep closed lately",
		run: func(m *Model, _ string) tea.Cmd {
			if m.openOverlay(ovSweep); m.one.overlay != ovSweep {
				return nil
			}
			return m.sweepOpen()
		}},
	{name: "autopilot", args: "[TIME] [GOAL] | off", help: "hand the selected agent (Claude Code, or a Codex or OpenCode agent Arbor started; else the project's lead) the work while you are away: it decides by itself and logs each decision, Arbor nudges it when it sits idle, and it stops at TIME (8am, 23:00), at its program's limit (the weekly usage hard stop; Codex's weekly plan limit; the OpenCode spending cap) or on :autopilot off; with one running it shows how it goes",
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
	{name: "worktrees", help: "list leftover worker worktrees of " + programs.With(programs.LeftoverWorktrees) + " (branch, changed files; read only)", listed: agentsOnly,
		run: func(m *Model, _ string) tea.Cmd { return m.agents.ToggleWorktrees() }},
	{name: "machines", help: "the other computers whose agents the list shows, and how each is doing", run: openOverlayCmd(ovMachines)},
	{name: "machine", args: "add NAME DEST [ARBOR-PATH] | remove NAME", help: "save another computer (DEST is what you would type after ssh) or remove one", run: func(m *Model, arg string) tea.Cmd { m.commandMachine(arg); return nil }},
	{name: "update", help: "ask GitHub for the newest Arbor now and offer it on Home, also one you skipped", run: func(m *Model, _ string) tea.Cmd { return m.updateCommand() }},
	{name: "quit", also: []string{"q"}, help: "quit Arbor", run: func(m *Model, _ string) tea.Cmd { _, cmd := m.quitOrAsk(); return cmd }},

	{name: "close", args: "[NAME | off]", help: "end a stretch of work on the agent under the cursor (or the agent named NAME, in any project): Arbor asks it to wrap up (types your /close command into " + programs.With(programs.OwnCloseCommand) + " when you have one, its own message otherwise), waits until it is done and idle, then stops it as :restart does and starts it as a new conversation (same name, identity and folder; the old conversation stays on disk; a lead is told to read its brief); on a project's heading every agent of that project, after one question, 3 at a time and the lead last; off cancels while it waits (on a project's close: starts no more)",
		run: func(m *Model, arg string) tea.Cmd { return m.closeAfterLook(arg) }},

	{name: "restart", args: "[NAME]", help: "restart every idle agent Arbor started (on a project's heading: that project's agents only; NAME: only the agent named NAME, in any project, one you started by hand too) so it picks up new settings of its program; each keeps its conversation (asks first)", run: func(m *Model, arg string) tea.Cmd {
		return m.restartCommand(strings.TrimSpace(arg))
	}},

	// Agents actions on the row under the cursor.
	{name: "adopt", views: agentsOnly, help: "add an Other agent's folder as a project (also the a key)", run: agentsActionCmd("adopt")},
	{name: "lead", views: agentsOnly, help: "make the agent under the cursor this project's lead (on the lead itself: asks y/n, then takes the lead off, the brief file stays): it keeps the project brief, and " + programs.With(programs.PlainStart) + " agents started from now on read it (a project has one lead: with another already, asks y/n to make the old one a specialist)", run: func(m *Model, _ string) tea.Cmd {
		undriven := m.cursorUndriven()
		m.notice = m.agents.SetProjectLead()
		m.leadUndriven = ""
		switch {
		case undriven != "" && m.notice == "":
			m.leadUndriven = undriven
		case undriven != "" && strings.Contains(m.notice, " is now the lead of "):
			m.notice += leadUndrivenNote
		}
		return nil
	}},
	{name: "specialist", views: agentsOnly, help: "mark the agent under the cursor a specialist of its project (on a specialist: take it back, and it stays under the lead): its row gets a ◇, it runs its own workers for its identity and reports to the lead (the project needs a lead first)", run: func(m *Model, _ string) tea.Cmd {
		m.notice = m.agents.SetProjectSpecialist()
		return nil
	}},
	// pipeline came after the others: it is found only from ":pip" on
	// (prefixFrom), and it sits after project, autopilot, specialist and
	// machines, so the short letters that found one of those still do.
	{name: "pipeline", also: []string{"status"}, help: "the Pipeline page (also :status): a diagram of each project's agents, you, the lead, every specialist and worker, with each piece of work riding the arrows between them and the steps, and what got done since you looked; j k move between boxes, Tab picks an agent along an arrow, the list's keys act on it, [ ] change project", prefixFrom: 3, run: openOverlayCmd(ovPipeline)},
	{name: "mute", views: agentsOnly, help: "mute or unmute the agent", run: agentsActionCmd("mute")},
	{name: "review", views: agentsOnly, help: "review a branch", was: map[string]string{ui.KeyAgents: "R"}, run: agentsActionCmd("review")},
	{name: "search", help: "the Search page: where a word or phrase was said in the conversations of Arbor's " + programs.With(programs.Search) + " agents, newest first; ↵ goes to the agent", prefixFrom: 3, run: openOverlayCmd(ovSearch)},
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
		rank  int // 0 a person's command typed in full, 1 a built-in, 2 a person's command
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
			if c.prefixFrom > 0 && (len(word) < c.prefixFrom || !strings.HasPrefix(name, word)) {
				continue
			}
			if s := fuzzyScore(word, name); s >= 0 && (best < 0 || s < best) {
				best = s
			}
		}
		if word == "" {
			best = 1
		}
		if best >= 0 {
			found = append(found, scored{c, 1, best, i})
		}
	}
	// The person's own commands (owncmds.go) come after every built-in that
	// matches, whatever the scores: a few letters run one of theirs only when
	// no built-in matches them, and then it is the top row they see. Their
	// name typed in full goes first (a built-in's name never is one of theirs:
	// those are left out when the file is read), so an own "rev" runs on
	// ":rev" though "review" starts with it.
	for i, c := range m.ownPaletteCmds() {
		if s := fuzzyScore(word, c.name); s >= 0 || word == "" {
			rank := 2
			if word == "" {
				s = 1
			} else if word == c.name {
				rank = 0
			}
			found = append(found, scored{c, rank, s, len(paletteCmds) + i})
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].rank != found[j].rank {
			return found[i].rank < found[j].rank
		}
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

const lineDroppedRow = "More text arrived than the line holds: Enter runs nothing; Ctrl+U empties the line"

// maxPaletteRows is how many matches the list above the line shows. The panels
// are words of the palette too, and the list of them must fit.
const maxPaletteRows = 9

// paletteRows is the faint list above the ":" line: the commands that fit what
// is typed so far, the best one first (Enter runs it). Once there is a space
// the word is settled and only its usage shows.
func (m *Model) paletteRows(text string) []string {
	if m.line.ask != nil || m.line.refused { // a command of the person's asks y/n (owncmds.go), or the notice says text was not added
		return nil
	}
	if m.line.dropped { // text did not fit: Enter runs nothing until Ctrl+U (cmdline.go)
		return []string{lineDroppedRow}
	}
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
		if help := fitHelp(c.help, m.width-2-ansi.StringWidth(name)-2); help != "" {
			name += "  " + help
		}
		rows = append(rows, name)
	}
	// The best match comes last so it sits next to the line it will run from.
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	if m.own.problem != "" { // what commands.json's last read refused, on top (owncmds.go)
		rows = append([]string{m.own.problem}, rows...)
	}
	return rows
}

func fitHelp(help string, room int) string {
	if ansi.StringWidth(help) <= room {
		return help
	}
	if room < 10 {
		return ""
	}
	var b strings.Builder
	depth := 0
	for _, r := range help {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	short := strings.Join(strings.Fields(b.String()), " ")
	cut := len(short)
	for _, sep := range []string{": ", "; "} {
		if i := strings.Index(short, sep); i > 0 && i < cut {
			cut = i
		}
	}
	short = strings.TrimSpace(short[:cut])
	if ansi.StringWidth(short) <= room {
		return short
	}
	words := strings.Fields(short)
	out := ""
	for _, w := range words {
		next := strings.TrimSpace(out + " " + w)
		if ansi.StringWidth(next)+1 > room {
			break
		}
		out = next
	}
	return out + "…"
}

func (m *Model) reviewEscSays() string {
	switch m.review.Phase {
	case review.Running:
		return "Esc cancels the review"
	case review.Picking, review.Shown:
		return "Esc closes the review first"
	}
	return "Esc closes the review first"
}

var reviewWords = map[string]bool{"quit": true}

// runPalette runs the best match for the typed word. The bool is false when
// nothing fits.
func (m *Model) runPalette(word, arg string) (tea.Cmd, bool) {
	matches := m.paletteMatches(word)
	if word == "" || len(matches) == 0 {
		return nil, false
	}
	if m.reviewHasKeys() && !reviewWords[matches[0].name] {
		m.notice = ":" + matches[0].name + " does not run while a review is open: " + m.reviewEscSays() + " (:quit works here)"
		return nil, true
	}
	if c := matches[0].own; c != nil { // one of the person's commands: its own checks (owncmds.go)
		return m.runOwn(*c, arg), true
	}
	onPage := m.pageOpen() // Home or a page: the list's cursor row is hidden (page.go)
	if m.one.overlay == ovPipeline && m.pipe.left != "" && homeRowWords[matches[0].name] && readsCursorRow(matches[0].name, arg) {
		m.pipelineLeftNotice()
		return nil, true
	}
	if hider, back := m.rowWordHider(matches[0].name, arg); hider != "" && homeRowWords[matches[0].name] {
		m.notice = hiddenRow(":"+matches[0].name, "agent", hider, back)
		return nil, true
	}
	// On another machine's row no word runs (remote_guard.go); on a page no
	// row is in sight and the words left act on none (the brief and team
	// name their project on Home's menu).
	if (!onPage || m.pipelineSelectionIsListRow()) && m.refuseOnRemoteWord(matches[0].name, arg) {
		return nil, true
	}
	if m.refuseOnUnknownClaude(":"+matches[0].name, arg) {
		return nil, true
	}
	if m.hold.elsewhere && !heldWords[matches[0].name] && !m.closeElsewhere(matches[0].name) { // the open project is held elsewhere (projectlock.go)
		m.heldRefuse(":" + matches[0].name)
		return nil, true
	}
	asked := m.listQuestionOpen()
	cmd := matches[0].run(m, arg)
	if onPage && !asked && m.listQuestionOpen() {
		m.closeOverlay()
	}
	return cmd, true
}

func (m *Model) listQuestionOpen() bool {
	return m.tv.ConfirmOpen() || m.tv.StopPending() || m.tv.RestorePending()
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
