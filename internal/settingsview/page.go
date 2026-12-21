package settingsview

import (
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
// or two keys and saved the moment you change it. The page has five tabs:
// General, Backends, Notifications, Theme and MCP. The left pane lists the current
// tab's rows and the right pane explains the selected one. [ and ] (or Tab
// and Shift-Tab, or h and l with vim on) move between the tabs.
//
// This file holds the page itself, the tabs and the General and Backends rows.
// The Identities page (the old Roles tab) is in roles.go, the Notifications tab in notify.go,
// the MCP tab in mcp.go
// and the backend status lines in backends.go.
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
	TabGeneral Tab = iota
	TabBackends
	TabNotify
	TabTheme
	TabMCP
	TabCount // not a tab: how many the tab strip has
	// TabRoles is not in the strip: it is the Identities page, which has its
	// own overlay (onescreen_overlay.go) and shares this state for its keys.
	// [ and ] never reach it, and Settings never shows it.
	TabRoles
	tabSlots // not a tab: how many cursors are kept
)

// tabNames are the names drawn in the tab strip.
var tabNames = []string{"General", "Backends", "Notifications", "Theme", "MCP"}

// SettingRow identifies one row of the General and Backends tabs.
type SettingRow int

// The rows. The tabs below say which tab shows which.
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
	// rowBackendBase is not a row: the status lines of the Backends tab, one
	// per backend (see backendIDs), are numbered from here.
	rowBackendBase SettingRow = 100
)

// generalRows are the rows of the General tab, top to bottom.
var generalRows = []SettingRow{RowVim, RowSummaries, RowNextAfterAnswer, RowPoll, RowQuiet, RowContextWrap, RowContextClose, RowSummaryModel, RowAgentModel, RowAgentEffort, RowPermissions, RowEditor, RowLeadPrompt, RowRules, RowTeam, RowSweep, RowArborTools, RowRetire, RowLeadNudge, RowOpenCodeCap, RowCodexChecks, RowCodexAuto, RowCodexRead, RowHardStop}

// themeRows are the rows of the Theme tab: the look of Arbor.
var themeRows = []SettingRow{RowTheme, RowAccent, RowProgramMarks}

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
	// otherSkipped is true after Esc closed the Agent model row's "other..."
	// text box, so the next press goes past that stop to the first choice.
	otherSkipped bool
	// accentSkipped is the same for the Accent row's "custom…" box, kept
	// apart so Esc in one never changes the other row's cycle.
	accentSkipped bool

	roles rolesTab  // the Identities page (roles.go)
	notif notifyTab // the Notifications tab (notify.go)
	mcp   mcpTab    // the MCP tab (mcp.go)

	search settingsSearch // the search box (search.go)
}

// cursor is the selected row of the current tab.
func (p *settingsPage) cursor() *int { return &p.cursors[p.tab] }

// rows lists the General, Backends or Theme tab's rows; the other tabs have none.
func (p *settingsPage) rows() []SettingRow { return tabSettingRows(p.tab) }

