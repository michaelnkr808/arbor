package settingsview

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the Settings page. The idea in plain words: a short list of
// the choices that used to be hidden in settings.json, each changed with one
// or two keys and saved the moment you change it. The page has six tabs:
// Agents, Theme, Alerts, Autopilot, MCP and Advanced, each split into a few
// named sections. The left pane lists the current tab's rows under their
// section headings and the right pane explains the selected one. [ and ] (or
// Tab and Shift-Tab, or h and l with vim on) move between the tabs; { and }
// move between the sections.
//
// This file holds the page itself and the settings.json rows. Which row sits
// in which tab and section is in sections.go. The Identities page (the old
// Roles tab) is in roles.go, the notify.json rows of the Alerts tab in
// notify.go, the MCP tab in mcp.go and the program status lines in backends.go.
//
// Nothing here is saved by a "save" button. Every change goes through
// SaveSetting, which writes settings.json atomically and either says "Saved"
// or says why it could not. If the write fails, the old value stays, on screen
// and on disk.
//
// Open it with , on Home or enter on Home's "Settings" row. Esc or 1 (or h, with vim off) goes
// back to Home.

// Tab identifies one tab of the page.
type Tab int

// The tabs, left to right.
const (
	TabAgents Tab = iota
	TabTheme
	TabAlerts
	TabAutopilot
	TabMCP
	TabAdvanced
	TabCount // not a tab: how many the tab strip has
	// TabRoles is not in the strip: it is the Identities page, which has its
	// own overlay (onescreen_overlay.go) and shares this state for its keys.
	// [ and ] never reach it, and Settings never shows it.
	TabRoles
	tabSlots // not a tab: how many cursors are kept
)

// tabNames are the names drawn in the tab strip.
var tabNames = []string{"Agents", "Theme", "Alerts", "Autopilot", "MCP", "Advanced"}

// SettingRow identifies one settings.json row of the page.
type SettingRow int

// The rows. sections.go says which tab and section shows which.
const (
	RowProvider SettingRow = iota
	RowModel
	RowEffort
	RowVim
	RowPoll
	RowEditor
	RowLeadPrompt
	RowQuiet
	RowSummaryModel
	RowAgentModel
	RowAgentEffort
	RowPermissions
	RowContextWrap
	RowContextClose
	RowTheme
	RowSummaries
	RowHardStop
	RowNextAfterAnswer
	RowTeam
	RowSweep
	RowArborTools
	RowRetire
	RowLeadNudge
	RowCodexChecks
	RowCodexAuto
	RowCodexRead
	RowAccent
	RowChecker
	RowCheckerCommand
	RowCheckerEnv
	RowRules
	RowProgramMarks
	RowOpenCodeCap
	RowUsageAuto
	RowLeadWorkers
	RowMovingLights
	RowUpdates
	// rowBackendBase is not a row: the status lines of the Programs section,
	// one per program (see programIDs), are numbered from here.
	rowBackendBase SettingRow = 100
)

// accentChoices is the cycle of the Accent row. "theme" is the palette's own
// accent; the last stop, "custom…", is not a value: reaching it opens a text
// box for a #rrggbb colour (see cycleAccent).
var accentChoices = append(append([]string{accentTheme}, keys.AccentPresetNames...), accentCustom)

// The first and last stops of the Accent cycle.
const (
	accentTheme  = "theme"
	accentCustom = "custom…"
)

// BadAccentNotice is what a refused colour says.
const LowContrastNotice = "That colour is too close to the background to see; pick a lighter or darker one (Esc cancels)"

// BadAccentNotice is what a refused colour says.
const BadAccentNotice = "A colour is six hex digits, like #4a8fe0 or 4a8fe0 (Esc cancels)"

// EffortChoices is the cycle of the Effort row. The names are the values that
// the claude command accepts for --effort (checked against the real CLI):
// low, medium, high, xhigh and max. "" means "none": the setting is removed
// and Claude Code uses its own default.
var EffortChoices = append([]string{""}, keys.AgentEffortLevels...)

// pollChoices is the cycle of the Agents poll row, in seconds.
var pollChoices = []int{2, 3, 5, 10}

// quietChoices is the cycle of the Quiet row, in minutes. 0 turns the check off.
var quietChoices = []int{0, 10, 20, 30, 60}

// hardStopChoices is the cycle of the weekly hard stop row, in percent.
var hardStopChoices = []int{85, 90, 95, 100}

var openCodeCapChoices = []int{1, 2, 5, 10, 20}

// codexChecksChoices is the cycle of the Codex checks row, per day; 0 is off.
var codexChecksChoices = []int{0, 2, 4, 6, 10, 20}

// nextCodexChecks moves the Codex checks per day to the next choice and
// returns what Settings keeps: a negative number for off.
func nextCodexChecks(current int) int {
	for _, c := range codexChecksChoices {
		if c > current {
			return c
		}
	}
	return -1 // past the most: off
}

// retireChoices is the cycle of the retire row, in days; -1 is off.
var retireChoices = []int{1, 2, 3, 5, 7, 14, -1}

// contextChoices is the cycle of the two Context rows, in tokens.
var contextChoices = []int{100_000, 150_000, 200_000, 250_000, 300_000, 400_000}

// summaryModelChoices is the cycle of the Summary model row: Claude Code model
// names, and "off" to keep your own model.
// agentModelChoices is the cycle of the Agent model row; "default" passes no
// --model, so Claude Code's own setting applies.
//
// The last stop, "other…", is not a value: reaching it opens a text box for a
// full model name (see cycleAgentModel).
var agentModelChoices = append(slices.Clone(keys.ClaudeModels), keys.AgentModelDefault, otherModel)

// otherModel is the last stop of the Agent model cycle.
const otherModel = "other…"

// agentEffortChoices is the cycle of the Agent effort row: "" (shown as "none")
// passes no --effort flag, the rest are keys.AgentEffortLevels.
var agentEffortChoices = append([]string{""}, keys.AgentEffortLevels...)

var summaryModelChoices = []string{"haiku", "sonnet", keys.SummaryModelOff}

// settingsPage is the page's own state. It lives in State because the page
// only exists when there are settings to change.
type settingsPage struct {
	tab     Tab
	cursors [tabSlots]int   // the cursor of each tab (and of the Identities page), kept when you leave it
	editing bool            // true while a one-line setting is being typed
	input   textinput.Model // the text box, used while editing
	modelOf string
	// otherSkipped is true after Esc closed the Agent model row's "other..."
	// text box, so the next press goes past that stop to the first choice.
	otherSkipped bool
	// accentSkipped is the same for the Accent row's "custom…" box, kept
	// apart so Esc in one never changes the other row's cycle.
	accentSkipped bool

	roles rolesTab  // the Identities page (roles.go)
	notif notifyTab // the notify.json rows of the Alerts tab (notify.go)
	mcp   mcpTab    // the MCP tab (mcp.go)

	search settingsSearch // the search box (search.go)

	flat bool
}

// cursor is the selected row of the current tab.
func (p *settingsPage) cursor() *int { return &p.cursors[p.tab] }

// rows lists the settings.json rows of a tab made only of them (Agents, Theme,
// Autopilot, Advanced); the other tabs have none.
func (p *settingsPage) rows() []SettingRow { return tabSettingRows(p.tab) }

