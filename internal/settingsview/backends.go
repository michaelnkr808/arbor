package settingsview

import (
	"os/exec"
	"slices"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the status lines of the Programs section on the Settings
// page's Advanced tab, the outside checker rows, and the small things that
// happen when you open the page.
//
// The idea in plain words: each program Arbor can start gets one line saying
// whether it is ready to use: is the program installed and, where Arbor has a
// check for it, is it logged in. Nothing on it costs money or sends anything
// to a model. The only check that runs a program is Codex's login status,
// which prints one line, and it runs once each time you open Settings.

// Enter runs whenever the Settings page opens: it starts on the Agents tab,
// reads the roles and the notification settings from disk, and asks for
// Codex's login status once (through the shared check in state.go).
func (s *State) Enter(h Host) {
	page := &s.page
	page.tab, page.editing = TabAgents, false
	s.onPath = nil
	page.roles = rolesTab{}
	page.mcp = mcpTab{}
	page.search = settingsSearch{}
	s.reloadRoles(h, "")
	s.reloadNotifyTab(h)
	// Show "checking..." until the answer lands. With no codex program there is
	// nothing to ask, so the answer is known at once.
	if _, err := exec.LookPath("codex"); err != nil {
		s.CodexKnown, s.CodexWhy = true, "codex not found on PATH"
		return
	}
	s.CodexKnown, s.CodexWanted = false, true
}

var programIDs = []string{programs.IDClaudeCode, programs.IDCodex, programs.IDOpenCode, programs.IDAntigravity, programs.IDGrok, programs.IDMuse}

func backendIDs() []string { return programIDs }

func programRows() []SettingRow {
	rows := make([]SettingRow, len(programIDs))
	for i := range programIDs {
		rows[i] = rowBackendBase + SettingRow(i)
	}
	return rows
}

var programLookPath = exec.LookPath

func (s *State) programOnPath(id string) bool {
	if s.onPath == nil {
		s.onPath = map[string]bool{}
		for _, p := range programIDs {
			s.onPath[p] = programs.ByID(p).OnPath(programLookPath)
		}
	}
	return s.onPath[id]
}

// Rows are the rows of the settings.json tab that is showing; the other tabs
// have none.
func (s *State) Rows() []SettingRow { return s.page.rows() }

// isBackendRow reports whether the row is a backend status line.
func (r SettingRow) isBackendRow() bool { return r >= rowBackendBase }

// backendOfRow is the backend a status line is about ("" for other rows).
func backendOfRow(r SettingRow) string {
	ids := backendIDs()
	if i := int(r - rowBackendBase); r.isBackendRow() && i < len(ids) {
		return ids[i]
	}
	return ""
}

// BackendRow is the status line row of a backend.
func BackendRow(id string) SettingRow {
	return rowBackendBase + SettingRow(slices.Index(backendIDs(), id))
}

// BackendStatus is the backend's state in words: a short form for the narrow
// left list and a long form for the right pane.
func (s *State) BackendStatus(id string) (short, long string) {
	switch {
	case id == workspace.BackendCodex:
		return s.CodexLines() // a CLI with its own login check
	case id == workspace.BackendClaudeCode && s.Ready[id]:
		return "installed", common.BackendName(id) + " is installed. Agents and Arbor's own jobs run on your subscription."
	case id == workspace.BackendClaudeCode:
		return "not found", "The claude program was not found on PATH."
	case !slices.Contains(programIDs, id):
		return "not available", common.BackendName(id) + " is not available."
	}
	k := programs.ByID(id)
	if s.programOnPath(id) {
		return "installed", k.Name + " is installed: the " + k.Program + " program is on PATH."
	}
	return "not found", "The " + k.Program + " program was not found on PATH."
}

// ProviderByID finds one of the two providers.
func ProviderByID(id string) (keys.Provider, bool) {
	for _, p := range keys.Providers() {
		if p.ID == id {
			return p, true
		}
	}
	return keys.Provider{}, false
}

// CodexLines are Codex's status lines, from the answer of the shared login
// check (see HandleCodexStatus).
func (s *State) CodexLines() (short, long string) {
	switch {
	case !s.CodexKnown:
		return "checking...", "Asking codex whether you are logged in."
	case s.CodexWhy == "":
		return "logged in", "codex is installed and logged in."
	case s.CodexWhy == common.CodexMissingText:
		return "not installed", "The codex program was not found on PATH."
	}
	return "not logged in", "codex is installed, but the login check said: " + s.CodexWhy + "."
}

// backendExplanation is the plain-words paragraph for a backend row.
func backendExplanation(id string) string {
	switch id {
	case workspace.BackendClaudeCode:
		return "Claude Code runs on your Claude subscription. It can run agents in tmux, one-shot tasks and reviews."
	case workspace.BackendCodex:
		return "The Codex CLI runs on your ChatGPT login. The status comes from `codex login status`, checked once each time you open Settings."
	}
	if slices.Contains(programIDs, id) {
		k := programs.ByID(id)
		return "Arbor starts " + k.Name + " agents with the " + k.Program + " program on your own login. Arbor has no sign-in check for " + k.Name + ", so this line only says whether the program is on PATH, looked up each time you open Settings."
	}
	return "A backend Arbor does not have."
}

// checkerChoices is the cycle of the Outside checker row.
var checkerChoices = []string{keys.CheckerCodex, keys.CheckerCustom, keys.CheckerOff}

func (s *State) codexAbsentFor(st keys.Settings) bool {
	return st.Checker() == keys.CheckerCodex && s.CodexKnown && s.CodexWhy == common.CodexMissingText
}

// checkerWords is the Outside checker row's value in words.
func (s *State) checkerWords(st keys.Settings) string {
	switch st.Checker() {
	case keys.CheckerCustom:
		if len(st.OutsideCommand) == 0 {
			return "custom command (not set)"
		}
		return "custom command"
	case keys.CheckerOff:
		return "off"
	}
	if s.codexAbsentFor(st) {
		return "Codex (not installed)"
	}
	return "Codex"
}

// cycleChecker moves the outside checker to the next choice. Reaching custom
// command with no command set says where to set it.
func (s *State) cycleChecker(h Host) {
	i := slices.Index(checkerChoices, s.Settings.Checker())
	next := checkerChoices[(i+1)%len(checkerChoices)]
	if !s.SaveSetting(h, "Outside checker", func(st *keys.Settings) { st.OutsideChecker = next }) {
		return
	}
	if next == keys.CheckerCustom && len(s.Settings.OutsideCommand) == 0 {
		h.Notice("Saved. Set the command on the Command row under it (enter to type it)")
	}
}

// saveCheckerCommand saves the custom checker's command line as its words.
// Empty clears it; a line that does not split cleanly is refused and the box
// stays open.
func (s *State) saveCheckerCommand(h Host, text string) bool {
	if text == "" {
		return s.SaveSetting(h, "Command", func(st *keys.Settings) { st.OutsideCommand = nil })
	}
	words, err := keys.SplitCommand(text)
	if err != nil {
		h.Notice("Not saved: " + err.Error() + " (Esc cancels)")
		return false
	}
	return s.SaveSetting(h, "Command", func(st *keys.Settings) { st.OutsideCommand = words })
}