// row is the selected row of the General or Backends tab. The bool is false on
// the other tabs.
func (p *settingsPage) row() (SettingRow, bool) {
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
		return "Provider"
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
	case RowVim:
		return "Vim"
	case RowSummaries:
		return "Agent summaries"
	case RowNextAfterAnswer:
		return "Next after answer"
	case RowPoll:
		return "Refresh every"
	case RowQuiet:
		return "Quiet"
	case RowContextWrap:
		return "Context: wrap up"
	case RowContextClose:
		return "Context: close"
	case RowSummaryModel:
		return "Summary model"
	case RowAgentModel:
		return "Agent model"
	case RowAgentEffort:
		return "Agent effort"
	case RowPermissions:
		return "Permissions"
	case RowEditor:
		return "Editor"
	case RowLeadPrompt:
		return "Lead prompt"
	case RowHardStop:
		return "Weekly usage cap"
	case RowOpenCodeCap:
		return "OpenCode cap"
	case RowTeam:
		return "Team file"
	case RowSweep:
		return "Tmux sweep"
	case RowArborTools:
		return "Arbor's tools"
	case RowRetire:
		return "Idle specialists"
	case RowLeadNudge:
		return "Stale brief"
	case RowCodexChecks:
		return "Codex checks"
	case RowCodexAuto:
		return "Codex auto review"
	case RowCodexRead:
		return "Codex lead check"
	case RowChecker:
		return "Outside checker"
	case RowCheckerCommand:
		return "Checker command"
	case RowCheckerEnv:
		return "Checker may read"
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
		return "Provider"
	case RowModel:
		return "Model"
	case RowEffort:
		return "Effort"
	case RowTheme:
		return "Colours"
	case RowAccent:
		return "Accent colour"
	case RowProgramMarks:
		return "Program marks"
	case RowVim:
		return "Vim mode"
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
		return "New agent model"
	case RowAgentEffort:
		return "New agent effort"
	case RowPermissions:
		return "New agent permissions"
	case RowEditor:
		return "Editor"
	case RowLeadPrompt:
		return "Lead prompt"
	case RowHardStop:
		return "Autopilot: stop at this weekly usage"
	case RowOpenCodeCap:
		return "Autopilot: OpenCode spending cap per 24 hours"
	case RowTeam:
		return "Team file: tell agents who else is in the project"
	case RowSweep:
		return "Tmux sweep: close empty sessions of known agents by itself"
	case RowArborTools:
		return "Arbor's tools: hand every agent Arbor's own MCP server"
	case RowRetire:
		return "Offer to retire idle specialists after"
	case RowLeadNudge:
		return "Nudge a lead whose brief is stale after"
	case RowCodexChecks:
		return "Codex checks per day"
	case RowCodexAuto:
		return "Codex auto review"
	case RowCodexRead:
		return "Codex decisions-log read"
	case RowChecker:
		return "Outside checker"
	case RowCheckerCommand:
		return "Custom checker command"
	case RowCheckerEnv:
		return "Checker may read"
	case RowRules:
		return "Rules for every agent"
	default:
		// backend rows are named below
	}
	return common.BackendName(backendOfRow(r))
}

func programMarksExplanation() string {
	if !ui.LogosReady() && ui.LogoNote() == "" {
		return "What each agent row shows after its name for the program it runs, before the short name of its model (\"✻ opus\"). symbols draws one small sign per program in its own colour; letters draws one coloured letter instead (C Claude Code, X Codex, A Antigravity, G Grok Build, O OpenCode, M Muse Code), for a font that draws the signs badly. The help page (?) lists them."
	}
	s := "What each agent row shows after its name for the program it runs, before the short name of its model (\"✻ opus\"). logos, the default where the terminal can show them, draws each program's own logo two cells wide: in kitty, and inside tmux only when tmux passes pictures on (set -g allow-passthrough on in tmux.conf; Arbor changes no setting of tmux or kitty). Anywhere else the row keeps the symbols. symbols draws one small sign per program in its own colour; letters draws one coloured letter instead (C Claude Code, X Codex, A Antigravity, G Grok Build, O OpenCode, M Muse Code), for a font that draws the signs badly. The help page (?) lists them."
	if note := ui.LogoNote(); note != "" {
		s += " " + note
	}
	return s
}