// row is the selected settings.json row. The bool is false when the selected
// row is not one (a notify.json, MCP or identity row).
func (p *settingsPage) row() (SettingRow, bool) {
	if p.tab == TabAlerts {
		if *p.cursor() == alertsQuietRow {
			return RowQuiet, true
		}
		return 0, false
	}
	rows := p.rows()
	if len(rows) == 0 {
		return 0, false
	}
	return rows[common.ClampTo(*p.cursor(), len(rows))], true
}

// ---- the rows ----

// label is the short name drawn in the left list.
func (r SettingRow) label() string {
	switch r {
	case RowProvider:
		return "Notes run on"
	case RowModel:
		return "Model"
	case RowEffort:
		return "Effort"
	case RowTheme:
		return "Colours"
	case RowAccent:
		return "Accent"
	case RowProgramMarks:
		return "Program marks"
	case RowMovingLights:
		return "Moving lights"
	case RowVim:
		return "Vim keys"
	case RowSummaries:
		return "Summaries"
	case RowNextAfterAnswer:
		return "Next after answer"
	case RowPoll:
		return "Refresh every"
	case RowQuiet:
		return "Quiet after"
	case RowContextWrap:
		return "Context: wrap up"
	case RowContextClose:
		return "Context: close"
	case RowSummaryModel:
		return "Summary model"
	case RowAgentModel:
		return "Claude model"
	case RowAgentEffort:
		return "Claude effort"
	case RowPermissions:
		return "Permissions"
	case RowEditor:
		return "Editor"
	case RowLeadPrompt:
		return "Lead prompt"
	case RowHardStop:
		return "Weekly usage cap"
	case RowOpenCodeCap:
		return "OpenCode spend"
	case RowUsageAuto:
		return "Refresh usage by itself"
	case RowTeam:
		return "Team file"
	case RowSweep:
		return "Tmux sweep"
	case RowUpdates:
		return "New versions"
	case RowArborTools:
		return "Arbor's tools"
	case RowRetire:
		return "Retire idle after"
	case RowLeadNudge:
		return "Nudge stale brief"
	case RowLeadWorkers:
		return "Workers without asking"
	case RowCodexChecks:
		return "Checks per day"
	case RowCodexAuto:
		return "Review autopilot PRs"
	case RowCodexRead:
		return "Read decisions logs"
	case RowChecker:
		return "Outside checker"
	case RowCheckerCommand:
		return "Command"
	case RowCheckerEnv:
		return "May read"
	case RowRules:
		return "Rules"
	default:
		// backend rows are named below
	}
	return common.BackendName(backendOfRow(r))
}

// Title is the full name drawn at the top of the right pane.
func (r SettingRow) Title() string {
	switch r {
	case RowProvider:
		return "Notes run on"
	case RowModel:
		return "Model for Arbor's own notes"
	case RowEffort:
		return "Effort for Arbor's own notes"
	case RowTheme:
		return "Colours"
	case RowAccent:
		return "Accent colour"
	case RowProgramMarks:
		return "Program marks"
	case RowMovingLights:
		return "Moving lights"
	case RowVim:
		return "Vim keys"
	case RowSummaries:
		return "Agent summaries"
	case RowNextAfterAnswer:
		return "After an answer, go to the next agent that needs you"
	case RowPoll:
		return "Refresh the agent list every"
	case RowQuiet:
		return "Quiet after"
	case RowContextWrap:
		return "Context: wrap up at"
	case RowContextClose:
		return "Context: close at"
	case RowSummaryModel:
		return "Summary model"
	case RowAgentModel:
		return "Claude model for new agents"
	case RowAgentEffort:
		return "Claude effort for new agents"
	case RowPermissions:
		return "New agent permissions"
	case RowEditor:
		return "Editor"
	case RowLeadPrompt:
		return "Lead prompt"
	case RowHardStop:
		return "Weekly usage cap"
	case RowOpenCodeCap:
		return "OpenCode spend per 24 hours"
	case RowUsageAuto:
		return "Refresh Claude usage by itself when the figure gets old"
	case RowTeam:
		return "Team file: tell agents who else is in the project"
	case RowSweep:
		return "Tmux sweep: close empty sessions of known agents by itself"
	case RowUpdates:
		return "New versions: look for a new Arbor once a day"
	case RowArborTools:
		return "Arbor's tools: hand agents Arbor's own MCP server"
	case RowRetire:
		return "Offer to retire idle specialists after"
	case RowLeadNudge:
		return "Nudge a lead whose brief is stale after"
	case RowLeadWorkers:
		return "Leads may start workers without asking"
	case RowCodexChecks:
		return "Outside checks per day"
	case RowCodexAuto:
		return "Review autopilot pull requests"
	case RowCodexRead:
		return "Read the leads' decisions logs"
	case RowChecker:
		return "Outside checker"
	case RowCheckerCommand:
		return "Custom checker command"
	case RowCheckerEnv:
		return "Custom checker may read"
	case RowRules:
		return "Rules for every agent"
	default:
		// backend rows are named below
	}
	return common.BackendName(backendOfRow(r))
}

func programMarksExplanation() string {
	if !ui.LogosCanShow() && ui.LogoNote() == "" {
		return "What each agent row shows for its program: symbols, one small sign in its own colour, or letters, one coloured letter, for a font that draws the signs badly. ? lists them."
	}
	s := "What each agent row shows for its program: logos (in kitty; inside tmux Arbor turns allow-passthrough on for its own pane), symbols, or letters. ? lists them."
	if note := ui.LogoNote(); note != "" {
		s += " " + note
	}
	return s
}

// explanation is the plain-words paragraph for the right pane.
func (r SettingRow) explanation() string {
	switch r {
	case RowProvider:
		return "Which subscription writes Arbor's own short notes (fold, finish and ship summaries, team lines): Claude Code or Codex. Neither takes a key; Arbor never bills an API account."
	case RowModel:
		return "The model for those notes on the chosen subscription. Empty uses its default."
	case RowEffort:
		return "How hard it thinks for those notes; none uses the program's default."
	case RowAccent:
		return "The highlight colour for the cursor bar, keys and focused borders. Pick a preset, or custom… for your own #rrggbb."
	case RowProgramMarks:
		return programMarksExplanation()
	case RowMovingLights:
		return "On: lights run along the Pipeline page's lines while agents work and pass things on, and \"needs you\" fades gently while something waits on you. Off: everything stays still. On by default."
	case RowTheme:
		return "Arbor's own colours, or terminal to take them from your terminal (and follow kitty's theme as you change it)."
	case RowVim:
		return "Adds vim's movement keys (gg, G, Ctrl-d and counts such as 9j) plus : for commands. The single keys work either way. On by default."
	case RowSummaries:
		return "Shown draws the dim lines under an agent (recap, handoff, last said); hidden keeps every agent to one line. s on the list does the same. " + programs.Without(programs.Recap) + " " + programs.Without(programs.LastMessage)
	case RowNextAfterAnswer:
		return "After a reply or numbered answer is sent, the cursor jumps to the next agent that needs you, as W does. Off by default."
	case RowPoll:
		return "How often Arbor checks which agents are running. Shorter feels livelier. 3 s by default."
	case RowQuiet:
		return "How long a working agent's screen may stay unchanged before its row says quiet. 20 min by default."
	case RowContextWrap:
		return "The context size where an agent's figure turns amber, a hint to wrap up. 150k by default."
	case RowContextClose:
		return "Where the figure turns orange, a hint to close the agent and start a fresh one. 250k by default."
	case RowSummaryModel:
		return "A smaller Claude model for those notes, so they cost less: haiku by default, or off to use your own. Codex keeps its own model."
	case RowAgentModel:
		return "The model a new Claude Code agent starts on from the c picker. default passes no --model, so Claude Code's own setting applies. An identity that names a model keeps it; other programs pick from their own models."
	case RowAgentEffort:
		return "How hard a new Claude Code agent thinks (--effort); none leaves it to Claude Code. An identity that names an effort keeps it."
	case RowPermissions:
		return "Whether new agents from the c picker start in their program's own permission mode, or skip its prompts. " + programs.OwnModes() + " Your own settings for a program can change that. Only choose skip in folders you trust; resuming or branching never turns it on."
	case RowEditor:
		return "The command that opens identity files and rules.md, such as code -w. Empty tries $VISUAL, $EDITOR, nvim, then vi."
	case RowHardStop:
		return "When weekly Claude usage reaches this, the autopilot wraps up and pauses its agent (w resumes it) and no new run starts. 90% by default."
	case RowOpenCodeCap:
		return "The most OpenCode agents under the autopilot may spend in a rolling 24 hours before they are paused. Free and local models count as $0. $2 by default."
	case RowUsageAuto:
		return "While Arbor is open, asks Claude for a fresh usage figure (one tiny Haiku turn) when the saved one is older than 15 minutes, at most once every 15 minutes across all Arbor windows. Needs claude installed and signed in. :usage refresh still works by hand. On by default."
	case RowTeam:
		return "Keeps one line per agent in each project's team file and tells the agents it starts where it is, so work goes to the right teammate. :team shows it. On by default. " + strings.TrimSpace(programs.Without(programs.PlainStart)+" "+programs.Without(programs.AgainOnResume))
	case RowSweep:
		return "Closes, by itself, the empty tmux sessions Arbor started for agents once they have been quiet for 10 minutes. It never touches a shell or a running program; :sweep does it by hand. On by default."
	case RowUpdates:
		return "Asks GitHub which Arbor release is newest and offers it on Home. It sends nothing about you, this computer or your projects. Off: Arbor looks only when you type :update. On by default."
	case RowArborTools:
		return "Gives " + programs.With(programs.ArborTools) + " agents Arbor starts the arbor MCP server, so each can see its teammates, message them and ask for a specialist or a worker. It can never stop or delete an agent, and starts one only for a worker request while leads may start workers without asking. On by default. " + programs.Without(programs.ArborTools)
	case RowRetire:
		return "A specialist idle this long shows in the inbox's flags, where p pauses it and w brings it back. 3 days by default."
	case RowLeadWorkers:
		return "Lets a lead or specialist start a worker on any program without your y: its request starts as soon as an Arbor window reads it. An OpenCode worker always waits for your y. " + programs.Without(programs.WorkersWithoutAsking) + " Off by default."
	case RowLeadNudge:
		return "If a lead keeps working while its brief stays unchanged this long, Arbor types one reminder into its idle input box, at most once a day. 2 days by default."
	case RowCodexChecks:
		return "The most outside checks per day, across every Arbor window, reset at midnight. Past it, reviews fall back to your Claude reviewer. 6 by default."
	case RowCodexAuto:
		return "Reviews each pull request an autopilot run opens, once per new commit, and posts the findings as one comment. Off on a new install."
	case RowChecker:
		return "Which AI gives second opinions: Codex (read-only, on your plan), a custom command, or off. Used by arbor check N, the review of autopilot pull requests and the decisions-log read. A missing checker never blocks anything."
	case RowCheckerCommand:
		return "The program the custom checker runs, with its arguments. It gets the prompt and diff on standard input, runs without a shell, and sees no secret-looking variables."
	case RowCheckerEnv:
		return "Secret-looking variables the custom checker may still see, such as GEMINI_API_KEY. None by default."
	case RowCodexRead:
		return "Once a day the checker reads each lead's autopilot decisions log and flags the decisions it questions in the inbox. On by default."
	case RowRules:
		return "Your rules.md in Arbor's home, put first in the prompt of the agents Arbor starts in a project. Claude Code agents get it at every start, restart and resume, but not a branch; Codex, OpenCode, Antigravity, Grok Build and Muse Code agents get it only along with a prompt Arbor hands them at the start, an identity's or the lines about their project, so one started with no prompt gets none. " + programs.Without(programs.PlainStart) + "↵ opens it in your editor; Arbor never writes it."
	case RowLeadPrompt:
		return "Your own rules for a project's lead, on " + programs.With(programs.LeadPrompt) + ". Claude Code and OpenCode leads get its text at every start; the others are told once to read the copy Arbor keeps in its home. A worker or specialist never gets it. " + programs.Without(programs.LeadPrompt) + "Arbor only reads the file."
	default:
		// other rows are explained below
	}
	return backendExplanation(backendOfRow(r))
}

// keysHint says which keys change the row.
func (r SettingRow) keysHint() string {
	switch r {
	case RowProvider:
		return "↵ or s switches"
	case RowEffort, RowVim, RowSummaries:
		return "␣ or ↵ changes it"
	case RowNextAfterAnswer, RowMovingLights:
		return "␣ or ↵ turns it on or off"
	case RowTheme:
		return "␣ or ↵ switches between Arbor and terminal"
	case RowProgramMarks:
		if ui.LogosCanShow() {
			return "␣ or ↵ switches between logos, symbols and letters"
		}
		return "␣ or ↵ switches between symbols and letters"
	case RowAccent:
		return "␣ or ↵ cycles theme, green, blue, purple, pink, red, teal, custom… (a #rrggbb colour)"
	case RowPoll:
		return "␣ or ↵ cycles 2, 3, 5, 10 seconds"
	case RowQuiet:
		return "␣ or ↵ cycles off, 10, 20, 30, 60 minutes"
	case RowContextWrap, RowContextClose:
		return "␣ or ↵ cycles 100k, 150k, 200k, 250k, 300k, 400k"
	case RowSummaryModel:
		return "␣ or ↵ cycles haiku, sonnet, off"
	case RowAgentModel:
		return "␣ or ↵ cycles sonnet, opus, fable, haiku, default, other… (a name)"
	case RowAgentEffort:
		return "␣ or ↵ cycles none, low, medium, high, xhigh, max"
	case RowPermissions:
		return "␣ or ↵ switches between own mode and skip"
	case RowHardStop:
		return "␣ or ↵ cycles 85, 90, 95, 100%"
	case RowOpenCodeCap:
		return "␣ or ↵ cycles $1, $2, $5, $10, $20"
	case RowTeam, RowSweep, RowUpdates, RowUsageAuto, RowArborTools, RowCodexAuto, RowCodexRead, RowLeadWorkers:
		return "␣ or ↵ turns it on or off"
	case RowCodexChecks:
		return "␣ or ↵ cycles off, 2, 4, 6, 10, 20"
	case RowChecker:
		return "␣ or ↵ cycles Codex, custom command, off"
	case RowCheckerCommand:
		return "↵ edits (empty clears it)"
	case RowCheckerEnv:
		return "↵ edits: names separated by spaces (empty is none)"
	case RowRetire, RowLeadNudge:
		return "␣ or ↵ cycles 1, 2, 3, 5, 7, 14 days, off"
	case RowRules:
		return "↵ opens rules.md in your editor"
	default:
		// other rows are handled below
	}
	if r.isBackendRow() {
		return "status only"
	}
	return "↵ edits (empty = the default)"
}