// explanation is the plain-words paragraph for the right pane.
func (r SettingRow) explanation() string {
	switch r {
	case RowProvider:
		return "Which subscription Arbor's own small jobs run on: the summaries it writes when you fold, finish or ship an agent (a Fold identity can name its own). Claude Code is the default; Codex is the other choice. Neither takes a key: each uses the login you already have, and Arbor never bills an API account. This row switches to the other one when it is ready."
	case RowModel:
		return "The model the selected provider uses for those jobs. Leave it empty to go back to that provider's default."
	case RowEffort:
		return "How hard the selected provider thinks before it answers. none leaves it to the program's own default. More effort is slower and uses more of your subscription."
	case RowAccent:
		return "The colour of Arbor's highlights: the selected row's bar, the keys, the letters on the list, the border of the focused panel and of a shown agent, and Home's tree and cursor. theme keeps the accent of the colours in use (amber in Arbor's own); green, blue, purple, pink, red and teal are ready-made; custom… asks for your own as #rrggbb. It wins over the accent of the terminal's colours too, and applies at once."
	case RowProgramMarks:
		return programMarksExplanation()
	case RowTheme:
		return "Arbor uses its own colours. terminal takes them from your terminal: from kitty's theme file when there is one (following it when you change the theme with kitten themes), otherwise by asking the terminal when Arbor starts."
	case RowVim:
		return "Whether the vim-style keys are on: gg and G, Ctrl-d and Ctrl-u, h and l to fold the tree, / to search, : for commands. The single keys you already use work either way."
	case RowSummaries:
		return "Whether the agents list shows the dim lines under an agent: its recap, its latest handoff, and under the selected one the last thing it said. Hidden gives every agent exactly one line. The catch-up on the right still shows the full recap. The s key on the list does the same."
	case RowNextAfterAnswer:
		return "When this is on, right after a reply (r) or a numbered answer (A and a digit) has been sent, Arbor does what W does: the cursor goes to the next agent that needs you, so you can answer the next one at once. It never moves when the send failed, and never while you are typing something else or a panel is open. Off by default."
	case RowPoll:
		return "How often Arbor asks Claude Code which agents are running. Shorter feels livelier but checks more often. A change applies from the next check."
	case RowQuiet:
		return "How long a working agent's screen may stay the same before Arbor calls it quiet: its row says \"quiet 23m\" in the warning colour, sits just under the agents that need you, and you get one notification. Spinners and clocks don't count as change. Off turns the check off. Only agents in tmux are checked."
	case RowContextWrap:
		return "The context size where an agent's figure on its row turns amber: time to wrap up. Below it the figure stays dim. A change applies at once."
	case RowContextClose:
		return "The context size where an agent's figure turns orange: time to close this agent and start a fresh one. A change applies at once."
	case RowSummaryModel:
		return "The smaller model that side chats and the fold, finish and ship summaries use, so a note of two or three sentences does not cost what your main model does. haiku is the default; off keeps your own model. Only Claude Code takes these names; Codex keeps its chosen model. Your leads and agents always use your own model."
	case RowAgentModel:
		return "The model a new Claude Code agent starts on from the c picker (its Model line, under more..., starts from this): sonnet is the default, or opus, fable, haiku, default (which passes no --model so your own Claude Code setting applies), or other..., which asks for a full model name. An identity that names a model keeps it, unless you change the picker's Model line for that start. Codex agents are not given a Claude model."
	case RowAgentEffort:
		return "How hard a new Claude Code agent thinks, from the c picker (its Effort line, under more..., starts from this): none passes no --effort flag, so Claude Code's own default applies; or low, medium, high, xhigh, max. An identity that names an effort keeps it, unless you change the picker's Effort line for that start. Codex agents are not given it."
	case RowPermissions:
		return "Whether the c picker starts new agents asking before they edit files or run commands (ask, the default), or with the prompts skipped (skip: --dangerously-skip-permissions). The picker's Permissions line (Tab) changes it for one run of Arbor; it goes back to this setting every time Arbor starts. Resuming, branching and briefing an agent never turn skip on by themselves. Only set skip in folders you trust."
	case RowEditor:
		return "The command that opens an identity file, for example code -w. Leave it empty to use, in this order, the VISUAL environment variable, the EDITOR environment variable, nvim if it is installed, and vi."
	case RowHardStop:
		return "When the weekly Claude usage figure (at most 15 minutes old) is at or above this, the autopilot wraps up and pauses its agent. The conversation stays resumable and the work is untouched; w on its row resumes it. An autopilot run does not start while weekly usage is already at or above this. A missing or old figure never pauses anything. The 5-hour window has no stop here: Claude Code itself halts an agent that runs out of it."
	case RowOpenCodeCap:
		return "What OpenCode agents under the autopilot may spend over a rolling 24 hours, added up from OpenCode's own cost figures (every session in the agent's folder, across runs and restarts). At or above this the autopilot wraps up and pauses the agent, and its session stays resumable. A free or local model counts as $0. If the cost can't be read, the autopilot ends the run. $2 by default."
	case RowTeam:
		return "When this is on, Arbor keeps a team file in each project: who else works there and what each agent is for, one line per agent from the summary model. Every agent Arbor starts is told where it is, so it hands work in a teammate's area to that teammate. :team shows it. Off: no file updates, no model calls, nothing added to prompts. On by default."
	case RowSweep:
		return "When this is on, Arbor closes by itself, every few minutes, a tmux session it started for an agent once all its panes have ended and stayed quiet for at least 10 minutes. It never touches an idle shell, a session someone is attached to, one running any program, or one being restored, and never stops an agent. Each close is one line in the daily log. :sweep lists other empty-looking sessions and closes them when you press y. Off: :sweep still works. On by default."
	case RowArborTools:
		return "When this is on, every agent Arbor starts is handed Arbor's own MCP server, called arbor: it lets an agent see who else is in its project, send them a message, wait, read the brief and ask for a specialist. It can never start, stop or delete an agent, answer a request, or change your settings. A running agent gets it at its next start. Off: no agent gets it. On by default."
	case RowRetire:
		return "A specialist that has not worked or needed you for this many days shows in the inbox's flags: p pauses it the way :restart stops an agent (its conversation is kept, w brings it back), x puts the flag away until it is active and goes idle again. It stays a specialist while paused. Off: no such flags. 3 days by default."
	case RowLeadNudge:
		return "A project's lead whose brief has not changed for this many days while it kept working gets one line typed into its input box, at most once a day: update the brief now. Arbor types it only when the lead is idle with an empty box, never while an autopilot run owns it, and never edits the brief itself. The inbox's flags then show the brief's age until it changes. Off: no nudge and no flag. 2 days by default."
	case RowCodexChecks:
		return "Arbor asks Codex (your Codex plan) for a second opinion in two places: an automatic review of the pull requests the autopilot opens, and a once-a-day read of each lead's decisions log. This is the most Codex checks per day for both together, counted across every Arbor window and reset at local midnight. Arbor also skips Codex when its own limits say the plan is at 90% of a window. At the cap, reviews fall back to your Claude reviewer and say so in their first line. 0 turns Codex off here. 6 by default."
	case RowCodexAuto:
		return "When an autopilot run opens a pull request, Arbor reviews that branch once per head commit in the background (on the outside checker chosen on the Backends tab, Codex by default, else your Claude reviewer) and posts the findings as one comment starting \"Arbor review (Codex)\", \"Arbor review (NAME)\" or \"Arbor review (Claude, ...)\". Never on a pull request Arbor did not open this way. Off: those pull requests get no review. On by default."
	case RowChecker:
		return "Who gives the outside check: a second opinion from an AI that is not Claude. It is used by arbor check N (a lead, or you, asks for a review of pull request N and gets it as one comment on the pull request) and by the automatic review of the pull requests the autopilot opens, and it reads the leads' decisions logs. Codex (the default) runs read-only on your Codex plan when it is installed. Custom command runs the program on the next row: any program that reads a prompt on its standard input and prints a review, such as a Gemini CLI that is logged in on its own. Off: arbor check does nothing and says so, and the automatic review runs on your Claude reviewer. A checker that is missing or fails never blocks anything; the comment's first line or the command's output says why. Every check counts against the checks per day row."
	case RowCheckerCommand:
		return "The custom checker's command line, used when Outside checker is custom command: the program (its name on PATH or its full path) and its arguments, split on spaces, with '...' or \"...\" around an argument that has spaces. Arbor runs it directly, never through a shell, in an empty scratch folder in the Arbor home, sends the review prompt and the pull request's diff on its standard input, and posts what it prints. It reads a diff an agent wrote and is not sandboxed, so it gets no secrets: every variable whose name looks like one (KEY, TOKEN, SECRET, PASSWORD, AUTH, PAT, CREDENTIALS, PRIVATE), the ssh and gpg agents and AWS_ variables are removed, except the names on the Checker may read row."
	case RowCheckerEnv:
		return "The secret-looking variables the custom checker may still read, for example GEMINI_API_KEY when your checker needs its key. Every other variable whose name looks like a secret (KEY, TOKEN, SECRET, PASSWORD, AUTH, PAT, CREDENTIALS, PRIVATE as a part), SSH_AUTH_SOCK, GPG_AGENT_INFO, AWS_ variables and GOOGLE_APPLICATION_CREDENTIALS are removed before it runs. Names separated by spaces. None by default. Codex is not affected: it keeps its own login."
	case RowCodexRead:
		return "Once a day, for each project with a lead and an autopilot decisions log, the outside checker chosen on the Backends tab (Codex by default, read-only) reads the newest log (up to 64 KiB) and lists only the decisions it thinks are wrong or risky. If it names any, the inbox shows \"Codex questions N of LEAD's decisions\"; Enter shows the answer and x dismisses it. Uses one of the day's checks. With the checker off nothing is read. On by default."
	default:
		// other rows are explained below
	}
	if r == RowRules {
		return "Rules every agent Arbor starts follows, whatever its identity: the text of rules.md in Arbor's home, written by you like an AGENTS.md. Every Claude Code agent Arbor starts in a project gets it first in its prompt, at every start, restart and resume. Arbor only reads the file. Agents started outside any project get no rules yet, and neither do Codex and OpenCode agents. A file that is over 64 KiB, not UTF-8 text or not a plain file is left out, and the start says so. The project's own CLAUDE.md is Claude Code's business: Arbor does not rank the two."
	}
	if r == RowLeadPrompt {
		return "The lead prompt: Arbor adds this file's text to the prompt of each project's lead (set with :lead) at every start, resume and restart, unless the lead's identity already loads this same file as its prompt_file; a specialist never gets it. Arbor only reads the file. If it is not there, a lead whose identity does not load this file itself starts without it. A leading ~ means your home folder, and a file you set must exist."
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
	case RowNextAfterAnswer:
		return "␣ or ↵ turns it on or off"
	case RowTheme:
		return "␣ or ↵ switches between Arbor and terminal"
	case RowProgramMarks:
		if ui.LogosReady() {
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
		return "␣ or ↵ switches between ask and skip"
	case RowHardStop:
		return "␣ or ↵ cycles 85, 90, 95, 100%"
	case RowOpenCodeCap:
		return "␣ or ↵ cycles $1, $2, $5, $10, $20"
	case RowTeam, RowSweep, RowArborTools, RowCodexAuto, RowCodexRead:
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
		if st.ProgramLogos() && ui.LogosReady() {
			return keys.ProgramMarksLogos
		}
		return keys.ProgramMarksSymbols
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
		return "ask"
	case RowEditor:
		return orWord(st.Editor, "(VISUAL, EDITOR, nvim, vi)")
	case RowLeadPrompt:
		return st.LeadPrompt()
	case RowHardStop:
		return strconv.Itoa(st.HardStop()) + "%"
	case RowOpenCodeCap:
		return "$" + strconv.Itoa(int(st.OpenCodeCap()))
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
	case TabNotify:
		return s.notifyRows()
	case TabMCP:
		return s.mcpRows()
	default:
		return s.settingRows()
	}
}

// settingRows are the rows of the General or Backends tab as drawn.
func (s *State) settingRows() []ui.SettingsRow {
	var rows []ui.SettingsRow
	for _, r := range s.page.rows() {
		rows = append(rows, ui.SettingsRow{Text: r.label() + ": " + s.settingShortValue(r)})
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
	case TabNotify:
		d = s.notifyDetail()
	case TabMCP:
		d = s.mcpDetail()
	default:
		d = s.settingRowDetail()
	}
	d.Tabs, d.Current = tabNames, int(page.tab)
	return ui.RenderSettingsDetail(d, width, height)
}

// settingRowDetail is the detail of the selected General or Backends row.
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
		d.Explain += " " + ui.ThemeNote()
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
	case TabNotify:
		return nil, s.handleNotifyKey(h, msg)
	case TabMCP:
		return nil, s.handleMCPKey(h, msg)
	default:
		// the General and Backends tabs use the keys below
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
	return (page.tab == TabRoles && (page.roles.mode == RoleDelete || page.roles.mode == RoleKind)) || (page.tab == TabMCP && page.mcp.mode == mcpAsk)
}