// SettingValue is the row's current value in words.
func (s *State) SettingValue(r SettingRow) string {
	st := s.Settings
	switch r {
	case RowProvider:
		return keys.DisplayName(st.Provider) // the name already says "your subscription"
	case RowModel:
		return st.Model(st.Provider)
	case RowEffort:
		return orWord(st.Effort(st.Provider), "none")
	case RowTheme:
		if st.UsesKittyTheme() {
			return keys.ThemeTerminal
		}
		return keys.ThemeArbor
	case RowAccent:
		if hex := st.AccentColour(); hex != "" && !slices.Contains(keys.AccentPresetNames, st.Accent) {
			return "custom " + hex
		}
		return orWord(st.Accent, accentTheme)
	case RowProgramMarks:
		if st.ProgramLetters() {
			return keys.ProgramMarksLetters
		}
		if st.ProgramLogos() && ui.LogosCanShow() {
			return keys.ProgramMarksLogos
		}
		return keys.ProgramMarksSymbols
	case RowMovingLights:
		if st.MovingLights() {
			return "on"
		}
		return "off"
	case RowVim:
		if st.Vim {
			return "on"
		}
		return "off"
	case RowSummaries:
		if st.HideSummaries {
			return "hidden"
		}
		return "shown"
	case RowNextAfterAnswer:
		if st.NextAfterAnswer {
			return "on"
		}
		return "off"
	case RowPoll:
		return strconv.Itoa(int(st.PollEvery().Seconds())) + " s"
	case RowQuiet:
		if st.QuietMinutes <= 0 {
			return "off"
		}
		return strconv.Itoa(st.QuietMinutes) + " min"
	case RowContextWrap:
		return tokens.Count(st.ContextWrapAt())
	case RowContextClose:
		return tokens.Count(st.ContextCloseAt())
	case RowSummaryModel:
		if st.SummaryModel == keys.SummaryModelOff {
			return "off (your own model)"
		}
		return orWord(st.SummaryModel, keys.DefaultSummaryModel)
	case RowAgentModel:
		return orWord(st.AgentModel, keys.DefaultAgentModel)
	case RowAgentEffort:
		return orWord(st.NewAgentEffort(), "none")
	case RowPermissions:
		if st.SkipByDefault() {
			return "skip"
		}
		return "each program's own mode"
	case RowEditor:
		return orWord(st.Editor, "(VISUAL, EDITOR, nvim, vi)")
	case RowLeadPrompt:
		return st.LeadPrompt()
	case RowHardStop:
		return strconv.Itoa(st.HardStop()) + "%"
	case RowOpenCodeCap:
		return "$" + strconv.Itoa(int(st.OpenCodeCap()))
	case RowUsageAuto:
		if st.AutoUsage() {
			return "on"
		}
		return "off"
	case RowTeam:
		if st.TeamFile() {
			return "on"
		}
		return "off"
	case RowSweep:
		if st.AutoSweep() {
			return "on"
		}
		return "off"
	case RowUpdates:
		if st.UpdateLook() {
			return "on"
		}
		return "off"
	case RowArborTools:
		if st.ArborTools() {
			return "on"
		}
		return "off"
	case RowRetire:
		if d := st.RetireIdleAfter(); d > 0 {
			return common.Plural(d, "day")
		}
		return "off"
	case RowCodexChecks:
		if n := st.CodexChecksPerDay(); n > 0 {
			return strconv.Itoa(n)
		}
		return "off"
	case RowCodexAuto:
		if st.CodexAutoReview() {
			if s.codexAbsentFor(st) {
				return "on (no Codex)"
			}
			return "on"
		}
		return "off"
	case RowCodexRead:
		if st.CodexRead() {
			return "on"
		}
		return "off"
	case RowChecker:
		return s.checkerWords(st)
	case RowCheckerCommand:
		return orWord(keys.JoinCommand(st.OutsideCommand), "(not set)")
	case RowCheckerEnv:
		return orWord(strings.Join(st.OutsideCheckerEnv, " "), "none")
	case RowLeadWorkers:
		if st.WorkersStartAlone() {
			return "on"
		}
		return "off"
	case RowLeadNudge:
		if d := st.LeadBriefStaleAfter(); d > 0 {
			return common.Plural(d, "day")
		}
		return "off"
	case RowRules:
		return s.rulesValue()
	default:
		// backend rows are handled below
	}
	_, long := s.BackendStatus(backendOfRow(r))
	return long
}

// settingShortValue is the value as shown in the narrow left list. The right
// pane has the long form.
func (s *State) settingShortValue(r SettingRow) string {
	st := s.Settings
	switch r {
	case RowProvider:
		return ShortName(st.Provider)
	case RowEditor:
		return orWord(st.Editor, "default")
	case RowLeadPrompt:
		return leadPromptShort(st.LeadPrompt())
	case RowRules:
		return s.rulesShortValue()
	case RowPermissions:
		if !st.SkipByDefault() {
			return "own mode"
		}
	default:
		// backend rows are handled below
	}
	if r.isBackendRow() {
		short, _ := s.BackendStatus(backendOfRow(r))
		return short
	}
	return s.SettingValue(r)
}

func leadPromptShort(path string) string {
	home, _ := os.UserHomeDir()
	if _, err := os.Stat(common.ExpandHome(path, home)); err != nil {
		return "no file (leads start without it)"
	}
	return path
}

// orWord returns text, or word when text is empty.
func orWord(text, word string) string {
	if text == "" {
		return word
	}
	return text
}

// ---- drawing ----

// List draws the left pane: the current tab's name and rows.
func (s *State) List(width, height int) string {
	page := &s.page
	if page.search.open {
		return s.searchList(width, height)
	}
	list := ui.SettingsList{Width: width, Height: height}
	if page.tab != TabRoles { // the Identities page has no tab heading: its groups have theirs
		list.Heading = "‹ " + tabNames[page.tab] + " ›"
	}
	if page.tab == TabMCP {
		return s.mcpList(list.Heading, width, height)
	}
	list.Rows = s.currentRows()
	if page.tab == TabRoles { // a heading that does not fit is said shorter, not cut
		for i := range list.Rows {
			if h := list.Rows[i].Head; h != "" && ansi.StringWidth(h)+2 > width {
				list.Rows[i].Head = strings.TrimSuffix(h, " (read-only)")
			}
			if row := list.Rows[i]; row.Tag != "" && !row.Bad && row.Indent+ansi.StringWidth(row.Text)+ansi.StringWidth(row.Tag)+2 == width {
				list.Rows[i].Indent--
			}
		}
	}
	list.Cursor = common.ClampTo(*page.cursor(), len(list.Rows))
	if len(list.Rows) == 0 {
		list.Cursor = -1
	}
	return ui.RenderSettingsList(list)
}

// currentRows are the rows of the current tab as drawn.
func (s *State) currentRows() []ui.SettingsRow {
	switch s.page.tab {
	case TabRoles:
		return s.RoleRows()
	case TabAlerts:
		return s.alertsRows()
	case TabMCP:
		return s.mcpRows()
	default:
		return s.settingRows()
	}
}

// settingRows are the rows of a settings.json tab as drawn.
func (s *State) settingRows() []ui.SettingsRow {
	var rows []ui.SettingsRow
	for _, sec := range tabSections(s.page.tab) {
		for i, r := range sec.rows {
			row := ui.SettingsRow{Text: r.label() + ": " + s.settingShortValue(r), Indent: s.rowIndent()}
			if i == 0 {
				row.Head = sec.name
			}
			if r.checkerChild() {
				row.Indent = s.rowIndent() + sectionIndent
				row.Dim = s.Settings.Checker() != keys.CheckerCustom
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// Detail draws the right pane for the selected row of the current tab.
func (s *State) Detail(h Host, width, height int) string {
	page := &s.page
	if page.search.open {
		return ui.RenderSettingsDetail(s.searchDetail(), width, height)
	}
	if page.tab == TabRoles {
		return s.identityDetail(h, width, height)
	}
	if page.tab == TabMCP && page.mcp.mode != mcpBrowse {
		return s.mcpOpenView(width, height) // the question stays on screen
	}
	var d ui.SettingsDetail
	switch page.tab {
	case TabAlerts:
		if at, ok := alertsNotifyIndex(*page.cursor()); ok {
			d = s.notifyDetail(at)
		} else {
			d = s.settingRowDetail()
		}
	case TabMCP:
		d = s.mcpDetail()
	default:
		d = s.settingRowDetail()
	}
	d.Tabs, d.Current = tabNames, int(page.tab)
	return ui.RenderSettingsDetail(d, width, height)
}

// settingRowDetail is the detail of the selected settings.json row.
func (s *State) settingRowDetail() ui.SettingsDetail {
	page := &s.page
	r, _ := page.row()
	d := ui.SettingsDetail{Title: r.Title(), Value: s.SettingValue(r), Explain: r.explanation(), Keys: r.keysHint()}
	switch r {
	case RowCodexChecks, RowCodexAuto, RowCodexRead:
		d.Explain += " The outside checker now: " + s.checkerWords(s.Settings) + "."
	default:
		// the other rows do not depend on the checker
	}
	if r == RowTheme && s.Settings.UsesKittyTheme() && ui.ThemeNote() != "" {
		d.Explain += "\n" + ui.ThemeNote()
	}
	if page.editing {
		d.Input = page.input.View()
	}
	return d
}

// ---- keys ----

// HandleKey handles a key on the Settings page. The bool is false when the
// key is not one of the page's, so the view keys (1 to 5, h, o, q) can have
// it. While a setting is being typed, or a Roles question is open, every key
// belongs to that.
func (s *State) HandleKey(h Host, msg tea.KeyMsg) (tea.Cmd, bool) {
	page := &s.page
	if s.PasteTail(msg) {
		h.Notice(PasteTailNotice)
		return nil, true
	}
	if page.search.open { // every key belongs to the box
		return s.handleSearchKey(h, msg), true
	}
	if page.editing {
		return s.handleSettingEdit(h, msg), true
	}
	if page.tab == TabRoles && page.roles.mode != RoleList {
		return s.handleRoleModeKey(h, msg), true
	}
	if page.tab == TabMCP && page.mcp.mode != mcpBrowse {
		return s.handleMCPModeKey(h, msg), true
	}
	switch msg.String() {
	case "esc":
		h.ShowView(common.ViewAgents)
	case "[", "shift+tab":
		s.MoveTab(h, -1)
	case "]", "tab":
		s.MoveTab(h, 1)
	case "j", "down":
		s.moveRow(1)
	case "k", "up":
		s.moveRow(-1)
	case "}":
		s.moveSection(1)
	case "{":
		s.moveSection(-1)
	case "s":
		s.ToggleProvider(h)
	case ",": // already here
	case "/":
		if page.tab == TabRoles { // the Identities page keeps what "/" did there
			return s.handleTabKey(h, msg)
		}
		s.openSearch(h)
	default:
		return s.handleTabKey(h, msg)
	}
	return nil, true
}

// handleTabKey gives a key to the current tab's own keys.
func (s *State) handleTabKey(h Host, msg tea.KeyMsg) (tea.Cmd, bool) {
	switch s.page.tab {
	case TabRoles:
		return s.handleRolesKey(h, msg)
	case TabAlerts:
		if at, ok := alertsNotifyIndex(*s.page.cursor()); ok {
			return nil, s.handleNotifyKey(h, msg, at)
		}
	case TabMCP:
		return nil, s.handleMCPKey(h, msg)
	default:
		// the settings.json tabs use the keys below
	}
	switch msg.String() {
	case "enter":
		r, _ := s.page.row()
		if r == RowRules {
			return s.openRules(h), true
		}
		s.changeSetting(h, r, true)
	case " ":
		r, _ := s.page.row()
		s.changeSetting(h, r, false)
	default:
		return nil, false
	}
	return nil, true
}

// CapturesKeys reports whether the page is typing or asking a question, so
// vim mode must leave every key alone.
func (s *State) CapturesKeys() bool {
	page := &s.page
	return page.editing || page.search.open || (page.tab == TabRoles && page.roles.mode != RoleList) ||
		(page.tab == TabMCP && page.mcp.mode != mcpBrowse)
}

func (s *State) QuestionOpen() bool {
	page := &s.page
	return (page.tab == TabRoles && (page.roles.mode == RoleDelete || page.roles.mode == RoleKind || page.roles.mode == RoleTurn)) || (page.tab == TabMCP && page.mcp.mode == mcpAsk)
}

func (s *State) TypesText() bool {
	page := &s.page
	return page.editing || page.search.open || (page.tab == TabRoles && (page.roles.mode == RoleName || page.roles.mode == RoleText)) ||
		(page.tab == TabMCP && page.mcp.mode == mcpAdd)
}

func (s *State) TypesKey(k tea.KeyMsg) bool {
	if !s.TypesText() {
		return false
	}
	if s.MCPAddOpen() && !s.page.search.open && !s.page.editing {
		return s.mcpAddTypes(k)
	}
	return ui.EditsLine(k)
}

// OnRolesTab reports whether the Identities page is showing. There n is "new identity",
// so vim mode leaves it alone.
func (s *State) OnRolesTab() bool { return s.page.tab == TabRoles }

// RowLabel is the text "/" searches in the current tab's rows.
func (s *State) RowLabel(i int) string {
	rows := s.currentRows()
	if i < 0 || i >= len(rows) {
		return ""
	}
	return rows[i].Text
}

// MoveTab switches to the next or previous tab, wrapping round. A half-typed
// vim command does not survive the switch.
func (s *State) MoveTab(h Host, delta int) {
	page := &s.page
	if page.tab == TabRoles {
		return // the Identities page has no tabs
	}
	page.mcp.mode = mcpBrowse // a pick or a question does not survive leaving the tab
	page.tab = Tab((int(page.tab) + delta + int(TabCount)) % int(TabCount))
	h.ResetMotion()
	if page.tab == TabAgents {
		s.refreshRules()
	}
	if page.tab == TabMCP {
		s.reloadMCPTab(h)
	}
}

// ShowIdentities switches to the Identities page (Home's row and
// ":identities" open it).
func (s *State) ShowIdentities(h Host) {
	s.page.tab = TabRoles
	h.ResetMotion()
	s.reloadRoles(h, s.SelectedRole().file()) // a prompt edited elsewhere shows now
}

// ShowSettings puts the page back on a tab of the strip when it was showing
// the Identities page, so Settings never opens on it.
func (s *State) ShowSettings(h Host) {
	s.refreshRules()
	if s.page.tab == TabRoles {
		s.page.tab = TabAgents
		h.ResetMotion()
	}
}

// moveRow is j and k on the current tab, stopping at the ends.
func (s *State) moveRow(delta int) {
	page := &s.page
	*page.cursor() = common.ClampTo(*page.cursor()+delta, s.RowCount())
}

// RowCount is how many rows the current tab has.
func (s *State) RowCount() int {
	switch s.page.tab {
	case TabRoles:
		return s.roleCount()
	case TabAlerts:
		return s.alertsCount()
	case TabMCP:
		return s.mcpCount()
	default:
		// the settings.json tabs count their rows below
	}
	return len(s.page.rows())
}

// Cursor is the selected row of the current tab, as a pointer so the vim
// motions can move it.
func (s *State) Cursor() *int { return s.page.cursor() }

// changeSetting is enter (viaEnter) or space on a row. Enter starts typing in
// the text rows and switches the provider; both keys change the rows that
// cycle through a few choices.
func (s *State) changeSetting(h Host, r SettingRow, viaEnter bool) {
	seen := s.Settings
	switch r {
	case RowProvider:
		if viaEnter {
			s.ToggleProvider(h)
		} else {
			h.Notice("Press enter or s to switch where the notes run")
		}
	case RowEffort:
		s.cycleEffort(h)
	case RowTheme:
		s.SaveSetting(h, "Theme", func(st *keys.Settings) {
			if seen.UsesKittyTheme() {
				st.Theme = keys.ThemeArbor
			} else {
				st.Theme = keys.ThemeKitty // saved as before; shown as "terminal"
			}
		})
	case RowAccent:
		s.cycleAccent(h)
	case RowProgramMarks:
		s.SaveSetting(h, "Program marks", func(st *keys.Settings) {
			switch ready := ui.LogosCanShow(); {
			case seen.ProgramLetters() && ready:
				st.ProgramMarks = keys.ProgramMarksLogos
			case seen.ProgramLetters():
				st.ProgramMarks = keys.ProgramMarksSymbols
			case seen.ProgramLogos() && ready:
				st.ProgramMarks = keys.ProgramMarksSymbols
			default:
				st.ProgramMarks = keys.ProgramMarksLetters
			}
		})
	case RowVim:
		s.SaveSetting(h, "Vim keys", func(st *keys.Settings) { st.Vim = !seen.Vim })
	case RowSummaries:
		s.SaveSetting(h, "Summaries", func(st *keys.Settings) { st.HideSummaries = !seen.HideSummaries })
	case RowMovingLights:
		s.SaveSetting(h, "Moving lights", func(st *keys.Settings) { st.StillLights = !seen.StillLights })
	case RowNextAfterAnswer:
		s.SaveSetting(h, "Next after answer", func(st *keys.Settings) { st.NextAfterAnswer = !seen.NextAfterAnswer })
	case RowPoll:
		s.cyclePoll(h)
	case RowQuiet:
		s.cycleQuiet(h)
	case RowContextWrap:
		s.SaveSetting(h, "Context: wrap up", func(st *keys.Settings) { st.ContextWrap = nextChoice(contextChoices, seen.ContextWrapAt()) })
	case RowContextClose:
		s.SaveSetting(h, "Context: close", func(st *keys.Settings) { st.ContextClose = nextChoice(contextChoices, seen.ContextCloseAt()) })
	case RowSummaryModel:
		s.cycleSummaryModel(h)
	case RowAgentModel:
		s.cycleAgentModel(h)
	case RowAgentEffort:
		s.cycleAgentEffort(h)
	case RowHardStop:
		s.SaveSetting(h, "Weekly usage cap", func(st *keys.Settings) { st.HardCeiling = nextChoice(hardStopChoices, seen.HardStop()) })
	case RowOpenCodeCap:
		s.SaveSetting(h, "OpenCode spend", func(st *keys.Settings) {
			st.OpenCodeCapDollars = nextChoice(openCodeCapChoices, int(seen.OpenCodeCap()))
		})
	case RowUsageAuto:
		s.SaveSetting(h, "Refresh usage by itself", func(st *keys.Settings) { st.UsageAutoOff = !seen.UsageAutoOff })
	case RowTeam:
		s.SaveSetting(h, "Team file", func(st *keys.Settings) { st.TeamOff = !seen.TeamOff })
	case RowSweep:
		s.SaveSetting(h, "Tmux sweep", func(st *keys.Settings) { st.SweepOff = !seen.SweepOff })
	case RowUpdates:
		s.SaveSetting(h, "New versions", func(st *keys.Settings) { st.UpdateLookOff = !seen.UpdateLookOff })
	case RowArborTools:
		s.SaveSetting(h, "Arbor's tools", func(st *keys.Settings) { st.ArborToolsOff = !seen.ArborToolsOff })
	case RowRetire:
		s.SaveSetting(h, "Retire idle after", func(st *keys.Settings) { st.RetireIdleDays = nextRetire(seen.RetireIdleAfter()) })
	case RowCodexChecks:
		s.SaveSetting(h, "Checks per day", func(st *keys.Settings) { st.CodexChecks = nextCodexChecks(seen.CodexChecksPerDay()) })
	case RowCodexAuto:
		s.SaveSetting(h, "Review autopilot PRs", func(st *keys.Settings) { st.CodexAutoReviewOff = !seen.CodexAutoReviewOff })
	case RowCodexRead:
		s.SaveSetting(h, "Read decisions logs", func(st *keys.Settings) { st.CodexReadOff = !seen.CodexReadOff })
	case RowChecker:
		s.cycleChecker(h)
	case RowLeadWorkers:
		s.SaveSetting(h, "Workers without asking", func(st *keys.Settings) { st.LeadsStartWorkers = !seen.LeadsStartWorkers })
	case RowLeadNudge:
		s.SaveSetting(h, "Nudge stale brief", func(st *keys.Settings) { st.LeadBriefStaleDays = nextRetire(seen.LeadBriefStaleAfter()) })
	case RowPermissions:
		s.SaveSetting(h, "Permissions", func(st *keys.Settings) {
			if seen.SkipByDefault() {
				st.DefaultPermissions = ""
			} else {
				st.DefaultPermissions = keys.PermissionsSkip
			}
		})
	case RowRules:
		h.Notice("Press enter to open rules.md in your editor")
	default: // the text rows
		if r.isBackendRow() {
			h.Notice("Status only: a program's line has nothing to change")
			return
		}
		if viaEnter {
			s.beginSettingEdit(h, r)
		} else {
			h.Notice("Press enter to edit this one")
		}
	}
}

// cycleEffort moves the selected provider's effort to the next choice.
func (s *State) cycleEffort(h Host) {
	provider := s.Settings.Provider
	// slices.Index is -1 for a value that is not in the list, so the cycle
	// then starts at the first choice.
	next := EffortChoices[(slices.Index(EffortChoices, s.Settings.Effort(provider))+1)%len(EffortChoices)]
	s.saveForProvider(h, "Effort", provider, func(st *keys.Settings) {
		if next == "" {
			delete(st.Efforts, provider)
		} else {
			st.Efforts[provider] = next
		}
	})
}

// cyclePoll moves the poll interval to the next choice. A value from a
// hand-edited file that is not one of the choices moves to the next larger one.
func (s *State) cyclePoll(h Host) {
	current := int(s.Settings.PollEvery().Seconds())
	next := pollChoices[0] // wraps round after the largest
	for _, c := range pollChoices {
		if c > current {
			next = c
			break
		}
	}
	s.SaveSetting(h, "Refresh every", func(st *keys.Settings) { st.PollSeconds = next })
}

// cycleQuiet moves the quiet threshold to the next choice. A value from a
// hand-edited file that is not one of the choices moves to the next larger one.
func (s *State) cycleQuiet(h Host) {
	current := max(s.Settings.QuietMinutes, 0)
	next := quietChoices[0] // wraps round after the largest
	for _, c := range quietChoices {
		if c > current {
			next = c
			break
		}
	}
	s.SaveSetting(h, "Quiet after", func(st *keys.Settings) { st.QuietMinutes = next })
}

// nextChoice is the next larger choice than current, wrapping to the first
// after the largest (a value that is not a choice moves to the next larger).
func nextChoice(choices []int, current int) int {
	for _, c := range choices {
		if c > current {
			return c
		}
	}
	return choices[0]
}

// nextRetire is the retire row's next value after current days (0 is off).
func nextRetire(current int) int {
	if current <= 0 {
		return retireChoices[0]
	}
	for _, c := range retireChoices {
		if c > current {
			return c
		}
	}
	return -1 // past the longest: off
}

// cycleSummaryModel moves the summary model to the next choice. A value that
// is not one of the choices (a hand-edited file) moves to the first.
func (s *State) cycleSummaryModel(h Host) {
	current := s.Settings.SummaryModel
	if current == "" {
		current = keys.DefaultSummaryModel
	}
	next := summaryModelChoices[(slices.Index(summaryModelChoices, current)+1)%len(summaryModelChoices)]
	s.SaveSetting(h, "Summary model", func(st *keys.Settings) { st.SummaryModel = next })
}

// cycleAgentModel moves the new-agent model to the next choice. A name typed
// in earlier (not one of the choices) moves to the first. The last stop,
// "other…", opens a text box for a full model name instead of saving; if that
// box is closed with Esc, the next press goes past the stop to the first choice.
func (s *State) cycleAgentModel(h Host) {
	current := s.Settings.AgentModel
	if current == "" {
		current = keys.DefaultAgentModel
	}
	// slices.Index is -1 for a name that is not in the list, so the cycle then
	// starts at the first choice.
	next := agentModelChoices[(slices.Index(agentModelChoices, current)+1)%len(agentModelChoices)]
	if next == otherModel {
		if !s.page.otherSkipped {
			s.beginSettingEdit(h, RowAgentModel)
			return
		}
		next = agentModelChoices[0]
	}
	if s.SaveSetting(h, "Claude model", func(st *keys.Settings) { st.AgentModel = next }) {
		s.page.otherSkipped = false
	}
}

// cycleAccent moves the accent to the next choice. The last stop, "custom…",
// opens a text box for a #rrggbb colour instead of saving; if that box is
// closed with Esc, the next press goes past the stop to "theme".
func (s *State) cycleAccent(h Host) {
	st := s.Settings
	current := accentTheme
	switch {
	case slices.Contains(keys.AccentPresetNames, st.Accent):
		current = st.Accent
	case st.AccentColour() != "":
		current = accentCustom // a colour typed in earlier
	}
	next := accentChoices[(slices.Index(accentChoices, current)+1)%len(accentChoices)]
	if next == accentCustom {
		if !s.page.accentSkipped {
			s.beginSettingEdit(h, RowAccent)
			return
		}
		next = accentTheme
	}
	if s.SaveSetting(h, "Accent", func(st *keys.Settings) {
		if next == accentTheme {
			st.Accent = ""
		} else {
			st.Accent = next
		}
	}) {
		s.page.accentSkipped = false
	}
}

// saveAccent saves a #rrggbb colour typed into the Accent row. It returns
// false (and says why) for anything else, so the box stays open for a fix.
func (s *State) saveAccent(h Host, text string) bool {
	text, ok := keys.NormalizeAccentHex(text)
	if !ok {
		h.Notice(BadAccentNotice)
		return false
	}
	if !ui.AccentVisible(text) {
		h.Notice(LowContrastNotice)
		return false
	}
	if !s.SaveSetting(h, "Accent", func(st *keys.Settings) { st.Accent = strings.ToLower(text) }) {
		return false
	}
	s.page.accentSkipped = false
	return true
}

// cycleAgentEffort moves the new-agent effort to the next choice.
func (s *State) cycleAgentEffort(h Host) {
	next := agentEffortChoices[(slices.Index(agentEffortChoices, s.Settings.NewAgentEffort())+1)%len(agentEffortChoices)]
	s.SaveSetting(h, "Claude effort", func(st *keys.Settings) { st.AgentEffort = next })
}

// saveAgentModel saves a full model name typed into the Agent model row. It
// returns false (and says why) for an empty name or one with spaces or other
// characters a shell would read, so the box stays open for a fix.
func (s *State) saveAgentModel(h Host, text string) bool {
	if len(text) > programs.MaxModelName {
		h.Notice(fmt.Sprintf("A model name is at most %d characters (Esc cancels)", programs.MaxModelName))
		return false
	}
	if !keys.ValidAgentModelName(text) {
		h.Notice("A model name is letters, digits and . - _ : @ only, no spaces (Esc cancels)")
		return false
	}
	return s.SaveSetting(h, "Claude model", func(st *keys.Settings) { st.AgentModel = text })
}

// ---- typing a one-line setting ----

// beginSettingEdit opens the text box for a text row, starting from its
// current value.
func (s *State) beginSettingEdit(h Host, r SettingRow) {
	st := s.Settings
	var start string
	switch r {
	case RowModel:
		start = st.Model(st.Provider)
	case RowAgentModel:
		if !slices.Contains(agentModelChoices, st.AgentModel) { // a name typed in earlier
			start = st.AgentModel
		}
	case RowAccent:
		if st.AccentColour() != "" && !slices.Contains(keys.AccentPresetNames, st.Accent) {
			start = st.AccentColour() // a colour typed in earlier
		} else {
			start = "#"
		}
	case RowEditor:
		start = st.Editor
	case RowLeadPrompt:
		start = st.LeadPrompt()
	case RowCheckerCommand:
		start = keys.JoinCommand(st.OutsideCommand)
	case RowCheckerEnv:
		start = strings.Join(st.OutsideCheckerEnv, " ")
	default:
		// only these rows are edited as text
	}
	in := ui.NewInput() // its cursor is still: the page does not forward the blink timer
	in.Prompt = "> "
	rightW, _ := h.Layout()
	in.Width = max(10, rightW-6)
	in.SetValue(start)
	in.CursorEnd()
	in.Focus()
	s.page.input = in
	s.page.modelOf = st.Provider
	s.page.editing = true
}

// handleSettingEdit handles a key while the text box is open: Esc cancels,
// Enter saves (and stays open with a note if the text is refused), anything
// else is typed.
func (s *State) handleSettingEdit(h Host, msg tea.KeyMsg) tea.Cmd {
	page := &s.page
	switch msg.String() {
	case "esc":
		switch r, _ := page.row(); r {
		case RowAgentModel:
			page.otherSkipped = true // the cycle moves on from "other…" next time
		case RowAccent:
			page.accentSkipped = true
		default:
			// no other row is typed this way
		}
		page.editing = false
		return nil
	case "enter":
		r, _ := page.row()
		if s.finishSettingEdit(h, r, strings.TrimSpace(page.input.Value())) {
			page.editing = false
		}
		return nil
	}
	var cmd tea.Cmd
	page.input, cmd = page.input.Update(msg)
	return cmd
}

// finishSettingEdit checks and saves the typed text. It returns false when the
// text was refused or could not be saved, so the box stays open for a fix.
func (s *State) finishSettingEdit(h Host, r SettingRow, text string) bool {
	if strings.ContainsFunc(text, unicode.IsControl) {
		h.Notice("Use plain text on one line")
		return false
	}
	switch r {
	case RowModel:
		return s.saveModel(h, text)
	case RowAgentModel:
		return s.saveAgentModel(h, text)
	case RowAccent:
		return s.saveAccent(h, text)
	case RowEditor:
		return s.SaveSetting(h, "Editor", func(st *keys.Settings) { st.Editor = text })
	case RowLeadPrompt:
		return s.saveLeadPrompt(h, text)
	case RowCheckerCommand:
		return s.saveCheckerCommand(h, text)
	case RowCheckerEnv:
		names, err := keys.SplitEnvNames(text)
		if err != nil {
			h.Notice("Not saved: " + err.Error() + " (Esc cancels)")
			return false
		}
		return s.SaveSetting(h, "May read", func(st *keys.Settings) { st.OutsideCheckerEnv = names })
	default:
		// only these rows are edited as text
	}
	return false
}

// modelName is the shape of a model name: letters, digits, dots, underscores
// and dashes, not starting with a dash or a dot. It is the same shape as the
// words tmuxdesk lets through to the claude command line, so a saved model can
// never look like a flag.
var modelName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// BadModelNotice is what a refused model name says.
const BadModelNotice = "A model name is letters, digits, dots and dashes"

// ValidModelName reports whether text may be saved as a model. Empty is fine:
// it means "the provider's default".
func ValidModelName(text string) bool { return text == "" || modelName.MatchString(text) }

// saveModel saves the model of the selected provider. Empty goes back to the
// provider's default. A model name is one word.
func (s *State) saveModel(h Host, text string) bool {
	if !ValidModelName(text) {
		h.Notice(BadModelNotice)
		return false
	}
	provider := s.Settings.Provider
	if s.page.editing {
		provider = s.page.modelOf
	}
	return s.saveForProvider(h, "Model", provider, func(st *keys.Settings) {
		if text == "" {
			delete(st.Models, provider)
		} else {
			st.Models[provider] = text
		}
	})
}

// saveLeadPrompt saves the lead prompt file after checking it exists. Empty
// goes back to the default, which is not checked: it is only a name until a
// role uses it.
func (s *State) saveLeadPrompt(h Host, text string) bool {
	if text != "" {
		info, err := os.Stat(common.ExpandHome(text, h.UserHome()))
		switch {
		case err != nil:
			h.Notice("That file was not found: " + text)
			return false
		case info.IsDir():
			h.Notice("That is a folder, not a file: " + text)
			return false
		}
	}
	if text == "" {
		text = keys.DefaultLeadPromptFile
	}
	return s.SaveSetting(h, "Lead prompt", func(st *keys.Settings) { st.LeadPromptFile = text })
}

// ---- saving ----

// SaveSetting makes one change in settings.json as the file is now, so what
// another window saved stays, and then takes the whole result as the live
// settings. change sets the value the person was shown, never one worked out
// from the file's, which may have moved on. If it can't be saved nothing
// changes and the notice says why. what names the setting for that message. It
// returns whether the change was saved. The shell uses it too, for the list's
// own settings keys.
func (s *State) SaveSetting(h Host, what string, change func(*keys.Settings)) bool {
	seen, asked := s.Settings, s.Settings.Clone()
	change(&asked)
	var was keys.Settings
	next, err := keys.UpdateSettings(s.SettingsPath, s.Settings, func(st *keys.Settings) {
		was = *st
		change(st)
	})
	if err != nil {
		h.Notice("Could not save " + what + ": " + err.Error())
		return false
	}
	s.take(h, next)
	h.Notice("Saved")
	forgetClaudePick(h,
		seen.AgentModel != asked.AgentModel || was.AgentModel != next.AgentModel,
		seen.AgentEffort != asked.AgentEffort || was.AgentEffort != next.AgentEffort)
	return true
}

func (s *State) saveForProvider(h Host, what, provider string, change func(*keys.Settings)) bool {
	if !s.SaveSetting(h, what, change) {
		return false
	}
	if provider != s.Settings.Provider {
		h.Notice("Saved for " + ShortName(provider))
	}
	return true
}

func (s *State) take(h Host, next keys.Settings) {
	prev := s.Settings
	s.Settings, s.inFile = next, fileForm(next)
	if next.Vim != prev.Vim {
		h.ResetMotion() // nothing half-typed survives a change of mode
	}
	if next.Provider != prev.Provider {
		s.askReadiness()
	}
}

func (s *State) TakeSaved(h Host) {
	if s.page.tab == TabMCP {
		s.readSignIn()
	}
	saved, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || !saved.FromFile || fileForm(saved) == s.inFile {
		return
	}
	s.take(h, saved)
}

func fileForm(st keys.Settings) string {
	data, _ := json.Marshal(st)
	return string(data)
}

func (s *State) keepUpdateLook(next *keys.Settings) {
	if saved, err := keys.LoadSettings(s.SettingsPath); err == nil && saved.FromFile {
		next.UpdateLookOff = saved.UpdateLookOff
	}
}

// pickerMemory is the Arbor home's memory of what the c picker last started
// with (workspace.PickerMemory); a Workspace without one keeps none.
type pickerMemory interface {
	ForgetPickerChoice(programID string, model, effort bool) error
}

// forgetClaudePick makes a change of the New agent model or effort setting
// the newest choice: the c picker forgets the Claude Code model or effort
// picked there before, and starts from the setting until another pick.
func forgetClaudePick(h Host, model, effort bool) {
	mem, ok := h.Workspace().(pickerMemory)
	if !ok || !model && !effort {
		return
	}
	if err := mem.ForgetPickerChoice(programs.IDClaudeCode, model, effort); err != nil {
		h.Notice("Saved, but the c picker still starts from the Claude Code pick it remembers: " + err.Error())
	}
}