func (s *State) TypesText() bool {
	page := &s.page
	return page.editing || page.search.open || (page.tab == TabRoles && (page.roles.mode == RoleName || page.roles.mode == RoleText)) ||
		(page.tab == TabMCP && page.mcp.mode == mcpAdd)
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
	if page.tab == TabGeneral {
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
		s.page.tab = TabGeneral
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
	case TabNotify:
		return s.notifyCount()
	case TabMCP:
		return s.mcpCount()
	default:
		// the General and Backends tabs count their rows below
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
	switch r {
	case RowProvider:
		if viaEnter {
			s.ToggleProvider(h)
		} else {
			h.Notice("Press enter or s to switch provider")
		}
	case RowEffort:
		s.cycleEffort(h)
	case RowTheme:
		s.SaveSetting(h, "Theme", func(st *keys.Settings) {
			if st.UsesKittyTheme() {
				st.Theme = keys.ThemeArbor
			} else {
				st.Theme = keys.ThemeKitty // saved as before; shown as "terminal"
			}
		})
	case RowAccent:
		s.cycleAccent(h)
	case RowProgramMarks:
		s.SaveSetting(h, "Program marks", func(st *keys.Settings) {
			switch ready := ui.LogosReady(); {
			case st.ProgramLetters() && ready:
				st.ProgramMarks = keys.ProgramMarksLogos
			case st.ProgramLetters():
				st.ProgramMarks = keys.ProgramMarksSymbols
			case st.ProgramLogos() && ready:
				st.ProgramMarks = keys.ProgramMarksSymbols
			default:
				st.ProgramMarks = keys.ProgramMarksLetters
			}
		})
	case RowVim:
		s.SaveSetting(h, "Vim mode", func(st *keys.Settings) { st.Vim = !st.Vim })
		h.ResetMotion() // nothing half-typed survives a change of mode
	case RowSummaries:
		s.SaveSetting(h, "Agent summaries", func(st *keys.Settings) { st.HideSummaries = !st.HideSummaries })
	case RowNextAfterAnswer:
		s.SaveSetting(h, "Next after answer", func(st *keys.Settings) { st.NextAfterAnswer = !st.NextAfterAnswer })
	case RowPoll:
		s.cyclePoll(h)
	case RowQuiet:
		s.cycleQuiet(h)
	case RowContextWrap:
		s.SaveSetting(h, "Context: wrap up", func(st *keys.Settings) { st.ContextWrap = nextChoice(contextChoices, st.ContextWrapAt()) })
	case RowContextClose:
		s.SaveSetting(h, "Context: close", func(st *keys.Settings) { st.ContextClose = nextChoice(contextChoices, st.ContextCloseAt()) })
	case RowSummaryModel:
		s.cycleSummaryModel(h)
	case RowAgentModel:
		s.cycleAgentModel(h)
	case RowAgentEffort:
		s.cycleAgentEffort(h)
	case RowHardStop:
		s.SaveSetting(h, "Weekly usage cap", func(st *keys.Settings) { st.HardCeiling = nextChoice(hardStopChoices, st.HardStop()) })
	case RowOpenCodeCap:
		s.SaveSetting(h, "OpenCode cap", func(st *keys.Settings) {
			st.OpenCodeCapDollars = nextChoice(openCodeCapChoices, int(st.OpenCodeCap()))
		})
	case RowTeam:
		s.SaveSetting(h, "Team file", func(st *keys.Settings) { st.TeamOff = !st.TeamOff })
	case RowSweep:
		s.SaveSetting(h, "Tmux sweep", func(st *keys.Settings) { st.SweepOff = !st.SweepOff })
	case RowArborTools:
		s.SaveSetting(h, "Arbor's tools", func(st *keys.Settings) { st.ArborToolsOff = !st.ArborToolsOff })
	case RowRetire:
		s.SaveSetting(h, "Idle specialists", func(st *keys.Settings) { st.RetireIdleDays = nextRetire(st.RetireIdleAfter()) })
	case RowCodexChecks:
		s.SaveSetting(h, "Codex checks per day", func(st *keys.Settings) { st.CodexChecks = nextCodexChecks(st.CodexChecksPerDay()) })
	case RowCodexAuto:
		s.SaveSetting(h, "Codex auto review", func(st *keys.Settings) { st.CodexAutoReviewOff = !st.CodexAutoReviewOff })
	case RowCodexRead:
		s.SaveSetting(h, "Codex lead check", func(st *keys.Settings) { st.CodexReadOff = !st.CodexReadOff })
	case RowChecker:
		s.cycleChecker(h)
	case RowLeadNudge:
		s.SaveSetting(h, "Stale brief nudge", func(st *keys.Settings) { st.LeadBriefStaleDays = nextRetire(st.LeadBriefStaleAfter()) })
	case RowPermissions:
		s.SaveSetting(h, "Permissions", func(st *keys.Settings) {
			if st.SkipByDefault() {
				st.DefaultPermissions = ""
			} else {
				st.DefaultPermissions = keys.PermissionsSkip
			}
		})
	case RowRules:
		h.Notice("Press enter to open rules.md in your editor")
	default: // the text rows
		if r.isBackendRow() {
			h.Notice("Backend status only")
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
	s.SaveSetting(h, "Effort", func(st *keys.Settings) {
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
	s.SaveSetting(h, "Quiet", func(st *keys.Settings) { st.QuietMinutes = next })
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
	s.page.otherSkipped = false
	s.SaveSetting(h, "Agent model", func(st *keys.Settings) { st.AgentModel = next })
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
	s.page.accentSkipped = false
	s.SaveSetting(h, "Accent", func(st *keys.Settings) {
		if next == accentTheme {
			st.Accent = ""
		} else {
			st.Accent = next
		}
	})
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
	s.page.accentSkipped = false
	return s.SaveSetting(h, "Accent", func(st *keys.Settings) { st.Accent = strings.ToLower(text) })
}

// cycleAgentEffort moves the new-agent effort to the next choice.
func (s *State) cycleAgentEffort(h Host) {
	next := agentEffortChoices[(slices.Index(agentEffortChoices, s.Settings.NewAgentEffort())+1)%len(agentEffortChoices)]
	s.SaveSetting(h, "Agent effort", func(st *keys.Settings) { st.AgentEffort = next })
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
	return s.SaveSetting(h, "Agent model", func(st *keys.Settings) { st.AgentModel = text })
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
		return s.SaveSetting(h, "Checker may read", func(st *keys.Settings) { st.OutsideCheckerEnv = names })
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
	return s.SaveSetting(h, "Model", func(st *keys.Settings) {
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

// SaveSetting applies a change to a copy of the settings, writes the copy to
// settings.json and only then makes it the live settings. If the write fails
// nothing changes and the notice says why. what names the setting for that
// message. It returns whether the change was saved. The shell uses it too, for
// the list's own settings keys.
func (s *State) SaveSetting(h Host, what string, change func(*keys.Settings)) bool {
	next := s.Settings.Clone()
	change(&next)
	if err := keys.SaveSettings(s.SettingsPath, next); err != nil {
		h.Notice("Could not save " + what + ": " + err.Error())
		return false
	}
	prev := s.Settings
	s.Settings = next
	h.Notice("Saved")
	forgetClaudePick(h, prev, next)
	return true
}

// pickerMemory is the Arbor home's memory of what the c picker last started
// with (workspace.PickerMemory); a Workspace without one keeps none.
type pickerMemory interface {
	ForgetPickerChoice(programID string, model, effort bool) error
}

// forgetClaudePick makes a change of the New agent model or effort setting
// the newest choice: the c picker forgets the Claude Code model or effort
// picked there before, and starts from the setting until another pick.
func forgetClaudePick(h Host, prev, next keys.Settings) {
	model, effort := prev.AgentModel != next.AgentModel, prev.AgentEffort != next.AgentEffort
	mem, ok := h.Workspace().(pickerMemory)
	if !ok || !model && !effort {
		return
	}
	if err := mem.ForgetPickerChoice(programs.IDClaudeCode, model, effort); err != nil {
		h.Notice("Saved, but the c picker still starts from the Claude Code pick it remembers: " + err.Error())
	}
}
